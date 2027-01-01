import { bad, forbidden } from './http'
import {
  buildTransaction,
  canSee,
  categoryByCode,
  changed,
  checkVersion,
  created,
  createTransaction,
  find,
  findMerchant,
  isSpending,
  list,
  patchTransaction,
  receiptsOf,
  refer,
  ruleFor,
  setReceiptVisibility,
  strip,
  suggestCategory,
  touchAccounts,
  trashTransaction,
  tripOn,
} from './ledger'
import {
  isCurrency,
  mulDiv,
  normName,
  parseRate,
  similarity10,
  splitByCategory,
  sum,
} from './money'
import { addDays, dateInTz, putPhoto, store, subOf, type ReceiptFile, type Rec } from './store'
import { nowIso, uuidv7 } from './util'

/** 영수증 인식, 계산 검사, 거래 연결. 모델을 부르지 않고 정해 둔 인식 결과를 쓴다 */

export type Outcome =
  | 'grocery'
  | 'dining'
  | 'mismatch'
  | 'krw'
  | 'usd'
  | 'refund'
  | 'two'
  | 'booking'
  | 'failed'

/** 시험이 `/__mock/receipts`로 다음 인식 결과와 걸리는 시간을 정한다 */
export const recognition = { next: [] as Outcome[], delayMs: 500 }

export function resetRecognition(): void {
  recognition.next = []
  recognition.delayMs = 500
}

// ───────── 인식 결과 ─────────

interface Line {
  name: string
  ko: string
  amount: number
  code: string
  quantity?: string
  unit?: number
  discount?: number
  rate?: string
  size?: [string, 'g' | 'ml' | 'ea']
}

interface Printed {
  fields: Rec
  lines: Line[]
}

const grocery = (milk: number): Printed => {
  const reduced = milk + 178 + 456 - 50
  const total = reduced + 1180 + 398
  return {
    fields: {
      merchant_name: '中央スーパー',
      merchant_ko: '중앙 슈퍼',
      branch: '駅前店',
      phone: '03-0000-0101',
      reg_no: 'T1234567890123',
      lang: 'ja',
      currency: 'JPY',
      subtotal_minor: total,
      total_minor: total,
      tax_mode: 'included',
      tax_minor: Math.floor((reduced * 8) / 108) + Math.floor((1578 * 10) / 110),
      taxes: [
        {
          rate: '8',
          base_minor: reduced,
          tax_minor: Math.floor((reduced * 8) / 108),
          included: true,
        },
        { rate: '10', base_minor: 1578, tax_minor: Math.floor((1578 * 10) / 110), included: true },
      ],
      payments: [{ method: 'credit', brand: 'VISA', last4: '7702', amount_minor: total }],
      points_earned: '23',
    },
    lines: [
      {
        name: '北の牛乳 1000ml',
        ko: '우유',
        amount: milk,
        code: 'food.grocery',
        rate: '8',
        size: ['1000', 'ml'],
      },
      { name: '食パン 6枚', ko: '식빵', amount: 178, code: 'food.grocery', rate: '8' },
      {
        name: '豚こま切れ 300g',
        ko: '돼지고기',
        amount: 456,
        discount: 50,
        code: 'food.grocery',
        rate: '8',
        size: ['300', 'g'],
      },
      {
        name: 'ビール 350ml×6',
        ko: '맥주',
        amount: 1180,
        code: 'food.alcohol',
        rate: '10',
        size: ['2100', 'ml'],
      },
      { name: '洗濯洗剤 詰替', ko: '세탁 세제', amount: 398, code: 'living', rate: '10' },
    ],
  }
}

const dining = (): Printed => ({
  fields: {
    merchant_name: '食堂みなと',
    merchant_ko: '식당 미나토',
    lang: 'ja',
    currency: 'JPY',
    subtotal_minor: 3160,
    tax_minor: 316,
    total_minor: 3476,
    tax_mode: 'excluded',
    taxes: [{ rate: '10', base_minor: 3160, tax_minor: 316, included: false }],
    payments: [{ method: 'credit', brand: 'JCB', last4: '1188', amount_minor: 3476 }],
    people: 2,
  },
  lines: [
    {
      name: '焼き魚定食',
      ko: '생선구이 정식',
      amount: 2360,
      quantity: '2',
      unit: 1180,
      code: 'food.eatout',
    },
    { name: '生ビール', ko: '생맥주', amount: 800, quantity: '1', unit: 800, code: 'food.eatout' },
  ],
})

