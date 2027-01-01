import { bad, conflict, forbidden, page, route, trip } from '../http'
import { recordChange } from '../changes'
import {
  accountOut,
  balanceOf,
  canSee,
  categoryByCode,
  categoryFamily,
  changed,
  checkVersion,
  created,
  createTransaction,
  crossRate,
  find,
  isSpending,
  list,
  moneyToJpy,
  newBudget,
  newId,
  newRule,
  patchTransaction,
  payerOf,
  rateOn,
  receiptsOf,
  refer,
  removed,
  restoreTransaction,
  SUBS,
  syncTripColumns,
  transactionOut,
  trashTransaction,
} from '../ledger'
import { between, budgetJpy, budgetOut, counted, period, shiftMonth, spent } from '../budgets'
import { newAccount } from '../ledger-seed'
import { computeShares, doubleMedian, isCurrency, mulDiv, normName, sum } from '../money'
import { reviewCount } from './review'
import { addDays, dateInTz, store, subOf, type Rec } from '../store'
import { nowIso, uuidv7 } from '../util'

const today = () => dateInTz(new Date(), 'Asia/Tokyo')
const daysBetween = (a: string, b: string) => (Date.parse(b) - Date.parse(a)) / 86_400_000

function dateParam(q: URLSearchParams, name: string, required = false): string | null {
  const v = q.get(name)
  if (v === null && !required) return null
  if (!v || !/^\d{4}-\d{2}-\d{2}$/.test(v) || Number.isNaN(Date.parse(v)))
    throw bad(`${name}은(는) YYYY-MM-DD입니다.`)
  return v
}

// ───────── 가구 설정 ─────────
route('GET', '/api/v1/household/settings', 'getHouseholdSettings', () => ({
  status: 200,
  body: store.household,
}))

route('PATCH', '/api/v1/household/settings', 'patchHouseholdSettings', (c) => {
  const h = store.household
  if (c.body.version !== h.version) throw conflict('가구 설정', h.version)
  const next = { ...h, ...c.body, version: h.version + 1 }
  if (!isCurrency(next.base_currency)) throw bad('지원하지 않는 통화입니다.')
  if (next.month_start_day < 1 || next.month_start_day > 28) throw bad('월 시작일은 1~28일입니다.')
  if (next.share_mode === 'equal') next.share_bps = Object.fromEntries(SUBS.map((s) => [s, 5000]))
  const bps = next.share_bps as Record<string, number>
  if (
    Object.keys(bps).sort().join() !== [...SUBS].sort().join() ||
    sum(Object.values(bps)) !== 10000 ||
    Object.values(bps).some((v) => v < 0)
  )
    throw bad('분담 비율은 두 사람의 합이 10000이어야 합니다.')
  store.household = next
  recordChange('household_settings', '1')
  return { status: 200, body: next }
})

// ───────── 계정 ─────────
route('GET', '/api/v1/ledger/accounts', 'listAccounts', (c) => {
  const closed = c.query.get('include_closed') === 'true'
  const rows = list('account', c.user)
    .filter((a) => closed || !a.closed_at)
    .sort((a, b) => a.sort_order - b.sort_order || a.id.localeCompare(b.id))
    .map((a) => accountOut(a, c.user))
  return page(rows, c.query)
})

function checkAccount(a: Rec, user: string): void {
  if (!isCurrency(a.currency)) throw bad('지원하지 않는 통화입니다.')
  if (a.visibility !== 'shared' && a.owner_sub !== subOf(user))
    throw bad('본인의 계정만 공개 범위를 좁힐 수 있습니다.')
  if (a.mask && !/^\d{2,4}$/.test(a.mask)) throw bad('카드 번호는 끝 2~4자리만 저장합니다.')
  for (const k of ['closing_day', 'payment_day'])
    if (a[k] !== null && (a[k] < 1 || a[k] > 31)) throw bad(`${k}는 1~31입니다.`)
  if (a.settle_account_id) refer('account', a.settle_account_id, user)
}

/** 계정의 공개 범위를 따르는 시작 잔액과 조정 거래 */
function accountEntry(a: Rec, type: string, minor: number, on: string, user: string): void {
  createTransaction(
    {
      id: uuidv7(),
      type,
      occurred_at: `${on}T12:00:00+09:00`,
      occurred_tz: 'Asia/Tokyo',
      total: { minor: Math.abs(minor), currency: a.currency },
      trip_id: null,
      visibility: a.visibility === 'shared' ? 'shared' : 'private',
      entries: [{ account_id: a.id, amount_minor: minor }],
    },
    user,
  )
}

