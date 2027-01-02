import { recordChange } from './changes'
import { bad, forbidden, HttpError, notFound } from './http'
import {
  allocate,
  computeShares,
  divide,
  fromJpy,
  invert,
  isCurrency,
  normName,
  parseRate,
  rateText,
  sum,
  toJpy,
  type Rate,
} from './money'
import { dateInTz, dayIdFor, store, type Rec } from './store'
import { nowIso, subOf, uuidv7 } from './util'

/**
 * 가계부 자료의 공개 범위, 저장, 변경 기록.
 * 목록, 합계, 검색, 동기화는 모두 `list`와 `find`를 거치므로 상대의 개인 자료가 응답에 나오지 않는다.
 */
export type LedgerKind =
  | 'account'
  | 'category'
  | 'merchant'
  | 'category_rule'
  | 'budget'
  | 'transaction'
  | 'receipt_scan'
  | 'receipt'

export const USERS = ['seon', 'kkogu'] as const
export const SUBS = USERS.map(subOf)
const partnerOf = (user: string) => (user === 'seon' ? 'kkogu' : 'seon')
const userOf = (sub: string) => USERS.find((u) => subOf(u) === sub)!

const TABLES: Record<LedgerKind, { rows: () => Map<string, Rec>; label: string }> = {
  account: { rows: () => store.accounts, label: '계정' },
  category: { rows: () => store.categories, label: '분류' },
  merchant: { rows: () => store.merchants, label: '가게' },
  category_rule: { rows: () => store.rules, label: '분류 규칙' },
  budget: { rows: () => store.budgets, label: '예산' },
  transaction: { rows: () => store.transactions, label: '거래' },
  receipt_scan: { rows: () => store.receiptScans, label: '영수증' },
  receipt: { rows: () => store.receipts, label: '영수증' },
}

// ───────── 공개 범위 ─────────

/** null이면 두 사람 모두, 아니면 그 식별자만 볼 수 있다. 서버의 `visible_to` 열과 같다 */
function visibleTo(kind: LedgerKind, row: Rec): string | null {
  if (kind === 'budget') return row.owner_sub ?? null
  if (row.visibility !== 'private') return null
  return kind === 'transaction' ? row.created_by : row.owner_sub
}

/** 휴지통에 있는 자료와, 여행이 휴지통에 있는 여행 예산은 조회에서 뺀다 */
function alive(kind: LedgerKind, row: Rec): boolean {
  if (row.deleted_at) return false
  return kind !== 'budget' || !row.trip_id || store.trips.has(row.trip_id)
}

export function canSee(kind: LedgerKind, row: Rec, user: string): boolean {
  const only = visibleTo(kind, row)
  return only === null || only === subOf(user)
}

export const list = (kind: LedgerKind, user: string, deleted = false): Rec[] =>
  [...TABLES[kind].rows().values()].filter(
    (r) => canSee(kind, r, user) && (deleted ? !!r.deleted_at : alive(kind, r)),
  )

/** 볼 수 없는 자료는 없는 자료와 같은 404이다 */
export function find(kind: LedgerKind, id: string, user: string, deleted = false): Rec {
  const row = TABLES[kind].rows().get(id)
  if (!row || !canSee(kind, row, user) || (!deleted && !alive(kind, row)))
    throw notFound(TABLES[kind].label)
  return row
}

/** 본문에 들어온 ID가 없거나 볼 수 없으면 400이다 */
export function refer(kind: LedgerKind, id: string, user: string): Rec {
  try {
    return find(kind, id, user)
  } catch {
    throw bad(`${TABLES[kind].label}을(를) 찾을 수 없습니다.`)
  }
}

export function newId(kind: LedgerKind, id: string): string {
  if (TABLES[kind].rows().has(id)) throw bad('이미 있는 ID입니다.')
  return id
}

// ───────── 변경 기록 ─────────

/** 공동에서 개인으로 바꾸면 상대에게도 한 줄을 남긴다. 상대는 본문을 읽을 수 없으므로 `delete`를 받는다 */
function track(kind: LedgerKind, id: string, before: string | null, after: string | null): void {
  if (after === null) return recordChange(kind, id)
  recordChange(kind, id, userOf(after))
  if (before === null) recordChange(kind, id, partnerOf(userOf(after)))
}