const PRINTED: Record<Exclude<Outcome, 'two' | 'booking' | 'failed'>, () => Printed> = {
  grocery: () => grocery(238),
  dining,
  // 품목 한 줄을 읽지 못해 합계가 맞지 않는다
  mismatch: () => {
    const p = grocery(238)
    return { fields: { ...p.fields, cut_off: true, unsure: ['items'] }, lines: p.lines.slice(0, 4) }
  },
  krw: () => ({
    fields: {
      merchant_name: '바다식당',
      merchant_ko: '바다식당',
      reg_no: '123-45-67890',
      lang: 'ko',
      currency: 'KRW',
      issued_tz: 'Asia/Seoul',
      subtotal_minor: 25455,
      tax_minor: 2545,
      total_minor: 28000,
      tax_mode: 'included',
      taxes: [{ rate: '10', base_minor: 28000, tax_minor: 2545, included: true }],
      payments: [{ method: 'credit', brand: null, last4: '1188', amount_minor: 28000 }],
    },
    lines: [
      {
        name: '해물뚝배기',
        ko: '해물뚝배기',
        amount: 28000,
        quantity: '2',
        unit: 14000,
        code: 'food.eatout',
      },
    ],
  }),
  usd: () => ({
    fields: {
      merchant_name: 'Harbor Books',
      merchant_ko: null,
      lang: 'en',
      currency: 'USD',
      subtotal_minor: 1700,
      tax_minor: 140,
      total_minor: 1840,
      tax_mode: 'excluded',
      payments: [{ method: 'credit', brand: 'VISA', last4: '1188', amount_minor: 1840 }],
    },
    lines: [{ name: 'Travel guide', ko: '여행 안내서', amount: 1700, code: 'education' }],
  }),
  refund: () => ({
    fields: {
      kind: 'refund',
      merchant_name: '北町衣料',
      merchant_ko: '기타마치 의류',
      lang: 'ja',
      currency: 'JPY',
      total_minor: 3900,
      tax_mode: 'included',
      payments: [{ method: 'credit', brand: null, last4: '4321', amount_minor: 3900 }],
    },
    lines: [{ name: 'シャツ 返品', ko: '셔츠 반품', amount: 3900, code: 'clothing' }],
  }),
}

/** 인식 결과를 영수증 행으로 만든다. 예시 자료도 같은 함수를 쓴다 */
export function buildReceipt(
  scan: Rec,
  seq: number,
  printed: Printed,
  issuedAt: string,
  over: Rec = {},
): Rec {
  const { fields, lines } = printed
  const tz = fields.issued_tz ?? 'Asia/Tokyo'
  const merchant = fields.merchant_name ? findMerchant(fields.merchant_name) : undefined
  const r: Rec = {
    id: uuidv7(),
    scan_id: scan.id,
    seq,
    transaction_id: null,
    kind: 'sale',
    lang: null,
    merchant_id: merchant?.id ?? null,
    merchant_name: null,
    merchant_ko: null,
    branch: null,
    phone: null,
    address: null,
    reg_no: null,
    issued_at: issuedAt,
    issued_tz: tz,
    issued_on: dateInTz(new Date(issuedAt), tz),
    time_known: true,
    currency: null,
    subtotal_minor: null,
    tax_minor: null,
    total_minor: null,
    tax_mode: 'unknown',
    taxes: [],
    discounts: [],
    payments: [],
    points_used_minor: null,
    points_earned: null,
    receipt_no: String(store.receipts.size + 1).padStart(4, '0'),
    people: null,
    handwritten: false,
    cut_off: false,
    unsure: [],
    review_state: 'needs_review',
    duplicate_of: null,
    visibility: scan.visibility,
    owner_sub: scan.owner_sub,
    confirmed_by: null,
    confirmed_at: null,
    version: 1,
    created_at: nowIso(),
    updated_at: nowIso(),
    deleted_at: null,
    ...fields,
    ...over,
  }
  r.items = lines.map((l, i) => {
    const rule = ruleFor('item', l.name)
    return {
      id: uuidv7(),
      line: i + 1,
      name_raw: l.name,
      name_ko: l.ko,
      quantity: l.quantity ?? null,
      unit_price_minor: l.unit ?? null,
      amount_minor: l.amount,
      discount_minor: l.discount ?? 0,
      tax_rate: l.rate ?? null,
      size_value: l.size?.[0] ?? null,
      size_unit: l.size?.[1] ?? null,
      category_id: rule?.category_id ?? categoryByCode(l.code).id,
      category_source: rule ? 'rule' : 'model',
    }
  })
  return r
}