route('POST', '/api/v1/ledger/accounts', 'createAccount', (c) => {
  const { opening_minor, opening_on, ...b } = c.body
  const narrow = b.visibility && b.visibility !== 'shared'
  const a = newAccount({ ...b, owner_sub: b.owner_sub ?? (narrow ? subOf(c.user) : null) })
  if (a.owner_sub && !SUBS.includes(a.owner_sub)) throw bad('없는 사용자입니다.')
  checkAccount(a, c.user)
  newId('account', a.id)
  created('account', a)
  if (opening_minor) accountEntry(a, 'opening', opening_minor, opening_on ?? today(), c.user)
  return { status: 201, body: accountOut(a, c.user) }
})

route('PATCH', '/api/v1/ledger/accounts/{id}', 'patchAccount', (c) => {
  const a = find('account', c.params.id!, c.user)
  if (a.visibility !== 'shared' && a.owner_sub !== subOf(c.user))
    throw forbidden('계정의 주인만 고칠 수 있습니다.')
  checkVersion('account', a, c.body.version)
  const { version: _version, ...patch } = c.body
  checkAccount({ ...a, ...patch }, c.user)
  changed('account', a, () => Object.assign(a, patch))
  return { status: 200, body: accountOut(a, c.user) }
})

route('POST', '/api/v1/ledger/accounts/{id}/balance', 'adjustAccountBalance', (c) => {
  const a = find('account', c.params.id!, c.user)
  if (a.visibility !== 'shared' && a.owner_sub !== subOf(c.user))
    throw forbidden('계정의 주인만 잔액을 맞출 수 있습니다.')
  const gap = c.body.balance_minor - balanceOf(a.id, c.body.on_date)
  if (gap !== 0) accountEntry(a, 'adjustment', gap, c.body.on_date, c.user)
  return { status: 200, body: accountOut(a, c.user) }
})

// ───────── 분류 ─────────
route('GET', '/api/v1/ledger/categories', 'listLedgerCategories', (c) =>
  page(
    list('category', c.user).sort((a, b) => a.sort_order - b.sort_order),
    c.query,
  ),
)

route('POST', '/api/v1/ledger/categories', 'createLedgerCategory', (c) => {
  const b = c.body
  if (categoryByCode(b.code)) throw bad('이미 있는 분류 코드입니다.')
  if (b.parent_id && refer('category', b.parent_id, c.user).flow !== b.flow)
    throw bad('상위 분류와 종류가 다릅니다.')
  const row = created('category', {
    parent_id: null,
    cost_type: 'variable',
    ...b,
    id: newId('category', b.id),
    sort_order: Math.max(...[...store.categories.values()].map((x) => x.sort_order)) + 10,
    archived_at: null,
    version: 1,
  })
  return { status: 201, body: row }
})

route('PATCH', '/api/v1/ledger/categories/{id}', 'patchLedgerCategory', (c) => {
  const row = find('category', c.params.id!, c.user)
  const { version, archived, ...patch } = c.body
  checkVersion('category', row, version)
  changed('category', row, () => {
    Object.assign(row, patch)
    if (archived !== undefined) row.archived_at = archived ? nowIso() : null
  })
  return { status: 200, body: row }
})

// ───────── 가게 ─────────
route('GET', '/api/v1/ledger/merchants', 'listMerchants', (c) => {
  const q = normName(c.query.get('q') ?? '')
  const rows = list('merchant', c.user).filter((m) =>
    [m.name, m.name_ko ?? '', ...m.aliases].some((n) => normName(n).includes(q)),
  )
  return page(
    rows.sort((a, b) => a.name.localeCompare(b.name)),
    c.query,
  )
})

route('PATCH', '/api/v1/ledger/merchants/{id}', 'patchMerchant', (c) => {
  const m = find('merchant', c.params.id!, c.user)
  const { version, merge_into, ...patch } = c.body
  checkVersion('merchant', m, version)
  if (patch.default_category_id) refer('category', patch.default_category_id, c.user)
  if (!merge_into) {
    changed('merchant', m, () => Object.assign(m, patch))
    return { status: 200, body: m }
  }
  if (merge_into === m.id) throw bad('같은 가게끼리는 합칠 수 없습니다.')
  const target = refer('merchant', merge_into, c.user)
  // 상대의 개인 거래도 옮긴다. 변경 기록은 볼 수 있는 사람에게만 간다
  for (const t of store.transactions.values())
    if (t.merchant_id === m.id) changed('transaction', t, () => (t.merchant_id = target.id))
  for (const r of store.receipts.values())
    if (r.merchant_id === m.id) changed('receipt', r, () => (r.merchant_id = target.id))
  changed('merchant', target, () => {
    target.aliases = [...new Set([...target.aliases, m.name, ...m.aliases])]
  })
  removed('merchant', m)
  return { status: 200, body: target }
})

