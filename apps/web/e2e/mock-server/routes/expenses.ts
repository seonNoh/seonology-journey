import { bad, conflict, notFound, page, route, trip } from '../http'
import {
  categoryByCode,
  created,
  createTransaction,
  isSpending,
  list,
  patchTransaction,
  trashTransaction,
} from '../ledger'
import { newAccount } from '../ledger-seed'
import { store, type Rec } from '../store'
import { nowIso, uuidv7 } from '../util'

/**
 * 기존 여행 지출. 새 가계부의 거래를 읽고 쓰므로 `/ledger/transactions`와 같은 자료이고,
 * 저장하면 `transaction` 변경이 `/sync/changes`와 `sync.changed`로 나간다.
 */

const TO_CODE: Record<string, string> = {
  meal: 'food.eatout',
  transport: 'travel.transport',
  lodging: 'travel.lodging',
  shopping: 'souvenir',
}
const FROM_CODE = Object.fromEntries(Object.entries(TO_CODE).map(([k, v]) => [v, k]))

const LEGACY: Record<string, [string, string]> = {
  cash: ['cash', '옛 현금'],
  ic: ['transit_card', '옛 교통카드'],
}

const toCategory = (name: string): string => categoryByCode(TO_CODE[name] ?? 'misc').id

/** 옛 결제 수단에 맞는 계정. 없으면 서버의 이관 함수처럼 만든다 */
function legacyAccount(method: string, currency: string): string {
  const [kind, label] = LEGACY[method] ?? ['credit_card', '옛 카드']
  const same = [...store.accounts.values()].find(
    (a) => a.issuer === 'journey-v3' && a.kind === kind && a.currency === currency,
  )
  if (same) return same.id
  const name = `${label} (${currency})`
  const extra = { issuer: 'journey-v3', in_net_worth: false, sort_order: 9000 }
  return created('account', newAccount({ name, kind, currency, ...extra })).id
}

function methodOf(t: Rec): string {
  const kind = store.accounts.get(t.entries[0].account_id)?.kind
  return kind === 'cash' ? 'cash' : kind === 'transit_card' ? 'ic' : 'card'
}

/** 응답의 통화는 엔과 원뿐이다. 다른 통화는 엔 환산액으로, 환불은 음수로 보인다 */
function expenseOut(t: Rec): Rec {
  const plain = t.total.currency === 'JPY' || t.total.currency === 'KRW'
  const amount = plain ? t.total.minor : t.base_minor_jpy
  const code = store.categories.get(t.splits[0].category_id)!.code
  return {
    id: t.id,
    trip_id: t.trip_id,
    day_id: t.day_id,
    card_id: t.card_id,
    receipt_media_id: t.media_ids[0] ?? null,
    category: FROM_CODE[code] ?? 'etc',
    merchant_name: t.merchant_name ?? store.merchants.get(t.merchant_id)?.name ?? '',
    amount: t.type === 'refund' ? -amount : amount,
    currency: plain ? t.total.currency : 'JPY',
    payment_method: methodOf(t),
    spent_at: t.occurred_at,
    notes: t.note,
    created_by: t.created_by.replace(/^mock-sub-/, ''),
    version: t.version,
  }
}

const inTrips = (user: string): Rec[] =>
  list('transaction', user).filter(
    (t) => isSpending(t) && t.status !== 'voided' && t.trip_id && store.trips.has(t.trip_id),
  )

function expense(id: string, user: string): Rec {
  const t = inTrips(user).find((x) => x.id === id)
  if (!t) throw notFound('지출')
  return t
}

route('GET', '/api/v1/trips/{tripId}/expenses', 'listExpenses', (c) => {
  trip(c.params.tripId!)
  const rows = inTrips(c.user)
    .filter((t) => t.trip_id === c.params.tripId)
    .sort((a, b) => b.occurred_at.localeCompare(a.occurred_at) || b.id.localeCompare(a.id))
    .map(expenseOut)
  const totals = { JPY: 0, KRW: 0 }
  for (const e of rows) totals[e.currency as 'JPY' | 'KRW'] += e.amount
  return page(rows, c.query, { totals })
})

/** 두 형식에서 이름만 다른 칸 */
function common(b: Rec): Rec {
  const out: Rec = {}
  if (b.merchant_name !== undefined) out.merchant_name = b.merchant_name
  if (b.day_id !== undefined) out.day_id = b.day_id
  if (b.card_id !== undefined) out.card_id = b.card_id
  if (b.notes !== undefined) out.note = b.notes
  if (b.spent_at !== undefined) out.occurred_at = b.spent_at
  if (b.receipt_media_id !== undefined)
    out.media_ids = b.receipt_media_id ? [b.receipt_media_id] : []
  return out
}

route('POST', '/api/v1/trips/{tripId}/expenses', 'createExpense', (c) => {
  const t = trip(c.params.tripId!)
  const b = c.body
  if (b.amount < 0) throw bad('금액은 0 이상입니다.')
  const currency = b.currency ?? 'JPY'
  const row = createTransaction(
    {
      occurred_at: nowIso(),
      ...common(b),
      id: uuidv7(),
      type: 'expense',
      occurred_tz: t.timezone,
      total: { minor: Math.round(b.amount), currency },
      trip_id: t.id,
      scope: 'shared',
      account_id: legacyAccount(b.payment_method ?? 'card', currency),
      category_id: toCategory(b.category),
    },
    c.user,
  )
  return { status: 201, body: expenseOut(row) }
})

route('PATCH', '/api/v1/expenses/{id}', 'patchExpense', (c) => {
  const t = expense(c.params.id!, c.user)
  const b = c.body
  if (b.version !== t.version) throw conflict('지출', t.version)
  const old = expenseOut(t)
  const differs = (k: string) => b[k] !== undefined && b[k] !== old[k]
  const money = differs('amount') || differs('currency')
  // 품목별로 나눈 거래와 다른 통화의 거래를 옛 화면이 한 줄로 덮어쓰지 않게 한다
  if ((money || differs('category')) && (t.splits.length > 1 || t.total.currency !== old.currency))
    throw bad('나눠 저장한 지출의 금액과 분류는 가계부에서 고치십시오.')
  if (b.amount < 0 !== (t.type === 'refund') && money) throw bad('금액의 부호를 바꿀 수 없습니다.')
  const currency = b.currency ?? old.currency
  const minor = Math.abs(Math.round(b.amount ?? old.amount))
  const account = differs('payment_method') || differs('currency')
  const next = patchTransaction(
    t,
    {
      version: t.version,
      ...common(b),
      ...(money ? { total: { minor, currency } } : {}),
      ...(account
        ? { account_id: legacyAccount(b.payment_method ?? old.payment_method, currency) }
        : {}),
      ...(differs('category') ? { category_id: toCategory(b.category) } : {}),
    },
    c.user,
  )
  return { status: 200, body: expenseOut(next) }
})

route('DELETE', '/api/v1/expenses/{id}', 'deleteExpense', (c) => {
  trashTransaction(expense(c.params.id!, c.user))
  return { status: 204 }
})
