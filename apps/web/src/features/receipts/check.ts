import type { Receipt, ReceiptCheck } from '@/api/types'
import type { DraftLine, ReceiptDraft } from './draft'

/**
 * 고치는 동안 보이는 계산 검사(문서 04 「계산 검사」). 저장한 뒤의 판정은 서버의 `checks`이다.
 * 금액은 최소 단위 정수이고, 수량을 곱하거나 비율로 나눌 때는 BigInt 분수로 계산해 한 번만 반올림한다.
 */

export type CheckCode = ReceiptCheck['code']

export interface CheckResult {
  /** off는 식이 맞지 않음, unknown은 비교할 값이 없음 */
  status: 'ok' | 'off' | 'unknown'
  /** 품목으로 계산한 합계에서 적힌 합계를 뺀 값. 비교할 수 없으면 null이다 */
  gap: number | null
  failed: CheckCode[]
  /** 수량과 단가의 곱이 금액과 다른 품목의 `key` */
  badLines: ReadonlySet<string>
}

interface Fraction {
  n: bigint
  d: bigint
}

/** `2`, `0.35` 같은 십진수 문자열 */
export function parseDecimal(text: string): Fraction | null {
  const m = /^(\d+)(?:\.(\d+))?$/.exec(text.trim())
  if (!m) return null
  const fraction = m[2] ?? ''
  return { n: BigInt(m[1] + fraction), d: 10n ** BigInt(fraction.length) }
}

const abs = (v: bigint) => (v < 0n ? -v : v)

/** n/d를 가장 가까운 정수로. 정확히 가운데이면 0에서 먼 쪽 */
export function roundDiv(n: bigint, d: bigint): number {
  const sign = n < 0n !== d < 0n ? -1n : 1n
  const den = abs(d)
  return Number(sign * ((2n * abs(n) + den) / (2n * den)))
}

export const lineNet = (l: Pick<DraftLine, 'amount_minor' | 'discount_minor'>): number =>
  (l.amount_minor ?? 0) - (l.discount_minor ?? 0)

export const itemsNet = (lines: readonly DraftLine[]): number =>
  lines.reduce((sum, l) => sum + lineNet(l), 0)

/** 수량 × 단가 = 금액. 1까지 다를 수 있고, 무게로 파는 품목(정수가 아닌 수량)은 보지 않는다 */
function lineMatches(l: DraftLine): boolean {
  if (l.amount_minor === null || !l.quantity || l.unit_price_minor === null) return true
  const q = parseDecimal(l.quantity)
  if (!q || q.n % q.d !== 0n) return true
  return abs((q.n / q.d) * BigInt(l.unit_price_minor) - BigInt(l.amount_minor)) <= 1n
}