export function created(kind: LedgerKind, row: Rec): Rec {
  TABLES[kind].rows().set(row.id, row)
  const only = visibleTo(kind, row)
  track(kind, row.id, only, only)
  return row
}

export function changed(kind: LedgerKind, row: Rec, edit: () => void): Rec {
  const before = visibleTo(kind, row)
  edit()
  row.version += 1
  if ('updated_at' in row) row.updated_at = nowIso()
  track(kind, row.id, before, visibleTo(kind, row))
  return row
}

export function removed(kind: LedgerKind, row: Rec): void {
  const only = visibleTo(kind, row)
  TABLES[kind].rows().delete(row.id)
  track(kind, row.id, only, only)
}

/** 잔액이 바뀐 계정을 알린다. 계정 행의 버전은 그대로이다 */
export function touchAccounts(...rows: Rec[]): void {
  for (const id of new Set(rows.flatMap((t) => t.entries.map((e: Rec) => e.account_id)))) {
    const a = store.accounts.get(id as string)!
    const only = visibleTo('account', a)
    track('account', a.id, only, only)
  }
}

export function checkVersion(kind: LedgerKind, row: Rec, version: number): void {
  if (row.version !== version)
    throw new HttpError(
      409,
      'VERSION_CONFLICT',
      `다른 기기에서 먼저 수정된 ${TABLES[kind].label}입니다.`,
      row.version,
    )
}

// ───────── 응답 ─────────

/** `_`로 시작하는 칸은 목 서버만 쓰는 값이다 */
export const strip = (row: Rec): Rec =>
  Object.fromEntries(Object.entries(row).filter(([k, v]) => !k.startsWith('_') && v !== undefined))

const counted = (t: Rec) => !t.deleted_at && t.status !== 'voided'

export function balanceOf(accountId: string, until = '9999-12-31'): number {
  // 공동 계정의 잔액은 두 사람에게 같아야 하므로 개인 거래도 더한다
  return sum(
    [...store.transactions.values()]
      .filter((t) => counted(t) && t.booked_on <= until)
      .flatMap((t) => t.entries.filter((e: Rec) => e.account_id === accountId))
      .map((e: Rec) => e.amount_minor),
  )
}

export function accountOut(a: Rec, user: string): Rec {
  const out: Rec = {
    ...strip(a),
    balance_minor: balanceOf(a.id),
    balance_on: dateInTz(new Date(), 'Asia/Tokyo'),
  }
  // 잔액만 공개한 계정은 상대에게 이름과 잔액만 보인다
  if (a.visibility === 'balance_only' && a.owner_sub !== subOf(user))
    for (const k of ['issuer', 'mask', 'closing_day', 'payment_day', 'settle_account_id'])
      out[k] = null
  const pays = a.settle_account_id && store.accounts.get(a.settle_account_id)
  if (pays && !canSee('account', pays, user)) out.settle_account_id = null
  return out
}

export const receiptsOf = (transactionId: string): Rec[] =>
  [...store.receipts.values()].filter((r) => r.transaction_id === transactionId && !r.deleted_at)

export function transactionOut(t: Rec, user: string): Rec {
  const m = t.merchant_id ? store.merchants.get(t.merchant_id) : undefined
  const original = t.refund_of ? store.transactions.get(t.refund_of) : undefined
  return {
    ...strip(t),
    // 원래 거래를 상대가 개인으로 바꿨으면 연결도 보이지 않는다
    refund_of: original && canSee('transaction', original, user) ? original.id : null,
    merchant_name: t.merchant_name ?? m?.name ?? null,
    merchant_name_ko: m?.name_ko ?? null,
    receipt_ids: receiptsOf(t.id)
      .filter((r) => canSee('receipt', r, user))
      .map((r) => r.id),
    media_ids: t.media_ids.filter((id: string) => store.media.has(id)),
  }
}

// ───────── 환율 ─────────