// ───────── 분류 규칙 ─────────
route('GET', '/api/v1/ledger/rules', 'listCategoryRules', (c) =>
  page(
    list('category_rule', c.user).sort(
      (a, b) => a.priority - b.priority || a.id.localeCompare(b.id),
    ),
    c.query,
  ),
)

function checkRule(r: Rec, user: string): void {
  refer('category', r.category_id, user)
  if (!normName(r.value)) throw bad('규칙의 값이 비어 있습니다.')
  const same = list('category_rule', user).some(
    (x) =>
      x.id !== r.id &&
      x.field === r.field &&
      x.operator === r.operator &&
      normName(x.value) === normName(r.value),
  )
  if (same) throw bad('같은 규칙이 있습니다.')
}

/** 두 사람이 함께 보는 거래와 본인의 개인 거래에만 적용한다. 여러 분류로 나눈 거래는 그대로 둔다 */
function applyRule(r: Rec, user: string): void {
  if (r.field !== 'merchant') return
  for (const t of list('transaction', user)) {
    const name = t.merchant_name ?? store.merchants.get(t.merchant_id)?.name
    if (!name || !isSpending(t) || t.splits.length !== 1) continue
    const [v, n] = [normName(r.value), normName(name)]
    const hit =
      r.operator === 'equals' ? n === v : r.operator === 'prefix' ? n.startsWith(v) : n.includes(v)
    if (!hit || t.splits[0].category_id === r.category_id) continue
    patchTransaction(t, { version: t.version, category_id: r.category_id }, user)
    r.hits += 1
  }
}

route('POST', '/api/v1/ledger/rules', 'createCategoryRule', (c) => {
  const { apply_to_past, ...b } = c.body
  const r = newRule({ ...b, value: b.value.trim(), id: newId('category_rule', b.id) })
  checkRule(r, c.user)
  if (apply_to_past) applyRule(r, c.user)
  return { status: 201, body: created('category_rule', r) }
})

route('PATCH', '/api/v1/ledger/rules/{id}', 'patchCategoryRule', (c) => {
  const r = find('category_rule', c.params.id!, c.user)
  const { version, ...patch } = c.body
  checkVersion('category_rule', r, version)
  checkRule({ ...r, ...patch }, c.user)
  changed('category_rule', r, () => Object.assign(r, patch))
  return { status: 200, body: r }
})

route('DELETE', '/api/v1/ledger/rules/{id}', 'deleteCategoryRule', (c) => {
  removed('category_rule', find('category_rule', c.params.id!, c.user))
  return { status: 204 }
})

// ───────── 거래 목록과 합계 ─────────

const income = (rows: Rec[]): number =>
  sum(
    rows
      .filter((t) => t.type === 'income' && t.status !== 'voided')
      .flatMap((t) => t.splits)
      .map((s) => -s.base_minor_jpy),
  )

/**
 * 상대가 개인으로 둔 거래의 수. 기간과 여행으로만 거른다.
 * 검색어나 분류로도 거르면 건수의 변화로 내용을 짐작할 수 있다.
 */
function hiddenCount(user: string, from: string | null, to: string | null, tripId?: string | null) {
  return [...store.transactions.values()].filter(
    (t) =>
      !canSee('transaction', t, user) &&
      !t.deleted_at &&
      (!from || t.booked_on >= from) &&
      (!to || t.booked_on <= to) &&
      (!tripId || t.trip_id === tripId),
  ).length
}

const byDate = (a: Rec, b: Rec) =>
  b.booked_on.localeCompare(a.booked_on) ||
  b.occurred_at.localeCompare(a.occurred_at) ||
  b.id.localeCompare(a.id)

function mentions(t: Rec, term: string, user: string): boolean {
  const m = store.merchants.get(t.merchant_id)
  const items = receiptsOf(t.id)
    .filter((r) => canSee('receipt', r, user))
    .flatMap((r) => r.items.flatMap((i: Rec) => [i.name_raw, i.name_ko]))
  return [t.merchant_name, m?.name, m?.name_ko, t.note, ...t.tags, ...items].some(
    (x) => x && normName(x).includes(term),
  )
}

