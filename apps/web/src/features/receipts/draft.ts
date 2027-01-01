import type { Receipt, ReceiptItemInput, ReceiptPatchRequest } from '@/api/types'
import { isoToZonedLocal, zonedLocalToIso } from '@/lib/format'
import { minorToInput, parseMinorInput } from '@/lib/money'

/** 영수증 확인 화면에서 고치는 값. 저장할 때 바뀐 칸만 보낸다 */
export interface DraftLine {
  /** 화면에서만 쓰는 이름. 나눈 품목은 아직 서버의 ID가 없다 */
  key: string
  id?: string
  /** 원본에서 몇 번째 줄인지. 나눈 품목은 나누기 전의 줄을 가리킨다 */
  line: number
  name_raw: string
  name_ko: string | null
  quantity: string | null
  unit_price_minor: number | null
  amount_minor: number | null
  discount_minor: number | null
  tax_rate: string | null
  category_id: string | null
  /** 우리 부담에 넣는지. 서버에는 합친 금액(`our_share_minor`)만 보낸다 */
  ours: boolean
}

export interface ReceiptDraft {
  merchant_name: string
  issued_on: string | null
  currency: string
  total_minor: number | null
  visibility: Receipt['visibility']
  lines: DraftLine[]
}

export function draftOf(r: Receipt): ReceiptDraft {
  return {
    merchant_name: r.merchant_name ?? '',
    issued_on: r.issued_on ?? null,
    currency: r.currency ?? 'JPY',
    total_minor: r.total_minor ?? null,
    visibility: r.visibility,
    lines: r.items.map((i) => ({
      key: i.id,
      id: i.id,
      line: i.line,
      name_raw: i.name_raw,
      name_ko: i.name_ko ?? null,
      quantity: i.quantity ?? null,
      unit_price_minor: i.unit_price_minor ?? null,
      amount_minor: i.amount_minor,
      discount_minor: i.discount_minor,
      tax_rate: i.tax_rate ?? null,
      category_id: i.category_id ?? null,
      ours: true,
    })),
  }
}

let seq = 0
const newKey = () => `new-${++seq}`

/** 한 품목을 두 줄로 나눈다. 금액의 합은 그대로이고, 홀수이면 앞줄이 1 크다 */
export function splitLine(lines: readonly DraftLine[], key: string): DraftLine[] {
  return lines.flatMap((l) => {
    if (l.key !== key || l.amount_minor === null) return [l]
    const half = (v: number) => Number(BigInt(v) / 2n)
    const amount = half(l.amount_minor)
    const discount = half(l.discount_minor ?? 0)
    // 나눈 뒤에는 인쇄된 수량과 단가가 금액과 맞지 않는다
    const part = { ...l, quantity: null, unit_price_minor: null }
    return [
      {
        ...part,
        amount_minor: l.amount_minor - amount,
        discount_minor: (l.discount_minor ?? 0) - discount,
      },
      { ...part, key: newKey(), id: undefined, amount_minor: amount, discount_minor: discount },
    ]
  })
}

/** 읽지 못한 품목을 더한다. `amount`는 합계와의 차이처럼 미리 넣을 금액 */
export function addLine(
  lines: readonly DraftLine[],
  name: string,
  amount: number | null,
): DraftLine[] {
  return [
    ...lines,
    {
      key: newKey(),
      line: Math.max(0, ...lines.map((l) => l.line)),
      name_raw: name,
      name_ko: null,
      quantity: null,
      unit_price_minor: null,
      amount_minor: amount,
      discount_minor: 0,
      tax_rate: null,
      category_id: null,
      ours: true,
    },
  ]
}

/** 엔 1200을 달러로 바꾸면 12.00이 아니라 1200.00이다. 인쇄된 숫자를 지키고 최소 단위만 바꾼다 */
export function changeCurrency(draft: ReceiptDraft, to: string): ReceiptDraft {
  const move = (minor: number | null) => {
    if (minor === null) return null
    const text = minorToInput(minor, draft.currency)
    return parseMinorInput(text, to) ?? parseMinorInput(text.replace(/\.\d*$/, ''), to)
  }
  return {
    ...draft,
    currency: to,
    total_minor: move(draft.total_minor),
    lines: draft.lines.map((l) => ({
      ...l,
      unit_price_minor: move(l.unit_price_minor),
      amount_minor: move(l.amount_minor),
      discount_minor: move(l.discount_minor),
    })),
  }
}

const toInput = (l: DraftLine): ReceiptItemInput => ({
  ...(l.id ? { id: l.id } : {}),
  name_raw: l.name_raw,
  name_ko: l.name_ko,
  quantity: l.quantity,
  unit_price_minor: l.unit_price_minor,
  amount_minor: l.amount_minor ?? 0,
  discount_minor: l.discount_minor ?? 0,
  tax_rate: l.tax_rate,
  category_id: l.category_id,
})

/** 금액이나 이름이 빈 품목이 있으면 품목을 저장할 수 없다 */
export const linesReady = (lines: readonly DraftLine[]): boolean =>
  lines.every((l) => l.amount_minor !== null && l.name_raw.trim() !== '')

export type ReceiptChanges = Omit<ReceiptPatchRequest, 'version'>

/** 바뀐 칸만 모은다. 바뀐 것이 없으면 null이다 */
export function changesOf(r: Receipt, draft: ReceiptDraft, items = true): ReceiptChanges | null {
  const was = draftOf(r)
  const out: ReceiptChanges = {}
  const name = draft.merchant_name.trim()
  if (name !== was.merchant_name) out.merchant_name = name || null
  if (draft.issued_on && draft.issued_on !== was.issued_on) {
    out.issued_on = draft.issued_on
    // 인쇄된 시각은 그대로 두고 날짜만 옮긴다
    const tz = r.issued_tz
    if (r.issued_at && r.time_known && tz) {
      const time = isoToZonedLocal(r.issued_at, tz).slice(11)
      const at = zonedLocalToIso(`${draft.issued_on}T${time}`, tz)
      if (at) {
        out.issued_at = at
        out.issued_tz = tz
      }
    }
  }
  if (draft.currency !== r.currency) out.currency = draft.currency
  if (draft.total_minor !== null && draft.total_minor !== was.total_minor)
    out.total_minor = draft.total_minor
  if (draft.visibility !== was.visibility) out.visibility = draft.visibility
  if (items) {
    const next = draft.lines.map(toInput)
    if (JSON.stringify(next) !== JSON.stringify(was.lines.map(toInput))) out.items = next
  }
  return Object.keys(out).length > 0 ? out : null
}

/** 분류가 생활용품이고 1만 엔 이상인 품목. 보증 기간을 적어 두면 좋은 물건이다 */
export function needsWarranty(draft: ReceiptDraft, livingId: string | undefined): boolean {
  return (
    draft.currency === 'JPY' &&
    livingId !== undefined &&
    draft.lines.some(
      (l) =>
        l.category_id === livingId && (l.amount_minor ?? 0) - (l.discount_minor ?? 0) >= 10_000,
    )
  )
}

/** 1년 뒤 같은 날. 2월 29일이면 2월 28일 */
export function oneYearAfter(date: string): string {
  const year = String(Number(date.slice(0, 4)) + 1).padStart(4, '0')
  return date.endsWith('-02-29') ? `${year}-02-28` : `${year}${date.slice(4)}`
}