/** 그날이나 직전 고시일의 환율. JPY는 1이고, 고시되지 않는 통화는 null이다 */
export function rateOn(currency: string, date: string): { rate: Rate; date: string } | null {
  if (currency === 'JPY') return { rate: { n: 1n, d: 1n }, date }
  const on = [...store.fxRates.keys()]
    .filter((d) => d <= date)
    .sort()
    .at(-1)
  const perJpy = on && store.fxRates.get(on)![currency]
  return on && perJpy ? { rate: invert(parseRate(perJpy)), date: on } : null
}

export function crossRate(base: string, quote: string, date: string): string | null {
  const [b, q] = [rateOn(base, date), rateOn(quote, date)]
  return b && q ? rateText(divide(b.rate, q.rate)) : null
}

function jpy(minor: number, currency: string, date: string, feeBps = 0): number {
  const r = rateOn(currency, date)
  if (!r) throw bad(`${currency} 환율이 없습니다. 엔 금액을 entries에 넣으십시오.`)
  return toJpy(minor, currency, r.rate, currency === 'JPY' ? 0 : feeBps)
}

export const moneyToJpy = (m: Rec, date: string): number => jpy(m.minor, m.currency, date)

// ───────── 거래 ─────────

export const isSpending = (t: Rec): boolean => t.type === 'expense' || t.type === 'refund'

export const categoryByCode = (code: string): Rec =>
  [...store.categories.values()].find((c) => c.code === code)!

/** 상위 분류를 고르면 하위 분류도 함께 찾는다 */
export function categoryFamily(id: string): Set<string> {
  return new Set([
    id,
    ...[...store.categories.values()].filter((c) => c.parent_id === id).map((c) => c.id),
  ])
}

/** 계정 쪽 부호. 나간 돈은 음수이고 분류 쪽은 반대이다 */
const SIGN: Record<string, number> = { expense: -1, income: 1, refund: 1 }

function checkMoney(m: Rec): void {
  if (!isCurrency(m.currency)) throw bad(`지원하지 않는 통화입니다: ${m.currency}`)
  if (!Number.isSafeInteger(m.minor) || m.minor < 0) throw bad('금액은 0 이상의 정수입니다.')
}

function makeEntry(input: Rec, date: string, user: string): Rec {
  const a = refer('account', input.account_id, user)
  const estimated = input.estimated === true
  const o = input.original ?? null
  const fx = rateOn(o?.currency ?? a.currency, date)
  let base = input.amount_minor
  if (a.currency !== 'JPY') base = jpy(base, a.currency, date)
  else if (a.point_rate) base = toJpy(base, 'JPY', parseRate(a.point_rate))
  const foreign = o ? o.currency !== 'JPY' : a.currency !== 'JPY'
  return {
    id: uuidv7(),
    account_id: a.id,
    amount_minor: input.amount_minor,
    original: o,
    base_minor_jpy: base,
    fx_rate: foreign && fx ? rateText(fx.rate) : null,
    fx_date: foreign && fx ? fx.date : null,
    amount_state: estimated ? 'estimated' : 'final',
  }
}

/** 계정 하나로 낸 금액. 통화가 다르면 카드 해외 수수료를 더한 추정 금액이다 */
function singleEntry(type: string, total: Rec, accountId: string, date: string, user: string): Rec {
  const sign = SIGN[type]
  if (!sign) throw bad(`${type} 거래에는 entries가 필요합니다.`)
  const a = refer('account', accountId, user)
  if (a.currency === total.currency)
    return makeEntry({ account_id: a.id, amount_minor: sign * total.minor }, date, user)
  const inJpy = jpy(total.minor, total.currency, date, a.fx_fee_bps)
  const minor =
    a.currency === 'JPY' ? inJpy : fromJpy(inJpy, a.currency, rateOn(a.currency, date)!.rate)
  const original = { minor: sign * total.minor, currency: total.currency }
  return makeEntry(
    { account_id: a.id, amount_minor: sign * minor, original, estimated: true },
    date,
    user,
  )
}