route('GET', '/api/v1/ledger/transactions', 'listTransactions', (c) => {
  const q = c.query
  const [from, to] = [dateParam(q, 'from'), dateParam(q, 'to')]
  const get = (k: string) => q.get(k)
  const family = get('category') ? categoryFamily(get('category')!) : undefined
  const payer = get('payer')
  const min = get('min_minor_jpy') ? Number(get('min_minor_jpy')) : 0
  if (!Number.isInteger(min)) throw bad('min_minor_jpy는 정수입니다.')
  const term = normName(get('q') ?? '')
  const rows = list('transaction', c.user, get('deleted') === 'true')
    .filter(
      (t) =>
        (!from || t.booked_on >= from) &&
        (!to || t.booked_on <= to) &&
        (!get('type') || t.type === get('type')) &&
        (!family || t.splits.some((s: Rec) => family.has(s.category_id))) &&
        (!get('account') || t.entries.some((e: Rec) => e.account_id === get('account'))) &&
        (!get('trip') || t.trip_id === get('trip')) &&
        (!get('place') || t.place_id === get('place')) &&
        // 공동 계정에서 낸 거래는 payer=shared로 찾는다
        (!payer || t.entries.some((e: Rec) => (payerOf(e) ?? 'shared') === payer)) &&
        (!get('review') || t.review_state === get('review')) &&
        t.base_minor_jpy >= min &&
        (!term || mentions(t, term, c.user)),
    )
    .sort(byDate)
  return page(
    rows.map((t) => transactionOut(t, c.user)),
    q,
    {
      totals: {
        expense_minor_jpy: spent(rows, family),
        income_minor_jpy: income(rows),
        count: rows.length,
        hidden_count: hiddenCount(c.user, from, to, get('trip')),
      },
    },
  )
})

route('POST', '/api/v1/ledger/transactions', 'createTransaction', (c) => ({
  status: 201,
  body: transactionOut(createTransaction(c.body, c.user), c.user),
}))

route('GET', '/api/v1/ledger/transactions/{id}', 'getTransaction', (c) => ({
  status: 200,
  body: transactionOut(find('transaction', c.params.id!, c.user, true), c.user),
}))

route('PATCH', '/api/v1/ledger/transactions/{id}', 'patchTransaction', (c) => {
  const t = find('transaction', c.params.id!, c.user)
  return { status: 200, body: transactionOut(patchTransaction(t, c.body, c.user), c.user) }
})

route('DELETE', '/api/v1/ledger/transactions/{id}', 'deleteTransaction', (c) => {
  trashTransaction(find('transaction', c.params.id!, c.user))
  return { status: 204 }
})

route('POST', '/api/v1/ledger/transactions:batch', 'batchTransactions', (c) => {
  const b = c.body
  if (b.action === 'set_category') refer('category', b.category_id ?? '', c.user)
  if (b.action === 'set_trip' && b.trip_id === undefined) throw bad('trip_id가 필요합니다.')
  if (b.action === 'set_trip' && b.trip_id && !store.trips.has(b.trip_id))
    throw bad('여행이 없습니다.')
  if (b.action === 'set_scope' && !b.scope) throw bad('scope가 필요합니다.')
  const out = { succeeded: [] as string[], conflicts: [] as Rec[], missing: [] as string[] }
  const restore = b.action === 'restore'
  const targets: Rec[] = []
  for (const { id, version } of b.items) {
    const t = list('transaction', c.user, restore).find((x) => x.id === id)
    if (!t) out.missing.push(id)
    else if (t.version !== version) out.conflicts.push({ id, version: t.version })
    else targets.push(t)
  }
  if (b.action === 'set_category' && targets.some((t) => !isSpending(t) && t.type !== 'income'))
    throw bad('이체와 잔액 조정에는 분류를 정할 수 없습니다.')
  for (const t of targets) {
    const patch = (x: Rec) => patchTransaction(t, { version: t.version, ...x }, c.user)
    if (b.action === 'confirm')
      changed('transaction', t, () => {
        t.review_state = 'confirmed'
        if (t.status === 'pending') t.status = 'posted'
      })
    else if (b.action === 'delete') trashTransaction(t)
    else if (restore) restoreTransaction(t)
    else if (b.action === 'set_category') patch({ category_id: b.category_id })
    else if (b.action === 'set_trip') patch({ trip_id: b.trip_id })
    else patch({ scope: b.scope })
    out.succeeded.push(t.id)
  }
  return { status: 200, body: out }
})

// ───────── 월 요약 ─────────

function categoryAmounts(rows: Rec[], before: Rec[], budgets: Rec[], user: string): Rec[] {
  const ids = new Set([
    ...[...rows, ...before].filter(counted).flatMap((t) => t.splits.map((s: Rec) => s.category_id)),
    ...budgets.map((b) => b.category_id),
  ])
  return [...ids]
    .map((id: string) => {
      const budget = budgets.find((b) => b.category_id === id)
      const family = budget ? categoryFamily(id) : new Set([id])
      return {
        category_id: id,
        spent_minor_jpy: spent(rows, family),
        budget_minor_jpy: budget ? budgetJpy(budget, user) : null,
        previous_minor_jpy: spent(before, family),
        count: rows.filter(
          (t) => counted(t) && t.splits.some((s: Rec) => family.has(s.category_id)),
        ).length,
      }
    })
    .sort((a, b) => b.spent_minor_jpy - a.spent_minor_jpy)
}