export const printedGrocery = grocery
export const printedReceipt = (o: keyof typeof PRINTED): Printed => PRINTED[o]()

// ───────── 계산 검사 ─────────

function taxOk(t: Rec): boolean {
  const rate = parseRate(t.rate)
  const n = BigInt(t.base_minor) * rate.n
  const d = 100n * rate.d + (t.included ? rate.n : 0n)
  const tax = BigInt(t.tax_minor)
  return tax === n / d || tax === (n + d - 1n) / d || tax === (2n * n + d) / (2n * d)
}

/** 인쇄되지 않은 값의 검사는 넣지 않는다 */
export function checksOf(r: Rec): Rec[] {
  const out: Rec[] = []
  const add = (code: string, expected: number | null, actual: number | null, gap = 0) =>
    out.push({
      code,
      passed: expected !== null && actual !== null && Math.abs(expected - actual) <= gap,
      expected_minor: expected,
      actual_minor: actual,
    })
  const priced = r.items.filter((i: Rec) => i.quantity && i.unit_price_minor !== null)
  for (const i of priced.slice(0, 1)) {
    const q = parseRate(i.quantity)
    add('items', i.amount_minor, mulDiv(i.unit_price_minor, Number(q.n), Number(q.d)), 1)
  }
  const items = sum(r.items.map((i: Rec) => i.amount_minor - i.discount_minor))
  const net = items - sum(r.discounts.map((d: Rec) => d.amount_minor))
  // 한국 영수증의 소계는 공급가액이라 품목의 합과 비교하지 않는다
  if (r.subtotal_minor !== null && r.currency !== 'KRW') add('subtotal', r.subtotal_minor, items)
  if (r.items.length > 0 && r.tax_mode !== 'excluded') add('included', r.total_minor, net)
  if (r.items.length > 0 && r.tax_mode === 'excluded')
    add('excluded', r.total_minor, net + (r.tax_minor ?? 0))
  const taxes = r.taxes.filter((t: Rec) => t.base_minor != null && t.tax_minor != null)
  if (taxes.length > 0) {
    out.push({
      code: 'rates',
      passed: taxes.every(taxOk),
      expected_minor: r.tax_minor,
      actual_minor: sum(taxes.map((t: Rec) => t.tax_minor)),
    })
    const total = sum(taxes.map((t: Rec) => t.base_minor + (t.included ? 0 : t.tax_minor)))
    add('rate_total', r.total_minor, total)
  }
  const paid = r.payments.filter((p: Rec) => p.amount_minor != null)
  if (paid.length > 0) add('payments', r.total_minor, sum(paid.map((p: Rec) => p.amount_minor)))
  if (r.currency === 'KRW' && r.subtotal_minor !== null)
    add('korea', r.total_minor, r.subtotal_minor + (r.tax_minor ?? 0))
  return out
}

// ───────── 응답 ─────────

export const filesOf = (scanId: string): ReceiptFile[] => store.receiptFiles.get(scanId) ?? []

/** 서명 주소를 흉내 낸 주소. PDF는 원본을 그대로 내보낸다 */
const imageUrl = (scanId: string, page: number) => `${store.origin}/files/receipt-${scanId}-${page}`

const SETTLED = ['auto_confirmed', 'total_only', 'confirmed']

/** 가격 이력에는 두 사람이 함께 보는 확정된 구매만 넣는다. 본인의 개인 영수증도 넣지 않는다 */
const priced = (): Rec[] =>
  [...store.receipts.values()].filter(
    (r) =>
      !r.deleted_at &&
      r.visibility === 'shared' &&
      r.kind === 'sale' &&
      SETTLED.includes(r.review_state),
  )