function makeSplits(t: Rec, inputs: Rec[], user: string): Rec[] {
  const entriesBase = sum(t.entries.map((e: Rec) => e.base_minor_jpy))
  const { minor, currency } = t.total
  const sign = -(SIGN[t.type] ?? 0)
  if (sign && sum(inputs.map((s) => s.amount_minor)) !== sign * minor)
    throw bad('분류 금액의 합이 거래 금액과 다릅니다.')
  for (const s of inputs) {
    const c = refer('category', s.category_id, user)
    if (sign && (c.flow === 'income') !== (t.type === 'income'))
      throw bad('거래 종류와 맞지 않는 분류입니다.')
  }
  const bases = sign
    ? allocate(
        -entriesBase,
        inputs.map((s) => s.amount_minor),
      )
    : inputs.map((s) => jpy(s.amount_minor, currency, t.booked_on))
  return inputs.map((s, i) => ({
    id: uuidv7(),
    category_id: s.category_id,
    amount_minor: s.amount_minor,
    currency,
    base_minor_jpy: bases[i],
    receipt_item_id: s.receipt_item_id ?? null,
    memo: s.memo ?? null,
  }))
}

/** 환전처럼 통화가 다른 이체는 실제로 바꾼 비율을 외화 쪽의 환율로 쓴다 */
function fitExchange(t: Rec): void {
  const rest = sum(t.entries.map((e: Rec) => e.base_minor_jpy))
  const split = sum(t.splits.map((s: Rec) => s.base_minor_jpy))
  const foreign = t.entries.filter((e: Rec) => e.fx_rate)
  if (t.type !== 'transfer' || rest + split === 0 || foreign.length !== 1) return
  foreign[0].base_minor_jpy -= rest + split
}

/** 계정 쪽과 분류 쪽의 엔 환산 합은 항상 0이다. 시작 잔액만 예외이다 */
function checkBalance(t: Rec): void {
  const all = [...t.entries, ...t.splits]
  if (t.type !== 'opening' && sum(all.map((x) => x.base_minor_jpy)) !== 0)
    throw bad('계정 금액과 분류 금액의 합이 맞지 않습니다.')
  if (SIGN[t.type] && t.entries.some((e: Rec) => e.amount_minor * SIGN[t.type]! < 0))
    throw bad('거래 종류와 계정 금액의 부호가 다릅니다.')
  // 계정과 거래의 통화가 다르면 `original`을 비교한다. 직접 넣은 엔 금액에 `original`이 없으면 비교하지 않는다
  const paid: (Rec | undefined)[] = t.entries.map((e: Rec) => {
    const a = store.accounts.get(e.account_id)!
    return e.original ?? { minor: e.amount_minor, currency: a.point_rate ? 'JPY' : a.currency }
  })
  if (
    SIGN[t.type] &&
    paid.every((m) => m!.currency === t.total.currency) &&
    sum(paid.map((m) => m!.minor)) !== SIGN[t.type]! * t.total.minor
  )
    throw bad('계정 금액의 합이 거래 금액과 다릅니다.')
}

const defaultShares = (): Rec[] =>
  Object.entries(store.household.share_bps as Record<string, number>).map(([user_sub, bps]) => ({
    user_sub,
    share_bps: bps,
  }))

/** 낸 사람. 공동 계정이면 null이다 */
export const payerOf = (entry: Rec): string | null =>
  store.accounts.get(entry.account_id)?.owner_sub ?? null

function makeShares(t: Rec, inputs: Rec[]): Rec[] {
  if (t.scope !== 'shared' || !isSpending(t)) return []
  const bps: Record<string, number> = Object.fromEntries(
    inputs.map((s) => [s.user_sub, s.share_bps]),
  )
  if (
    Object.keys(bps).sort().join() !== [...SUBS].sort().join() ||
    sum(Object.values(bps)) !== 10000 ||
    Object.values(bps).some((v) => v < 0)
  )
    throw bad('분담 비율은 두 사람의 합이 10000이어야 합니다.')
  const total = sum(t.splits.map((s: Rec) => s.base_minor_jpy))
  const owed = computeShares(total, bps, payerOf(t.entries[0]) ?? t.created_by)
  return inputs.map((s) => ({
    user_sub: s.user_sub,
    share_bps: s.share_bps,
    owed_minor_jpy: owed[s.user_sub],
  }))
}

export function findMerchant(name: string): Rec | undefined {
  const n = normName(name)
  return [...store.merchants.values()].find((m) =>
    [m.name, m.name_ko ?? '', ...m.aliases].some((x) => x && normName(x) === n),
  )
}

