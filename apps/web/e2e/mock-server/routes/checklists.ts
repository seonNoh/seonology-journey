import { applyPatch, notFound, page, route, trip } from '../http'
import { recordChange } from '../changes'
import { store } from '../store'
import { nowIso, uuidv7 } from '../util'

route('GET', '/api/v1/trips/{tripId}/checklists', 'listChecklists', (c) => {
  trip(c.params.tripId!)
  let list = [...store.checklists.values()].filter((x) => x.trip_id === c.params.tripId)
  const g = c.query.get('group')
  if (g) list = list.filter((x) => x.group_name === g)
  list.sort((a, b) => a.sort_order - b.sort_order)
  return page(list, c.query)
})

route('POST', '/api/v1/trips/{tripId}/checklists', 'createChecklist', (c) => {
  trip(c.params.tripId!)
  const max = Math.max(
    0,
    ...[...store.checklists.values()]
      .filter((x) => x.trip_id === c.params.tripId)
      .map((x) => x.sort_order),
  )
  const x = {
    id: uuidv7(),
    trip_id: c.params.tripId,
    is_checked: false,
    sort_order: max + 1,
    ...c.body,
    updated_by: c.user,
    updated_at: nowIso(),
    version: 1,
  }
  store.checklists.set(x.id, x)
  recordChange('checklist', x.id)
  return { status: 201, body: x }
})

route('PATCH', '/api/v1/checklists/{id}', 'patchChecklist', (c) => {
  const x = store.checklists.get(c.params.id!)
  if (!x) throw notFound('체크리스트')
  applyPatch(x, c.body, c.user, '체크리스트')
  recordChange('checklist', x.id)
  return { status: 200, body: x }
})

route('DELETE', '/api/v1/checklists/{id}', 'deleteChecklist', (c) => {
  if (!store.checklists.delete(c.params.id!)) throw notFound('체크리스트')
  recordChange('checklist', c.params.id!)
  return { status: 204 }
})