function pricePoint(r: Rec, i: Rec): Rec {
  const paid = i.amount_minor - i.discount_minor
  const q = i.quantity ? parseRate(i.quantity) : { n: 1n, d: 1n }
  const size = i.size_value ? parseRate(i.size_value) : null
  // 100g, 100ml당 가격. 개수로 파는 품목은 1개의 가격이다
  const per = i.size_unit === 'ea' ? 1 : 100
  return {
    bought_on: r.issued_on,
    merchant_name: r.merchant_name,
    unit_price: { minor: mulDiv(paid, Number(q.d), Number(q.n)), currency: r.currency },
    per_unit: size
      ? `${mulDiv(paid * per, Number(size.d), Number(size.n))} ${r.currency}/${per === 1 ? '' : per}${i.size_unit}`
      : null,
    receipt_id: r.id,
  }
}

const sameItem = (a: Rec, b: Rec) =>
  a.size_unit === b.size_unit && similarity10(a.name_raw, b.name_raw) >= 7

export function priceHistory(q: string): Rec[] {
  const term = normName(q)
  const groups: { item: Rec; points: Rec[] }[] = []
  const receipts = priced().sort((a, b) => b.issued_on.localeCompare(a.issued_on))
  for (const r of receipts)
    for (const i of r.items) {
      if (!normName(`${i.name_raw}${i.name_ko ?? ''}`).includes(term)) continue
      const g = groups.find((x) => sameItem(x.item, i))
      if (g) g.points.push(pricePoint(r, i))
      else groups.push({ item: i, points: [pricePoint(r, i)] })
    }
  return groups.map(({ item, points }) => ({
    name: item.name_ko ?? item.name_raw,
    points,
    lowest: [...points].sort((a, b) => a.unit_price.minor - b.unit_price.minor)[0],
  }))
}

function lastPrice(r: Rec, i: Rec): Rec | null {
  const before = priced()
    .filter((x) => x.id !== r.id && r.issued_on && x.issued_on <= r.issued_on)
    .sort((a, b) => b.issued_on.localeCompare(a.issued_on))
  for (const x of before) {
    const same = x.items.find((y: Rec) => sameItem(y, i))
    if (same) return pricePoint(x, same)
  }
  return null
}

/** 금액과 통화가 같은 거래의 연결 점수. 60점 이상만 후보로 보인다 */
function candidates(r: Rec, user: string): Rec[] {
  if (r.total_minor === null || !r.issued_on) return []
  const last4 = r.payments.map((p: Rec) => p.last4).find(Boolean)
  return list('transaction', user)
    .filter(
      (t) =>
        isSpending(t) &&
        t.total.minor === r.total_minor &&
        t.total.currency === r.currency &&
        t.booked_on >= addDays(r.issued_on, -1) &&
        t.booked_on <= addDays(r.issued_on, 7) &&
        receiptsOf(t.id).length === 0,
    )
    .flatMap((t) => {
      const mask = store.accounts.get(t.entries[0].account_id)?.mask
      if (last4 && mask && last4 !== mask) return []
      const minutes = Math.abs(Date.parse(t.occurred_at) - Date.parse(r.issued_at)) / 60_000
      let score =
        50 + (minutes <= 5 ? 25 : minutes <= 10 ? 15 : t.booked_on === r.issued_on ? 5 : 0)
      if (last4 && mask) score += 15
      const name = t.merchant_name ?? store.merchants.get(t.merchant_id)?.name
      if (name && r.merchant_name) score += similarity10(name, r.merchant_name)
      return score < 60
        ? []
        : [
            {
              transaction_id: t.id,
              score,
              merchant_name: name ?? null,
              booked_on: t.booked_on,
              total: t.total,
            },
          ]
    })
    .sort((a, b) => b.score - a.score)
}