export function newMerchant(name: string, extra: Rec = {}): Rec {
  return {
    id: uuidv7(),
    name,
    name_ko: null,
    reg_no: null,
    place_id: null,
    default_category_id: null,
    default_scope: null,
    aliases: [],
    version: 1,
    ...extra,
  }
}

const matches = (operator: string, value: string, text: string) => {
  const [v, t] = [normName(value), normName(text)]
  return operator === 'equals' ? t === v : operator === 'prefix' ? t.startsWith(v) : t.includes(v)
}

/** 사람이 만든 규칙, 배운 규칙 순서로 찾는다 */
export function ruleFor(field: string, text: string): Rec | undefined {
  return [...store.rules.values()]
    .filter((r) => r.enabled && r.field === field && matches(r.operator, r.value, text))
    .sort(
      (a, b) =>
        Number(a.source !== 'user') - Number(b.source !== 'user') || a.priority - b.priority,
    )[0]
}

export function suggestCategory(merchantName: string | null, merchantId: string | null) {
  const rule = merchantName ? ruleFor('merchant', merchantName) : undefined
  if (rule) return { id: rule.category_id as string, source: 'rule' }
  const id = merchantId ? store.merchants.get(merchantId)?.default_category_id : null
  return id ? { id: id as string, source: 'merchant' } : null
}

/** 여행 기간의 지출은 그 여행에 연결한다. 고정비는 연결하지 않는다 */
const NOT_LINKED = ['home.rent', 'utility', 'telecom', 'insurance', 'subscription']
export function tripOn(date: string): Rec | undefined {
  return [...store.trips.values()].find((t) => t.start_date <= date && date <= t.end_date)
}

const SIMPLE = [
  'status',
  'card_id',
  'place_id',
  'visit_id',
  'one_off',
  'refund_of',
  'tags',
  'note',
  'warranty_until',
  'media_ids',
  'reviewer_sub',
] as const

function setSimple(t: Rec, b: Rec, user: string): void {
  // 휴지통에 있는 사진은 응답에 없어 목록에서 빠진 채로 온다. 되살리면 다시 보이도록 연결을 남긴다
  const trashed = (t.media_ids as string[]).filter((id) => store.mediaTrash.has(id))
  for (const k of SIMPLE) if (b[k] !== undefined) t[k] = b[k]
  if (b.media_ids) t.media_ids = [...new Set([...b.media_ids, ...trashed])]
  if (t.refund_of && t.type !== 'refund') throw bad('refund_of는 환불에만 씁니다.')
  if (b.refund_of) refer('transaction', b.refund_of, user)
  if (t.card_id && !store.cards.has(t.card_id)) throw bad('카드가 없습니다.')
  if (t.media_ids.some((id: string) => !store.media.has(id) && !store.mediaTrash.has(id)))
    throw bad('사진이 없습니다.')
}

/** 여행을 바꾸면 일차도 그 여행의 같은 날짜로 맞춘다 */
function setTrip(t: Rec, b: Rec): void {
  if (b.trip_id !== undefined) {
    if (b.trip_id && !store.trips.has(b.trip_id)) throw bad('여행이 없습니다.')
    t.trip_id = b.trip_id
    if (b.day_id === undefined) t.day_id = b.trip_id ? dayIdFor(b.trip_id, t.booked_on) : null
  }
  if (b.day_id !== undefined) {
    if (b.day_id && store.days.get(b.day_id)?.trip_id !== t.trip_id)
      throw bad('여행에 없는 일차입니다.')
    t.day_id = b.day_id
  }
}

function setAudience(t: Rec, b: Rec): void {
  if (b.beneficiary_sub !== undefined) {
    if (b.beneficiary_sub && !SUBS.includes(b.beneficiary_sub)) throw bad('없는 사용자입니다.')
    t.beneficiary_sub = b.beneficiary_sub
  }
  const private_ =
    b.visibility === 'private' ||
    (!b.visibility && b.scope !== 'shared' && t.visibility === 'private')
  if (private_ && b.scope === 'shared') throw bad('공동 지출은 개인 자료로 둘 수 없습니다.')
  if (b.visibility) t.visibility = b.visibility
  else if (b.scope === 'shared') t.visibility = 'shared'
  t.scope = private_ ? 'personal' : (b.scope ?? (b.beneficiary_sub ? 'personal' : t.scope))
  // 상대가 볼 수 없는 금액이 정산에 들어가지 않게 한다
  if (private_ && t.beneficiary_sub && t.beneficiary_sub !== t.created_by)
    throw bad('상대를 위해 낸 지출은 개인 자료로 둘 수 없습니다.')
}