/** 지출이 있는 날만 넣는다 */
function dayAmounts(rows: Rec[]): Rec[] {
  const days = [...new Set(rows.filter(counted).map((t) => t.booked_on as string))].sort()
  return days.map((date) => ({
    date,
    spent_minor_jpy: spent(rows.filter((t) => t.booked_on === date)),
  }))
}

/** 낸 사람별 금액. 공동 계정은 `user_sub`가 null이다 */
function people(rows: Rec[]): Rec[] {
  const paid = new Map<string | null, number>()
  for (const e of rows.filter(counted).flatMap((t) => t.entries))
    paid.set(payerOf(e), (paid.get(payerOf(e)) ?? 0) - e.base_minor_jpy)
  return [null, ...SUBS]
    .filter((s) => paid.has(s))
    .map((user_sub) => ({ user_sub, paid_minor_jpy: paid.get(user_sub)! }))
}

const isFixed = (s: Rec) => store.categories.get(s.category_id)!.cost_type === 'fixed'

/** 지출 속도에 넣는 변동 지출. 일회성 큰 지출과 여행 지출은 뺀다 */
const variable = (rows: Rec[]) =>
  sum(
    rows
      .filter((t) => counted(t) && !t.one_off && !t.trip_id)
      .flatMap((t) => t.splits)
      .filter((s) => !isFixed(s))
      .map((s) => s.base_minor_jpy),
  )

route('GET', '/api/v1/ledger/summary', 'getLedgerSummary', (c) => {
  const month = c.query.get('month') ?? ''
  if (!/^\d{4}-(0[1-9]|1[0-2])$/.test(month)) throw bad('month는 YYYY-MM입니다.')
  const { from, to } = period(month)
  const prev = period(shiftMonth(month, -1))
  const rows = between(c.user, from, to)
  const all = spent(rows)
  const now = today()
  const days = daysBetween(from, to) + 1
  const passed = Math.min(days, Math.max(0, daysBetween(from, now) + 1))
  const left = days - passed
  const spentToday = spent(rows.filter((t) => t.booked_on === now))

  // 월말 예상 = 쓴 돈 + 하루 속도 × 남은 날. 분수를 끝까지 유지하려고 분자를 두 배로 둔다
  const past: number[] = []
  const old = list('transaction', c.user).filter((t) => t.booked_on < from)
  const start = [period(shiftMonth(month, -3)).from, old.map((t) => t.booked_on).sort()[0] ?? from]
    .sort()
    .at(-1)!
  for (let d = start; d < from; d = addDays(d, 1))
    past.push(variable(old.filter((t) => t.booked_on === d)))
  const pace2 =
    passed === 0 ? 0 : 2 * Math.max(0, variable(rows)) + left * Math.max(0, doubleMedian(past))
  const forecast = all + mulDiv(left, pace2, 2 * days)

  const budgets = list('budget', c.user).filter((b) => b.month === `${month}-01`)
  const whole = budgets.find((b) => !b.category_id && !b.owner_sub)
  const budget = whole ? budgetJpy(whole, c.user) : null
  const remaining = budget === null ? null : budget - all
  const running = now <= to
  let overOn: string | null = null
  if (budget !== null && remaining !== null && passed > 0 && forecast > budget) {
    const wait = remaining > 0 ? Math.ceil((remaining * 2 * days) / pace2) : 0
    overOn = addDays(from, Math.min(days, passed + wait) - 1)
  }
  const fixed = sum(
    rows
      .filter(counted)
      .flatMap((t) => t.splits)
      .filter(isFixed)
      .map((s) => s.base_minor_jpy),
  )
  return {
    status: 200,
    body: {
      month,
      from,
      to,
      income_minor_jpy: income(rows),
      expense_minor_jpy: all,
      fixed_minor_jpy: fixed,
      variable_minor_jpy: all - fixed,
      budget_minor_jpy: budget,
      remaining_minor_jpy: remaining,
      // 어제까지 남은 돈을 오늘을 포함한 남은 날로 나눈다
      daily_allowance_minor_jpy:
        remaining === null || !running
          ? null
          : Math.floor(Math.max(0, remaining + spentToday) / (days - Math.max(1, passed) + 1)),
      spent_today_minor_jpy: spentToday,
      forecast_minor_jpy: forecast,
      over_on: overOn,
      categories: categoryAmounts(
        rows,
        between(c.user, prev.from, prev.to),
        budgets.filter((b) => b.category_id && !b.owner_sub),
        c.user,
      ),
      days: dayAmounts(rows),
      people: people(rows),
      // 카드 대금과 정기 지출은 6단계이다
      upcoming: [],
      review_count: reviewCount(c.user),
      hidden_count: hiddenCount(c.user, from, to),
    },
  }
})

// ───────── 예산 ─────────