function suggest(r: Rec, user: string): Rec {
  const accounts = list('account', user).filter((a) => !a.closed_at && a.issuer !== 'journey-v3')
  const last4 = r.payments.map((p: Rec) => p.last4).find(Boolean)
  const account =
    accounts.find((a) => last4 && a.mask === last4) ??
    accounts.find((a) => a.kind === 'credit_card' && a.visibility === 'shared')
  const merchant = r.merchant_id ? store.merchants.get(r.merchant_id) : undefined
  const sums = new Map<string, number>()
  for (const i of r.items)
    if (i.category_id) sums.set(i.category_id, (sums.get(i.category_id) ?? 0) + i.amount_minor)
  const largest = [...sums].sort((a, b) => b[1] - a[1])[0]?.[0]
  const scanTrip = store.receiptScans.get(r.scan_id)?.trip_id
  return {
    category_id: suggestCategory(r.merchant_name, r.merchant_id)?.id ?? largest ?? null,
    account_id: account?.id ?? null,
    scope: r.visibility === 'private' ? 'personal' : (merchant?.default_scope ?? 'shared'),
    trip_id: scanTrip ?? (r.issued_on ? tripOn(r.issued_on)?.id : null) ?? null,
    place_id: null,
    visit_id: null,
    card_id: null,
    matches: r.transaction_id ? [] : candidates(r, user),
  }
}

/** 거래가 휴지통에 있거나 볼 수 없으면 연결을 보이지 않는다 */
function linked(r: Rec, user: string): Rec | null {
  const t = r.transaction_id ? store.transactions.get(r.transaction_id) : undefined
  return t && !t.deleted_at && canSee('transaction', t, user) ? t : null
}

export function receiptOut(r: Rec, user: string): Rec {
  const original = r.duplicate_of ? store.receipts.get(r.duplicate_of) : undefined
  return {
    ...strip(r),
    transaction_id: linked(r, user)?.id ?? null,
    duplicate_of: original && canSee('receipt', original, user) ? original.id : null,
    checks: checksOf(r),
    items: r.items.map((i: Rec) => ({ ...i, last_price: lastPrice(r, i) })),
    images: filesOf(r.scan_id).map((f) => ({
      page: f.page,
      url: imageUrl(r.scan_id, f.page),
      width_px: f.width_px ?? null,
      height_px: f.height_px ?? null,
    })),
    suggested: suggest(r, user),
  }
}

export function scanOut(s: Rec, user: string): Rec {
  return {
    ...strip(s),
    receipt_ids: [...store.receipts.values()]
      .filter((r) => r.scan_id === s.id && !r.deleted_at && canSee('receipt', r, user))
      .map((r) => r.id),
  }
}

export const firstImage = (scanId: string): string | null =>
  filesOf(scanId).length > 0 ? imageUrl(scanId, 1) : null

// ───────── 등록과 인식 ─────────

export function newScan(b: Rec, user: string): Rec {
  return {
    id: b.id,
    source: b.source,
    owner_sub: subOf(user),
    visibility: b.visibility ?? 'shared',
    trip_id: b.trip_id ?? null,
    captured_at: b.captured_at ?? null,
    captured_tz: b.captured_tz ?? null,
    state: 'uploading',
    doc_type: null,
    device_draft: b.device_draft,
    failure_code: null,
    booking: null,
    version: 1,
    created_at: nowIso(),
    updated_at: nowIso(),
    deleted_at: null,
  }
}

/** 같은 파일로 만든 영수증. 상대의 개인 영수증은 알리지 않는다 */
export function sameFileReceipts(hashes: string[], user: string, except = ''): Rec[] {
  return list('receipt', user).filter(
    (r) => r.scan_id !== except && filesOf(r.scan_id).some((f) => hashes.includes(f.sha256_hex)),
  )
}

export function startReading(scan: Rec, user: string): void {
  changed('receipt_scan', scan, () => {
    scan.state = 'queued'
    scan.failure_code = null
  })
  const outcome = recognition.next.shift() ?? 'grocery'
  const later = (ms: number, run: () => void) =>
    setTimeout(() => {
      // 초기화하거나 휴지통으로 옮긴 영수증은 이어서 읽지 않는다
      if (store.receiptScans.get(scan.id) === scan && !scan.deleted_at) run()
    }, ms)
  later(recognition.delayMs / 2, () =>
    changed('receipt_scan', scan, () => (scan.state = 'reading')),
  )
  later(recognition.delayMs, () => finishReading(scan, outcome, user))
}