function setMerchant(t: Rec, b: Rec, user: string): void {
  if (b.merchant_id) refer('merchant', b.merchant_id, user)
  if (b.merchant_id !== undefined) {
    t.merchant_id = b.merchant_id
    if (b.merchant_name === undefined) t.merchant_name = null
  }
  if (b.merchant_name === undefined) return
  t.merchant_name = b.merchant_name
  if (b.merchant_id === undefined)
    t.merchant_id = b.merchant_name ? (findMerchant(b.merchant_name)?.id ?? null) : null
}

/** 공동 거래의 새 가게만 가게 목록에 넣는다. 개인 거래의 가게 이름은 거래에만 남긴다 */
function saveMerchant(t: Rec): void {
  if (!t.merchant_name || t.merchant_id || t.visibility === 'private') return
  t.merchant_id = created('merchant', newMerchant(t.merchant_name)).id
}

/** 저장하지 않은 거래를 만든다. 예시 자료, 거래 추가, 영수증 확정, 기존 `/expenses`가 함께 쓴다 */
export function buildTransaction(b: Rec, user: string): Rec {
  checkMoney(b.total)
  const now = nowIso()
  const t: Rec = {
    id: b.id,
    type: b.type,
    status: 'posted',
    review_state: 'confirmed',
    reviewer_sub: null,
    occurred_at: new Date(b.occurred_at).toISOString(),
    occurred_tz: b.occurred_tz,
    booked_on: localDate(b.occurred_at, b.occurred_tz),
    total: b.total,
    base_minor_jpy: 0,
    merchant_id: null,
    merchant_name: null,
    trip_id: null,
    day_id: null,
    card_id: null,
    place_id: null,
    visit_id: null,
    scope: 'shared',
    beneficiary_sub: null,
    visibility: 'shared',
    one_off: false,
    refund_of: null,
    recurring_id: null,
    statement_id: null,
    tags: [],
    note: null,
    warranty_until: null,
    entries: [],
    splits: [],
    shares: [],
    media_ids: [],
    capture_ids: [],
    created_by: subOf(user),
    version: 1,
    created_at: now,
    updated_at: now,
    deleted_at: null,
  }
  setSimple(t, b, user)
  setMerchant(t, b, user)
  const inputs: Rec[] = b.entries ?? []
  if (inputs.length === 0 && !b.account_id) throw bad('계정을 고르십시오.')
  // 잔액만 공개하거나 비공개인 계정에서 낸 거래는 개인이 기본값이다
  const payer = store.accounts.get(inputs[0]?.account_id ?? b.account_id)
  const visibility =
    b.visibility ??
    (b.scope === 'shared' || !payer || payer.visibility === 'shared' ? undefined : 'private')
  setAudience(t, { ...b, visibility })
  setMoney(t, b, user)
  const auto =
    b.trip_id === undefined &&
    isSpending(t) &&
    !t.splits.some((s: Rec) => NOT_LINKED.includes(store.categories.get(s.category_id)!.code))
  setTrip(t, auto ? { ...b, trip_id: tripOn(t.booked_on)?.id ?? null } : b)
  return t
}

function localDate(at: string, tz: string): string {
  try {
    return dateInTz(new Date(at), tz)
  } catch {
    throw bad('occurred_tz가 올바르지 않습니다.')
  }
}

const MONEY_KEYS = ['type', 'total', 'account_id', 'category_id', 'entries', 'splits'] as const