function budgetRows(user: string, month: string | null, tripId: string | null): Rec[] {
  return list('budget', user)
    .filter((b) => (!month || b.month === month) && (!tripId || b.trip_id === tripId))
    .sort(
      (a, b) =>
        Number(!!a.category_id) - Number(!!b.category_id) ||
        b.amount.minor - a.amount.minor ||
        a.id.localeCompare(b.id),
    )
    .map((b) => budgetOut(b, user))
}

route('GET', '/api/v1/ledger/budgets', 'listBudgets', (c) => {
  const month = dateParam(c.query, 'month')
  if (month && !month.endsWith('-01')) throw bad('month는 그달의 1일입니다.')
  return page(budgetRows(c.user, month, c.query.get('trip_id')), c.query)
})

/** 볼 수 있는 예산만 바꾼다. 상대의 개인 예산은 그대로이다 */
function replace(user: string, key: Rec, inputs: Rec[]): void {
  const old = list('budget', user).filter((b) => b.month === key.month && b.trip_id === key.trip_id)
  const same = (a: Rec, b: Rec) =>
    a.category_id === (b.category_id ?? null) &&
    a.owner_sub === (b.owner_sub ?? null) &&
    a.amount.currency === b.amount.currency
  for (const b of old) if (!inputs.some((i) => same(b, i))) removed('budget', b)
  for (const i of inputs) {
    const row = old.find((b) => same(b, i))
    const next = { amount: i.amount, rollover: i.rollover ?? 'none' }
    if (!row) created('budget', newBudget({ ...key, ...i, ...next }))
    else if (row.amount.minor !== i.amount.minor || row.rollover !== next.rollover)
      changed('budget', row, () => Object.assign(row, next))
  }
}

route('PUT', '/api/v1/ledger/budgets', 'replaceBudgets', (c) => {
  const b = c.body
  if (!b.month === !b.trip_id) throw bad('month와 trip_id 중 하나만 보냅니다.')
  if (b.month && !b.month.endsWith('-01')) throw bad('month는 그달의 1일입니다.')
  if (b.trip_id && !store.trips.has(b.trip_id)) throw bad('여행이 없습니다.')
  const keys = b.budgets.map((i: Rec) => {
    if (i.category_id) refer('category', i.category_id, c.user)
    if (i.owner_sub && i.owner_sub !== subOf(c.user)) throw bad('본인의 개인 예산만 저장합니다.')
    if (!isCurrency(i.amount.currency) || i.amount.minor < 0)
      throw bad('예산 금액이 잘못되었습니다.')
    return [i.category_id ?? '', i.owner_sub ?? '', i.amount.currency].join()
  })
  if (new Set(keys).size !== keys.length) throw bad('같은 분류의 예산이 두 개입니다.')
  if (b.trip_id) {
    replace(c.user, { kind: 'trip', month: null, trip_id: b.trip_id }, b.budgets)
    syncTripColumns(store.trips.get(b.trip_id)!)
  } else {
    // 뒤의 달에도 넣으면 열두 달 치를 저장한다
    for (let n = 0; n <= (b.copy_to_following ? 11 : 0); n++) {
      const month = `${shiftMonth(b.month.slice(0, 7), n)}-01`
      replace(c.user, { kind: 'monthly', month, trip_id: null }, b.budgets)
    }
  }
  const rows = budgetRows(c.user, b.month ?? null, b.trip_id ?? null)
  return { status: 200, body: { items: rows, nextCursor: null } }
})

// ───────── 환율 ─────────
route('GET', '/api/v1/ledger/fx', 'getFxRates', (c) => {
  const date = dateParam(c.query, 'date', true)!
  const base = c.query.get('base') ?? ''
  const quotes = (c.query.get('quotes') ?? '').split(',').filter(Boolean)
  if (quotes.length === 0 || ![base, ...quotes].every(isCurrency))
    throw bad('통화 코드가 잘못되었습니다.')
  // 고시되지 않는 통화(TWD, VND)는 빼고 돌려준다
  const rates = quotes.flatMap((q) => {
    const rate = crossRate(base, q, date)
    return rate ? [[q, rate]] : []
  })
  return {
    status: 200,
    body: {
      date: rateOn('KRW', date)?.date ?? date,
      base,
      rates: Object.fromEntries(rates),
      source: 'ecb',
    },
  }
})

// ───────── 정산 ─────────