function finishReading(scan: Rec, outcome: Outcome, user: string): void {
  if (outcome === 'failed') {
    changed('receipt_scan', scan, () => {
      scan.state = 'failed'
      scan.failure_code = 'MODEL_UNAVAILABLE'
    })
    return
  }
  if (outcome === 'booking') {
    changed('receipt_scan', scan, () => {
      scan.state = 'done'
      scan.doc_type = 'booking'
      scan.booking = scan.trip_id ? bookingDraft(scan.trip_id) : null
    })
    return
  }
  // 다시 읽으면 아직 확정하지 않은 결과만 바꾼다
  const old = [...store.receipts.values()].filter((r) => r.scan_id === scan.id && !r.deleted_at)
  for (const r of old)
    if (!SETTLED.includes(r.review_state)) changed('receipt', r, () => (r.deleted_at = nowIso()))
  const kept = old.filter((r) => !r.deleted_at).length
  const same = sameFileReceipts(
    filesOf(scan.id).map((f) => f.sha256_hex),
    user,
    scan.id,
  )[0]
  const names = outcome === 'two' ? (['grocery', 'dining'] as const) : ([outcome] as const)
  const at = scan.captured_at ?? nowIso()
  if (kept === 0)
    names.forEach((name, i) =>
      created(
        'receipt',
        buildReceipt(scan, i + 1, PRINTED[name](), new Date(at).toISOString(), {
          ...(same ? { review_state: 'duplicate', duplicate_of: same.id } : {}),
        }),
      ),
    )
  changed('receipt_scan', scan, () => {
    scan.state = 'done'
    scan.doc_type = 'receipt'
  })
}

function bookingDraft(tripId: string): Rec {
  const media = putPhoto(tripId, uuidv7(), { media_type: 'voucher', ai_status: 'done' }, 3)
  return {
    category: 'lodging',
    title: '바닷가 호텔',
    booking_ref: 'HB-1024',
    start_at: null,
    end_at: null,
    place_name: '바닷가 호텔',
    place_name_local: '海辺ホテル',
    cost_amount: 18000,
    cost_currency: 'JPY',
    details: { category: 'lodging', hotel_type: 'hotel' },
    media_id: media.id,
  }
}

// ───────── 확인 ─────────

export function patchReceipt(r: Rec, b: Rec, user: string): Rec {
  checkVersion('receipt', r, b.version)
  const { version: _version, items, visibility, ...fields } = b
  if (visibility === 'private' && r.owner_sub !== subOf(user))
    throw forbidden('영수증을 올린 사람만 개인 자료로 바꿀 수 있습니다.')
  if (b.merchant_id) refer('merchant', b.merchant_id, user)
  if (b.currency && !isCurrency(b.currency)) throw bad(`지원하지 않는 통화입니다: ${b.currency}`)
  const nextItems = items?.map((i: Rec, n: number) => {
    const old = r.items.find((x: Rec) => x.id === i.id)
    if (i.id && !old) throw bad('영수증에 없는 품목입니다.')
    if (i.category_id) refer('category', i.category_id, user)
    const byUser = i.category_id !== undefined && i.category_id !== old?.category_id
    return {
      id: uuidv7(),
      name_ko: null,
      quantity: null,
      unit_price_minor: null,
      discount_minor: 0,
      tax_rate: null,
      size_value: null,
      size_unit: null,
      category_id: null,
      category_source: null,
      ...old,
      ...i,
      line: n + 1,
      ...(byUser ? { category_source: i.category_id ? 'user' : null } : {}),
    }
  })
  changed('receipt', r, () => {
    Object.assign(r, fields)
    if (nextItems) r.items = nextItems
    if (b.merchant_name !== undefined && b.merchant_id === undefined)
      r.merchant_id = b.merchant_name ? (findMerchant(b.merchant_name)?.id ?? null) : null
    if (b.issued_at) {
      r.time_known = true
      r.issued_at = new Date(b.issued_at).toISOString()
      if (!b.issued_on) r.issued_on = dateInTz(new Date(b.issued_at), r.issued_tz ?? 'Asia/Tokyo')
    }
    // 사람이 고친 칸은 더 이상 읽기 어려운 칸이 아니다
    r.unsure = r.unsure.filter((u: string) => !(u in b) && !(`${u}_minor` in b))
  })
  if (visibility) {
    const t = linked(r, user)
    if (t && t.visibility !== visibility)
      patchTransaction(t, { version: t.version, visibility }, user)
    setReceiptVisibility(r, visibility)
  }
  return r
}