function setMoney(t: Rec, b: Rec, user: string): void {
  const amountChanged = b.total !== undefined || b.type !== undefined
  if (b.entries?.length) t.entries = b.entries.map((e: Rec) => makeEntry(e, t.booked_on, user))
  else if (b.account_id || amountChanged) {
    if (!b.account_id && t.entries.length !== 1)
      throw bad('여러 계정으로 낸 거래는 entries를 함께 보내십시오.')
    t.entries = [
      singleEntry(t.type, t.total, b.account_id ?? t.entries[0].account_id, t.booked_on, user),
    ]
  }

  const sign = -(SIGN[t.type] ?? 0)
  if (b.splits?.length) t.splits = makeSplits(t, b.splits, user)
  else if (sign) {
    let id: string | undefined = b.category_id
    if (!id && t.splits.length > 1 && amountChanged)
      throw bad('여러 분류로 나눈 거래는 splits를 함께 보내십시오.')
    const keep = !id && t.splits.length > 0
    id ??= t.splits[0]?.category_id
    if (!id) {
      id = suggestCategory(t.merchant_name, t.merchant_id)?.id
      if (!id) {
        id = categoryByCode(t.type === 'income' ? 'in.other' : 'misc').id
        t.review_state = 'needs_review'
      }
    }
    const inputs =
      keep && t.splits.length > 1
        ? t.splits
        : [{ category_id: id, amount_minor: sign * t.total.minor }]
    t.splits = makeSplits(t, inputs, user)
  } else if (t.type === 'adjustment') {
    const minor = -sum(t.entries.map((e: Rec) => e.amount_minor))
    t.splits = makeSplits(
      t,
      [{ category_id: b.category_id ?? categoryByCode('misc').id, amount_minor: minor }],
      user,
    )
  } else t.splits = []

  fitExchange(t)
  checkBalance(t)
  t.base_minor_jpy = sign
    ? Math.abs(sum(t.splits.map((s: Rec) => s.base_minor_jpy)))
    : sum(t.entries.map((e: Rec) => Math.max(0, e.base_minor_jpy))) ||
      Math.abs(sum(t.entries.map((e: Rec) => e.base_minor_jpy)))
  t.shares = makeShares(t, b.shares ?? (t.shares.length ? t.shares : defaultShares()))
}

export function createTransaction(b: Rec, user: string): Rec {
  newId('transaction', b.id)
  const t = buildTransaction(b, user)
  saveMerchant(t)
  created('transaction', t)
  touchAccounts(t)
  return t
}

/** 만든 사람만 개인 자료로 바꿀 수 있다. 다른 사람이 바꾸면 바꾼 사람이 거래를 볼 수 없게 된다 */
function checkPrivate(t: Rec, b: Rec, user: string): void {
  if (b.visibility === 'private' && t.created_by !== subOf(user))
    throw forbidden('거래를 만든 사람만 개인 자료로 바꿀 수 있습니다.')
}

export function patchTransaction(t: Rec, b: Rec, user: string): Rec {
  checkVersion('transaction', t, b.version)
  checkPrivate(t, b, user)
  if (b.total) checkMoney(b.total)
  // 검사에 걸리면 저장된 거래가 그대로 남도록 복사본을 고친다
  const next: Rec = structuredClone(t)
  if (b.type) next.type = b.type
  if (b.total) next.total = b.total
  if (b.occurred_at) next.occurred_at = new Date(b.occurred_at).toISOString()
  if (b.occurred_tz) next.occurred_tz = b.occurred_tz
  next.booked_on = localDate(next.occurred_at, next.occurred_tz)
  setSimple(next, b, user)
  setAudience(next, b)
  setMerchant(next, b, user)
  setTrip(next, b)
  // 확인할 사람만 바꾼 요청은 확인으로 보지 않는다
  if (Object.keys(b).some((k) => k !== 'version' && k !== 'reviewer_sub'))
    next.review_state = 'confirmed'
  if (MONEY_KEYS.some((k) => b[k] !== undefined)) setMoney(next, b, user)
  else next.shares = makeShares(next, b.shares ?? (t.shares.length ? t.shares : defaultShares()))
  saveMerchant(next)
  if (b.learn && b.category_id) learnRule(next, b.category_id)

  const before = structuredClone(t)
  changed('transaction', t, () => Object.assign(t, next))
  if (b.visibility) syncVisibility(t)
  touchAccounts(before, t)
  return t
}