/** 공동 계정에서 나간 돈은 정산하지 않는다. 차액 = 낸 돈 − 부담액 + 보낸 정산 − 받은 정산 */
function settle(from: string, to: string) {
  const row = () => ({ paid: 0, owed: 0, adjusted: 0 })
  const sums: Record<string, ReturnType<typeof row>> = Object.fromEntries(
    SUBS.map((s) => [s, row()]),
  )
  let estimated = 0
  for (const t of store.transactions.values()) {
    if (t.deleted_at || !counted(t) || t.booked_on < from || t.booked_on > to) continue
    const other = t.scope === 'personal' && t.beneficiary_sub
    if (t.visibility === 'private' || (t.scope !== 'shared' && !other)) continue
    const own = t.entries.filter((e: Rec) => payerOf(e) && payerOf(e) !== other)
    if (own.length === 0) continue
    if (own.some((e: Rec) => e.amount_state === 'estimated')) estimated++
    for (const e of own) sums[payerOf(e)!]!.paid -= e.base_minor_jpy
    const total = -sum(own.map((e: Rec) => e.base_minor_jpy))
    const bps = Object.fromEntries(t.shares.map((s: Rec) => [s.user_sub, s.share_bps]))
    const owed = other ? { [other]: total } : computeShares(total, bps, payerOf(own[0])!)
    for (const [sub, minor] of Object.entries(owed)) sums[sub]!.owed += minor
  }
  for (const s of store.settlements.values()) {
    if (s.to < from || s.from > to) continue
    sums[s.from_sub]!.adjusted += s.amount_minor_jpy
    sums[s.to_sub]!.adjusted -= s.amount_minor_jpy
  }
  const net = (s: string) => sums[s]!.paid - sums[s]!.owed + sums[s]!.adjusted
  const receiver = SUBS.find((s) => net(s) > 0) ?? null
  return {
    from,
    to,
    from_sub: receiver ? SUBS.find((s) => s !== receiver)! : null,
    to_sub: receiver,
    amount_minor_jpy: receiver ? net(receiver) : 0,
    people: SUBS.map((user_sub) => ({
      user_sub,
      paid_minor_jpy: sums[user_sub]!.paid,
      owed_minor_jpy: sums[user_sub]!.owed,
      adjusted_minor_jpy: sums[user_sub]!.adjusted,
    })),
    estimated_count: estimated,
  }
}

route('GET', '/api/v1/ledger/settlement', 'previewSettlement', (c) => {
  const [from, to] = [dateParam(c.query, 'from', true)!, dateParam(c.query, 'to', true)!]
  if (from > to) throw bad('from은 to보다 늦을 수 없습니다.')
  return { status: 200, body: settle(from, to) }
})

route('GET', '/api/v1/ledger/settlements', 'listSettlements', (c) =>
  page(
    [...store.settlements.values()].sort((a, b) => b.created_at.localeCompare(a.created_at)),
    c.query,
  ),
)

route('POST', '/api/v1/ledger/settlements', 'createSettlement', (c) => {
  const b = c.body
  if (b.from > b.to) throw bad('from은 to보다 늦을 수 없습니다.')
  if (store.settlements.has(b.id)) throw bad('이미 있는 ID입니다.')
  if (!b.from_account_id !== !b.to_account_id) throw bad('보낸 계정과 받은 계정을 함께 고르십시오.')
  const p = settle(b.from, b.to)
  if (!p.from_sub || !p.to_sub) throw bad('정산할 금액이 없습니다.')
  let transaction: Rec | null = null
  if (b.from_account_id) {
    const [src, dst] = [b.from_account_id, b.to_account_id].map((id) =>
      refer('account', id, c.user),
    )
    if (src!.owner_sub !== p.from_sub || dst!.owner_sub !== p.to_sub)
      throw bad('보내는 사람과 받는 사람의 계정을 고르십시오.')
    transaction = createTransaction(
      {
        id: uuidv7(),
        type: 'transfer',
        occurred_at: nowIso(),
        occurred_tz: 'Asia/Tokyo',
        total: { minor: p.amount_minor_jpy, currency: 'JPY' },
        scope: 'shared',
        trip_id: null,
        note: '정산',
        entries: [
          { account_id: src!.id, amount_minor: -p.amount_minor_jpy },
          { account_id: dst!.id, amount_minor: p.amount_minor_jpy },
        ],
      },
      c.user,
    )
  }
  const s = {
    id: b.id,
    from: b.from,
    to: b.to,
    from_sub: p.from_sub,
    to_sub: p.to_sub,
    amount_minor_jpy: p.amount_minor_jpy,
    transaction_id: transaction?.id ?? null,
    created_at: nowIso(),
  }
  store.settlements.set(s.id, s)
  return { status: 201, body: s }
})

// ───────── 여행 지출 ─────────

const tripRows = (tripId: string, user: string) =>
  list('transaction', user).filter((t) => t.trip_id === tripId)

/** 아직 결제하지 않은 예약 금액. 거래가 연결된 카드는 이미 결제한 것으로 본다 */
function reserved(tripId: string): number {
  const paid = new Set(
    [...store.transactions.values()].filter((t) => !t.deleted_at).map((t) => t.card_id),
  )
  return sum(
    [...store.cards.values()]
      .filter(
        (x) => x.trip_id === tripId && x.cost_amount && !paid.has(x.id) && x.status !== 'candidate',
      )
      .map((x) =>
        moneyToJpy(
          { minor: Math.round(x.cost_amount), currency: x.cost_currency ?? 'JPY' },
          today(),
        ),
      ),
  )
}