/** 확정할 때 만들 거래의 본문. 거래 금액은 「우리 부담」이 있으면 그 금액이다 */
export function receiptTransaction(r: Rec, b: Rec, user: string): Rec {
  if (r.total_minor === null || !r.currency || !r.issued_on)
    throw bad('합계, 통화, 날짜를 채운 뒤 저장하십시오.')
  const s = suggest(r, user)
  const accountId = b.account_id ?? s.account_id
  if (!accountId) throw bad('계정을 고르십시오.')
  const minor = b.our_share_minor ?? r.total_minor
  if (minor < 0 || minor > r.total_minor) throw bad('우리 부담은 합계를 넘을 수 없습니다.')
  const type = r.kind === 'refund' || r.kind === 'void' ? 'refund' : 'expense'
  const total = { minor, currency: r.currency }
  const original =
    type === 'refund'
      ? list('transaction', user).find(
          (t) =>
            t.type === 'expense' &&
            t.merchant_id === r.merchant_id &&
            t.total.minor === r.total_minor &&
            t.total.currency === r.currency &&
            t.booked_on <= r.issued_on &&
            t.booked_on >= addDays(r.issued_on, -60),
        )
      : undefined
  const points = b.our_share_minor === undefined ? (r.points_used_minor ?? 0) : 0
  const wallet = list('account', user).find((a) => a.kind === 'points' && !a.closed_at)
  return {
    id: uuidv7(),
    type,
    occurred_at: r.issued_at ?? `${r.issued_on}T12:00:00+09:00`,
    occurred_tz: r.issued_tz ?? 'Asia/Tokyo',
    total,
    merchant_name: r.merchant_name,
    ...(r.merchant_id ? { merchant_id: r.merchant_id } : {}),
    trip_id: b.trip_id !== undefined ? b.trip_id : s.trip_id,
    card_id: b.card_id ?? null,
    place_id: b.place_id ?? null,
    visit_id: b.visit_id ?? null,
    refund_of: original?.id ?? null,
    scope: b.scope ?? s.scope,
    visibility: r.visibility,
    ...(points > 0 && wallet && type === 'expense' && r.currency === 'JPY'
      ? {
          entries: [
            { account_id: accountId, amount_minor: points - minor },
            { account_id: wallet.id, amount_minor: -points },
          ],
        }
      : { account_id: accountId }),
    splits: receiptSplits(r, b, minor * (type === 'refund' ? -1 : 1), s.category_id),
  }
}

/** 분류 하나를 고르거나 `split_by_item`이 false이면 한 줄이고, 아니면 품목 분류별로 나눈다 */
function receiptSplits(r: Rec, b: Rec, minor: number, suggested: string | null): Rec[] {
  const single = b.category_id ?? suggested ?? categoryByCode('misc').id
  const byItem = b.split_by_item ?? b.category_id === undefined
  if (!byItem || r.items.length === 0) return [{ category_id: single, amount_minor: minor }]
  const parts = splitByCategory(
    r.items.map((i: Rec) => ({
      category: i.category_id ?? single,
      minor: i.amount_minor - i.discount_minor,
    })),
    minor,
  )
  return parts.map((p) => {
    const own = r.items.filter((i: Rec) => (i.category_id ?? single) === p.category)
    return {
      category_id: p.category,
      amount_minor: p.minor,
      receipt_item_id: own.length === 1 ? own[0].id : null,
    }
  })
}

const CONTENT = ['merchant_id', 'merchant_name', 'occurred_at', 'occurred_tz'] as const