export function checkDraft(receipt: Receipt, draft: ReceiptDraft): CheckResult {
  const badLines = new Set(draft.lines.filter((l) => !lineMatches(l)).map((l) => l.key))
  const total = draft.total_minor
  if (total === null) return { status: 'off', gap: null, failed: [], badLines }

  const items = itemsNet(draft.lines)
  const net = items - receipt.discounts.reduce((sum, d) => sum + d.amount_minor, 0)
  const withTax = receipt.tax_minor == null ? null : net + receipt.tax_minor
  const byCode = new Map(receipt.checks.map((c) => [c.code, c]))
  const totalEdited = total !== receipt.total_minor

  const failed: CheckCode[] = []
  if (badLines.size > 0) failed.push('items')
  if (
    byCode.has('subtotal') &&
    receipt.subtotal_minor != null &&
    items !== receipt.subtotal_minor &&
    draft.lines.length > 0
  )
    failed.push('subtotal')
  const rates = byCode.get('rates')
  if (rates && !rates.passed) failed.push('rates')
  // 품목과 관계없이 합계와 비교하는 식. 합계를 고치면 서버가 계산한 다른 쪽 값과 다시 비교한다
  for (const code of ['rate_total', 'payments', 'korea'] as const) {
    const c = byCode.get(code)
    if (!c) continue
    const cashKrw =
      code === 'payments' &&
      draft.currency === 'KRW' &&
      receipt.payments.some((p) => p.method === 'cash')
    const passed =
      totalEdited && c.actual_minor != null
        ? Math.abs(total - c.actual_minor) <= (cashKrw ? 9 : 0)
        : c.passed
    if (!passed) failed.push(code)
  }

  let gap: number | null = null
  if (draft.lines.length > 0) {
    const gaps = [net - total, ...(withTax === null ? [] : [withTax - total])]
    // 내세와 외세 가운데 하나만 맞으면 된다. 둘 다 다르면 적힌 방식의 차이를 보인다
    gap = gaps.includes(0)
      ? 0
      : receipt.tax_mode === 'included'
        ? gaps[0]
        : receipt.tax_mode === 'excluded' && gaps.length > 1
          ? gaps[1]
          : [...gaps].sort((a, b) => Math.abs(a) - Math.abs(b))[0]
    // 세금을 포함한 품목과 아닌 품목이 섞이면 세율별 합계만 본다
    const mixed = receipt.tax_mode === 'mixed' && byCode.has('rate_total')
    if (mixed) gap = failed.includes('rate_total') ? gap : 0
    else if (gap !== 0) failed.push(receipt.tax_mode === 'excluded' ? 'excluded' : 'included')
  }

  const compared = draft.lines.length > 0 || byCode.size > 0
  return {
    status: failed.length > 0 ? 'off' : compared ? 'ok' : 'unknown',
    gap,
    failed,
    badLines,
  }
}

/**
 * 「우리 부담」으로 고른 품목의 몫. 전체 할인과 외세는 품목 금액의 비율로 나눈다.
 * 모든 품목이 우리 부담이면 null이고, 거래 금액은 합계 그대로이다.
 */
export function shareOf(total: number, lines: readonly DraftLine[]): number | null {
  if (lines.every((l) => l.ours)) return null
  const all = itemsNet(lines)
  if (all <= 0) return null
  const ours = itemsNet(lines.filter((l) => l.ours))
  const share = roundDiv(BigInt(total) * BigInt(ours), BigInt(all))
  return Math.min(total, Math.max(0, share))
}

/** 지난번 개당 가격과의 차이. 수량이 정수가 아니거나 통화가 다르면 비교하지 않는다 */
export function priceChange(
  line: DraftLine,
  last: { minor: number; currency: string } | null | undefined,
  currency: string | null,
): number | null {
  if (!last || last.currency !== currency || line.amount_minor === null) return null
  const q = parseDecimal(line.quantity || '1')
  if (!q || q.n === 0n || q.n % q.d !== 0n) return null
  return roundDiv(BigInt(lineNet(line)) * q.d, q.n) - last.minor
}

/** 다시 읽을 칸의 이름을 화면의 칸으로 바꾼다. 서버는 `total`이나 `items[3].amount`처럼 보낸다 */
export function unsureFields(unsure: readonly string[]): {
  fields: ReadonlySet<'merchant' | 'date' | 'currency' | 'total' | 'items'>
  lines: ReadonlySet<number>
} {
  const fields = new Set<'merchant' | 'date' | 'currency' | 'total' | 'items'>()
  const lines = new Set<number>()
  for (const path of unsure) {
    const at = /^items\[(\d+)\]/.exec(path)
    if (at) lines.add(Number(at[1]))
    else if (path.startsWith('items')) fields.add('items')
    else if (path.startsWith('merchant') || path.startsWith('branch')) fields.add('merchant')
    else if (path.startsWith('issued')) fields.add('date')
    else if (path.startsWith('currency')) fields.add('currency')
    else if (path === 'total' || path === 'total_minor') fields.add('total')
  }
  return { fields, lines }
}