/** 비교할 지난 여행. 같은 나라가 없으면 모든 여행을 쓴다 */
function pastTrips(t: Rec, user: string): Rec[] {
  const done = [...store.trips.values()].filter(
    (x) => x.id !== t.id && x.end_date < today() && tripRows(x.id, user).some(counted),
  )
  const near = done.filter((x) => x.countries.some((k: string) => t.countries.includes(k)))
  return near.length > 0 ? near : done
}

const tripDates = (t: Rec) =>
  Array.from({ length: daysBetween(t.start_date, t.end_date) + 1 }, (_, i) =>
    addDays(t.start_date, i),
  )

route('GET', '/api/v1/trips/{tripId}/ledger', 'getTripLedger', (c) => {
  const t = trip(c.params.tripId!)
  const rows = tripRows(t.id, c.user)
  const budgets = list('budget', c.user).filter((b) => b.trip_id === t.id)
  const whole = budgets.filter((b) => !b.category_id && !b.owner_sub)
  const now = today()
  const all = spent(rows)
  const kept = reserved(t.id)
  const budget = whole.length ? sum(whole.map((b) => moneyToJpy(b.amount, now))) : null
  const left =
    now > t.end_date ? 0 : daysBetween(now < t.start_date ? t.start_date : now, t.end_date) + 1
  const spentToday = spent(rows.filter((x) => x.booked_on === now))
  const traveling = t.start_date <= now && now <= t.end_date
  const elapsed = Math.max(1, Math.min(tripDates(t).length, daysBetween(t.start_date, now) + 1))
  const byCurrency = new Map<string, number>()
  for (const x of rows.filter(counted))
    byCurrency.set(
      x.total.currency,
      (byCurrency.get(x.total.currency) ?? 0) + (x.type === 'refund' ? -1 : 1) * x.total.minor,
    )
  const past = pastTrips(t, c.user)
  const perDay = past.flatMap((p) =>
    tripDates(p).map((d) => spent(tripRows(p.id, c.user).filter((x) => x.booked_on === d))),
  )
  return {
    status: 200,
    body: {
      trip_id: t.id,
      budgets: whole.map((b) => b.amount),
      spent: [...byCurrency].map(([currency, minor]) => ({ minor, currency })),
      spent_minor_jpy: all,
      budget_minor_jpy: budget,
      reserved_minor_jpy: kept,
      allowance_today_minor_jpy:
        budget === null || !traveling
          ? null
          : Math.floor((budget - (all - spentToday) - kept) / left) - spentToday,
      days_left: left,
      categories: categoryAmounts(
        rows,
        [],
        budgets.filter((b) => b.category_id && !b.owner_sub),
        c.user,
      ),
      days: dayAmounts(rows),
      people: people(rows),
      per_day_minor_jpy: mulDiv(all, 1, elapsed),
      past_per_day_minor_jpy: past.length ? mulDiv(sum(perDay), 1, perDay.length) : null,
      past_trip_count: past.length,
      household_net_minor_jpy: null,
    },
  }
})

route('GET', '/api/v1/trips/{tripId}/budget-draft', 'getTripBudgetDraft', (c) => {
  const t = trip(c.params.tripId!)
  const past = pastTrips(t, c.user)
  const byCategory = new Map<string, number[]>()
  for (const p of past)
    for (const day of tripDates(p)) {
      const rows = tripRows(p.id, c.user).filter((x) => x.booked_on === day)
      for (const id of new Set(
        rows.filter(counted).flatMap((x) => x.splits.map((s: Rec) => s.category_id)),
      ))
        byCategory.set(id, [...(byCategory.get(id) ?? []), spent(rows, new Set([id]))])
    }
  const days = tripDates(t).length
  const medians = [...byCategory].map(([id, v]) => ({
    id,
    double: doubleMedian(v),
    count: v.length,
  }))
  const kept = reserved(t.id)
  return {
    status: 200,
    body: {
      trip_id: t.id,
      reserved_minor_jpy: kept,
      // `spent_minor_jpy`는 분류별 하루 금액이다
      daily: medians.map((m) => ({
        category_id: m.id,
        spent_minor_jpy: mulDiv(m.double, 1, 2),
        budget_minor_jpy: null,
        previous_minor_jpy: 0,
        count: m.count,
      })),
      total_minor_jpy: kept + mulDiv(sum(medians.map((m) => m.double)), days, 2),
      based_on: past.map((p) => p.id),
    },
  }
})