/**
 * 거래로 저장한다.
 * - `transaction_id`가 있으면 그 거래에 붙이고, 가게와 분류를 영수증의 값으로 바꾼다.
 * - 없으면 새 거래를 만든다. 다른 거래에 붙어 있던 영수증이면 그 거래를 원래대로 돌리고 새 거래로 나눈다.
 * - 이 영수증으로 만든 거래가 이미 있으면 그 거래를 고친다.
 */
export function confirmReceipt(r: Rec, b: Rec, user: string): Rec {
  checkVersion('receipt', r, b.version)
  if (b.category_id) refer('category', b.category_id, user)
  const current = linked(r, user)
  let t: Rec
  if (b.transaction_id) {
    const target = find('transaction', b.transaction_id, user)
    if (!isSpending(target)) throw bad('지출이나 환불 거래에만 연결할 수 있습니다.')
    if (target.visibility !== r.visibility) throw bad('공개 범위가 다른 거래입니다.')
    const before = snapshot(target)
    t = attach(r, b, target, user)
    if (current && current.id !== target.id) detach(r, current)
    if (current?.id !== target.id) r._attached = before
  } else {
    const body = receiptTransaction(r, b, user)
    if (current && !r._attached) {
      const { id: _id, trip_id, type: _type, refund_of: _refund, ...rest } = body
      t = patchTransaction(
        current,
        { ...rest, version: current.version, ...(b.trip_id !== undefined ? { trip_id } : {}) },
        user,
      )
    } else {
      t = createTransaction(body, user)
      if (current) detach(r, current)
      delete r._attached
    }
  }
  changed('receipt', r, () => {
    r.transaction_id = t.id
    r.merchant_id = t.merchant_id
    r.review_state = 'confirmed'
    r.duplicate_of = null
    r.confirmed_by = subOf(user)
    r.confirmed_at = nowIso()
  })
  // 거래의 receipt_ids가 바뀌었으므로 거래도 알린다
  changed('transaction', t, () => {})
  return t
}

const snapshot = (t: Rec): Rec =>
  structuredClone({
    ...Object.fromEntries(CONTENT.map((k) => [k, t[k]])),
    splits: t.splits,
    review_state: t.review_state,
  })

function attach(r: Rec, b: Rec, t: Rec, user: string): Rec {
  const same = t.total.minor === r.total_minor && t.total.currency === r.currency
  const sign = t.type === 'refund' ? -1 : 1
  const suggested = b.category_id ?? t.splits[0].category_id
  return patchTransaction(
    t,
    {
      version: t.version,
      ...(r.merchant_id ? { merchant_id: r.merchant_id } : {}),
      merchant_name: r.merchant_name,
      ...(same ? { splits: receiptSplits(r, b, sign * r.total_minor, suggested) } : {}),
      ...(b.scope ? { scope: b.scope } : {}),
      ...(b.trip_id !== undefined ? { trip_id: b.trip_id } : {}),
      ...(b.card_id !== undefined ? { card_id: b.card_id } : {}),
    },
    user,
  )
}

/** 붙이기 전의 가게와 분류로 되돌린다 */
function detach(r: Rec, t: Rec): void {
  const before = r._attached
  changed('transaction', t, () => {
    if (before) Object.assign(t, structuredClone(before))
  })
  touchAccounts(t)
}

/** 가계부에서 뺀다. 이 영수증으로 만든 거래는 휴지통으로 옮기고, 붙인 거래는 원래대로 되돌린다 */
export function rejectReceipt(r: Rec, version: number, user: string): Rec {
  checkVersion('receipt', r, version)
  const t = linked(r, user)
  if (t && r._attached) detach(r, t)
  else if (t) trashTransaction(t)
  changed('receipt', r, () => {
    delete r._attached
    r.transaction_id = null
    r.review_state = 'rejected'
  })
  return r
}

/** 예시 자료용. 변경 기록 없이 확정된 상태로 만든다 */
export function seedConfirmed(r: Rec, user: string, state = 'confirmed', body: Rec = {}): void {
  const t = buildTransaction(receiptTransaction(r, { trip_id: null, ...body }, user), user)
  store.transactions.set(t.id, t)
  Object.assign(r, {
    transaction_id: t.id,
    review_state: state,
    confirmed_by: state === 'confirmed' ? subOf(user) : null,
    confirmed_at: state === 'confirmed' ? r.issued_at : null,
  })
}
