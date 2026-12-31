import { applyPatch, notFound, page, route, trip } from '../http'
import { store } from '../store'
import { nowIso, uuidv7 } from '../util'

/** 실제 서버처럼 지출은 변경 추적이 없어 `/sync/changes`와 `sync.changed`에 나오지 않는다 */

route('GET', '/api/v1/trips/{tripId}/expenses', 'listExpenses', (c) => {
  trip(c.params.tripId!)
  const list = [...store.expenses.values()]
    .filter((e) => e.trip_id === c.params.tripId)
    .sort((a, b) => b.spent_at.localeCompare(a.spent_at))
  const totals = { JPY: 0, KRW: 0 }
  for (const e of list) totals[e.currency as 'JPY' | 'KRW'] += e.amount
  return page(list, c.query, { totals })
})

route('POST', '/api/v1/trips/{tripId}/expenses', 'createExpense', (c) => {
  trip(c.params.tripId!)
  const b = c.body
  const e = {
    id: uuidv7(),
    trip_id: c.params.tripId,
    ...b,
    currency: b.currency ?? 'JPY',
    payment_method: b.payment_method ?? 'card',
    spent_at: b.spent_at ?? nowIso(),
    created_by: c.user,
    version: 1,
  }
  store.expenses.set(e.id, e)
  return { status: 201, body: e }
})

route('PATCH', '/api/v1/expenses/{id}', 'patchExpense', (c) => {
  const e = store.expenses.get(c.params.id!)
  if (!e) throw notFound('지출')
  applyPatch(e, c.body, c.user, '지출')
  delete e.updated_by
  return { status: 200, body: e }
})

route('DELETE', '/api/v1/expenses/{id}', 'deleteExpense', (c) => {
  if (!store.expenses.delete(c.params.id!)) throw notFound('지출')
  return { status: 204 }
})