/** 개인 거래의 가게 이름은 상대에게 보이는 규칙으로 만들지 않는다 */
function learnRule(t: Rec, categoryId: string): void {
  const name = t.merchant_name ?? store.merchants.get(t.merchant_id)?.name
  if (!name || t.visibility === 'private') return
  const same = [...store.rules.values()].find(
    (r) =>
      r.field === 'merchant' && r.operator === 'equals' && normName(r.value) === normName(name),
  )
  if (same) changed('category_rule', same, () => (same.category_id = categoryId))
  else
    created(
      'category_rule',
      newRule({ id: uuidv7(), value: name, category_id: categoryId, source: 'learned' }),
    )
}

export const newRule = (over: Rec): Rec => ({
  field: 'merchant',
  operator: 'equals',
  scope: null,
  priority: 100,
  source: 'user',
  hits: 0,
  enabled: true,
  version: 1,
  ...over,
})

/** 거래와 연결된 영수증, 스캔의 공개 범위를 함께 바꾼다 */
export function syncVisibility(t: Rec): void {
  for (const r of receiptsOf(t.id)) setReceiptVisibility(r, t.visibility)
}

export function setReceiptVisibility(r: Rec, visibility: string): void {
  const scan = store.receiptScans.get(r.scan_id)!
  for (const [kind, row] of [
    ['receipt', r],
    ['receipt_scan', scan],
  ] as const)
    if (row.visibility !== visibility) changed(kind, row, () => (row.visibility = visibility))
}

export function trashTransaction(t: Rec): void {
  changed('transaction', t, () => (t.deleted_at = nowIso()))
  touchAccounts(t)
}

export function restoreTransaction(t: Rec): void {
  changed('transaction', t, () => (t.deleted_at = null))
  touchAccounts(t)
}

// ───────── 여행 예산 ─────────

const wholeTrip = (tripId: string, currency: string) =>
  [...store.budgets.values()].find(
    (b) => b.trip_id === tripId && !b.category_id && !b.owner_sub && b.amount.currency === currency,
  )

export const newBudget = (over: Rec): Rec => ({
  id: uuidv7(),
  kind: 'monthly',
  month: null,
  trip_id: null,
  category_id: null,
  owner_sub: null,
  rollover: 'none',
  version: 1,
  ...over,
})

/** 여행의 `budget_jpy`, `budget_krw`를 여행 전체 예산에 옮긴다 */
export function syncTripBudget(trip: Rec): void {
  for (const currency of ['JPY', 'KRW']) {
    const minor = Math.round(trip[`budget_${currency.toLowerCase()}`] ?? 0)
    const row = wholeTrip(trip.id, currency)
    if (row && row.amount.minor === minor) continue
    if (row && minor > 0) changed('budget', row, () => (row.amount = { minor, currency }))
    else if (row) removed('budget', row)
    else if (minor > 0)
      created('budget', newBudget({ kind: 'trip', trip_id: trip.id, amount: { minor, currency } }))
  }
}

/** 여행 전체 예산을 여행의 두 칸에 옮긴다 */
export function syncTripColumns(trip: Rec): void {
  for (const currency of ['JPY', 'KRW'])
    trip[`budget_${currency.toLowerCase()}`] = wholeTrip(trip.id, currency)?.amount.minor ?? null
  trip.version += 1
  trip.updated_at = nowIso()
  recordChange('trip', trip.id)
}

/** 여행을 휴지통으로 옮기거나 되돌리면 여행 예산도 함께 숨기거나 보인다. 거래는 그대로이다 */
export function touchTripBudgets(tripId: string): void {
  for (const b of store.budgets.values()) if (b.trip_id === tripId) changed('budget', b, () => {})
}

// ───────── 동기화 ─────────

/** 처음 받을 때 보내는 순서. 가리키는 자료가 먼저 온다 */
export const LEDGER_KINDS = Object.keys(TABLES) as LedgerKind[]
export const ledgerRows = (kind: LedgerKind): Map<string, Rec> => TABLES[kind].rows()

/** 볼 수 없거나 지워진 자료는 undefined이고 변경 목록에서 `delete`가 된다 */
export function currentRow(kind: LedgerKind, id: string, user: string): Rec | undefined {
  const row = TABLES[kind].rows().get(id)
  return row && alive(kind, row) && canSee(kind, row, user) ? row : undefined
}
