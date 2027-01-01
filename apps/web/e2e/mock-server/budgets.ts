import { categoryFamily, isSpending, list, moneyToJpy } from './ledger'
import { sum } from './money'
import { addDays, dateInTz, store, type Rec } from './store'

/** 기간별 지출과 예산. 가계부 화면의 요약과 동기화가 함께 쓴다 */

const today = () => dateInTz(new Date(), 'Asia/Tokyo')

export const counted = (t: Rec) => isSpending(t) && t.status !== 'voided'

/** 지출은 양수, 환불은 음수이다. 분류를 고르면 그 분류로 나눈 금액만 더한다 */
export const spent = (rows: Rec[], family?: Set<string>): number =>
  sum(
    rows
      .filter(counted)
      .flatMap((t) => t.splits)
      .filter((s) => !family || family.has(s.category_id))
      .map((s) => s.base_minor_jpy),
  )

/** 월 시작일부터 다음 달 시작일 전날까지 */
export function period(month: string): { from: string; to: string } {
  const day = store.household.month_start_day
  const from = `${month}-${String(day).padStart(2, '0')}`
  const next = new Date(`${from}T00:00:00Z`)
  next.setUTCMonth(next.getUTCMonth() + 1)
  return { from, to: addDays(next.toISOString().slice(0, 10), -1) }
}

export function shiftMonth(month: string, n: number): string {
  const d = new Date(`${month}-01T00:00:00Z`)
  d.setUTCMonth(d.getUTCMonth() + n)
  return d.toISOString().slice(0, 7)
}

export const between = (user: string, from: string, to: string) =>
  list('transaction', user).filter((t) => t.booked_on >= from && t.booked_on <= to)

/** 예산 하나의 기간에 쓴 돈. 개인 예산은 주인이 개인 지출로 쓴 돈만 센다 */
function spentFor(b: Rec, rows: Rec[]): number {
  const own = b.owner_sub
    ? rows.filter((t) => t.scope === 'personal' && t.created_by === b.owner_sub)
    : rows
  return spent(own, b.category_id ? categoryFamily(b.category_id) : undefined)
}

/** 지난달에서 넘어온 금액. 열두 달까지 거슬러 계산한다 */
function carried(b: Rec, user: string, depth = 12): number {
  if (b.kind !== 'monthly' || b.rollover === 'none' || depth === 0) return 0
  const month = shiftMonth(b.month.slice(0, 7), -1)
  const before = list('budget', user).find(
    (x) =>
      x.month === `${month}-01` &&
      x.category_id === b.category_id &&
      x.owner_sub === b.owner_sub &&
      x.amount.currency === b.amount.currency,
  )
  if (!before) return 0
  const { from, to } = period(month)
  const left =
    before.amount.minor +
    carried(before, user, depth - 1) -
    spentFor(before, between(user, from, to))
  return b.rollover === 'surplus' ? Math.max(0, left) : left
}

export const budgetOut = (b: Rec, user: string): Rec => ({ ...b, carried_minor: carried(b, user) })
export const budgetJpy = (b: Rec, user: string): number =>
  moneyToJpy({ ...b.amount, minor: Math.max(0, b.amount.minor + carried(b, user)) }, today())
