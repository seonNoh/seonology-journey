import type { LedgerCategory, LedgerSummary, Transaction } from '@/api/types'
import { minorToInput, parseMinorInput } from '@/lib/money'

/** 가계부 화면의 기간, 합계, 비율. 금액은 정수로만 계산하며 환산과 예측은 서버가 한다 */

export const VIEWS = ['day', 'week', 'month', 'year'] as const
export type View = (typeof VIEWS)[number]

export interface Period {
  from: string
  to: string
}

const iso = (date: Date) => date.toISOString().slice(0, 10)
const utc = (date: string) => new Date(`${date}T00:00:00Z`)

export function addDays(date: string, days: number): string {
  const d = utc(date)
  d.setUTCDate(d.getUTCDate() + days)
  return iso(d)
}

/** `month`는 `YYYY-MM` */
export function shiftMonth(month: string, count: number): string {
  const d = utc(`${month}-01`)
  d.setUTCMonth(d.getUTCMonth() + count)
  return iso(d).slice(0, 7)
}

export const isMonth = (value: string | null): value is string =>
  !!value && /^\d{4}-(0[1-9]|1[0-2])$/.test(value)

/** 월 시작일이 25일이면 1월 24일은 12월분이다 */
export function monthOf(date: string, startDay: number): string {
  const month = date.slice(0, 7)
  return Number(date.slice(8)) >= startDay ? month : shiftMonth(month, -1)
}

/** 월 시작일부터 다음 달 시작일 전날까지 */
export function monthPeriod(month: string, startDay: number): Period {
  const day = String(startDay).padStart(2, '0')
  return { from: `${month}-${day}`, to: addDays(`${shiftMonth(month, 1)}-${day}`, -1) }
}

/** 고른 날짜나 달을 포함하는 기간. 한 주는 일요일부터이다 */
export function periodOf(view: View, on: string, month: string, startDay: number): Period {
  if (view === 'day') return { from: on, to: on }
  if (view === 'week') {
    const from = addDays(on, -utc(on).getUTCDay())
    return { from, to: addDays(from, 6) }
  }
  if (view === 'month') return monthPeriod(month, startDay)
  const year = month.slice(0, 4)
  return {
    from: monthPeriod(`${year}-01`, startDay).from,
    to: monthPeriod(`${year}-12`, startDay).to,
  }
}

export function datesIn({ from, to }: Period): string[] {
  const out: string[] = []
  for (let d = from; d <= to; d = addDays(d, 1)) out.push(d)
  return out
}

/* ───────── 합계 ───────── */

export const isSpending = (tx: Pick<Transaction, 'type'>) =>
  tx.type === 'expense' || tx.type === 'refund'

/** 상위 분류를 고르면 하위 분류의 금액도 센다 */
export function familyOf(id: string, categories: readonly LedgerCategory[]): Set<string> {
  return new Set([id, ...categories.filter((c) => c.parent_id === id).map((c) => c.id)])
}

/** 이 거래로 쓴 엔 금액. 환불은 음수이고, 이체와 취소한 거래는 0이다 */
export function spentBy(tx: Transaction, family?: ReadonlySet<string>): number {
  if (!isSpending(tx) || tx.status === 'voided') return 0
  return tx.splits
    .filter((s) => !family || family.has(s.category_id))
    .reduce((sum, s) => sum + s.base_minor_jpy, 0)
}

export interface DayGroup {
  date: string
  items: Transaction[]
  spent: number
}

/** 서버가 날짜의 역순으로 보낸 목록을 날짜별로 묶는다 */
export function groupByDay(
  items: readonly Transaction[],
  family?: ReadonlySet<string>,
): DayGroup[] {
  const groups: DayGroup[] = []
  for (const tx of items) {
    let last = groups.at(-1)
    if (last?.date !== tx.booked_on)
      groups.push((last = { date: tx.booked_on, items: [], spent: 0 }))
    last.items.push(tx)
    last.spent += spentBy(tx, family)
  }
  return groups
}

/** 요약에서 한 분류로 쓴 돈. 예산이 있는 분류의 금액에는 하위 분류가 이미 들어 있다 */
export function categorySpent(
  id: string,
  summary: Pick<LedgerSummary, 'categories'>,
  categories: readonly LedgerCategory[],
): number {
  const own = summary.categories.find((c) => c.category_id === id)
  if (own && own.budget_minor_jpy != null) return own.spent_minor_jpy
  const family = familyOf(id, categories)
  return summary.categories
    .filter((c) => family.has(c.category_id))
    .reduce((sum, c) => sum + c.spent_minor_jpy, 0)
}

/** 분류별 지출. 상위 분류의 예산에 이미 더해진 하위 분류는 뺀다 */
export function distinctCategories(
  summary: Pick<LedgerSummary, 'categories'>,
  categories: readonly LedgerCategory[],
) {
  const whole = new Set(
    summary.categories.filter((c) => c.budget_minor_jpy != null).map((c) => c.category_id),
  )
  const parent = new Map(categories.map((c) => [c.id, c.parent_id]))
  return summary.categories.filter((c) => {
    const up = parent.get(c.category_id)
    return !(up && whole.has(up))
  })
}

/** 가운데 값. 두 값의 평균은 반올림한다 */
export function medianMinor(values: readonly number[]): number {
  if (values.length === 0) return 0
  const sorted = [...values].sort((a, b) => a - b)
  const at = sorted.length >> 1
  if (sorted.length % 2 === 1) return sorted[at]
  const sum = BigInt(sorted[at - 1]) + BigInt(sorted[at])
  return Number((sum + (sum < 0n ? 0n : 1n)) / 2n)
}

/** 정수 퍼센트. 소수점 아래는 버린다 */
export function percentOf(value: number, total: number): number {
  return total > 0 ? Number((BigInt(value) * 100n) / BigInt(total)) : 0
}

/* ───────── 비율과 환율의 글자 ───────── */

/** 10000분의 1 단위 정수를 퍼센트 글자로 바꾼다. 363은 `3.63`이다 */
export function bpsToText(bps: number): string {
  return minorToInput(bps, 'USD').replace(/\.?0+$/, '') || '0'
}

/** 퍼센트 글자를 10000분의 1 단위 정수로 바꾼다. 소수 둘째 자리까지 받는다 */
export function textToBps(text: string, max = 10_000): number | null {
  const bps = parseMinorInput(text, 'USD')
  return bps === null || bps < 0 || bps > max ? null : bps
}

/** 서버의 환율 문자열을 여섯 자리까지만 보인다. 계산에는 쓰지 않는다 */
export function shortRate(rate: string): string {
  const [whole, fraction = ''] = rate.split('.')
  const kept = fraction.slice(0, 6).replace(/0+$/, '')
  return kept ? `${whole}.${kept}` : whole
}
