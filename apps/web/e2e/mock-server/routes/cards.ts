import { applyPatch, bad, card, conflict, notFound, page, requiresDay, route, trip } from '../http'
import { recordChange } from '../changes'
import { buildCard, store, type Rec } from '../store'
import { nowIso } from '../util'
import { cardChanged } from '../ws'

route('GET', '/api/v1/trips/{tripId}/cards', 'listPlanCards', (c) => {
  trip(c.params.tripId!)
  let list = [...store.cards.values()].filter((x) => x.trip_id === c.params.tripId)
  const cat = c.query.get('category')
  const day = c.query.get('dayId')
  if (cat) list = list.filter((x) => x.category === cat)
  if (day) list = list.filter((x) => x.day_id === day)
  if (c.query.get('unassigned') === 'true') list = list.filter((x) => !x.day_id)
  list.sort((a, b) => a.sort_order - b.sort_order)
  return page(list, c.query)
})

route('POST', '/api/v1/trips/{tripId}/cards', 'createPlanCard', (c) => {
  const t = trip(c.params.tripId!)
  const b = c.body
  const status = b.status ?? (b.category === 'visit_candidate' ? 'candidate' : 'planned')
  if (requiresDay(b.category, status) && !b.day_id) throw bad('이 카드는 day_id가 필요합니다.')
  if (b.day_id) {
    const d = store.days.get(b.day_id)
    if (!d || d.trip_id !== t.id) throw bad('day_id가 이 여정의 일차가 아닙니다.')
  }
  if (b.details?.category !== b.category) throw bad('details.category가 category와 다릅니다.')
  const max = Math.max(
    0,
    ...[...store.cards.values()].filter((x) => x.trip_id === t.id).map((x) => x.sort_order),
  )
  const created = buildCard(t.id, {
    ...b,
    status,
    timezone: b.timezone ?? t.timezone,
    sort_order: b.sort_order ?? max + 1,
    created_by: c.user,
    updated_by: c.user,
  })
  store.cards.set(created.id, created)
  recordChange('plan_card', created.id)
  cardChanged(t.id, 'created', created, c.user)
  return { status: 201, body: created }
})

route('PATCH', '/api/v1/cards/{cardId}', 'patchPlanCard', (c) => {
  const x = card(c.params.cardId!)
  const next = { ...x, ...c.body }
  if (requiresDay(next.category, next.status) && !next.day_id)
    throw bad('이 카드는 day_id가 필요합니다.')
  applyPatch(x, c.body, c.user, '카드')
  recordChange('plan_card', x.id)
  cardChanged(x.trip_id, 'updated', x, c.user)
  return { status: 200, body: x }
})

route('DELETE', '/api/v1/cards/{cardId}', 'deletePlanCard', (c) => {
  const x = card(c.params.cardId!)
  store.cards.delete(x.id)
  recordChange('plan_card', x.id)
  cardChanged(x.trip_id, 'deleted', x, c.user)
  return { status: 204 }
})

route('POST', '/api/v1/trips/{tripId}/cards:reorder', 'reorderPlanCards', (c) => {
  const t = trip(c.params.tripId!)
  const items: Rec[] = c.body.items
  for (const it of items) {
    const x = card(it.card_id)
    if (x.trip_id !== t.id) throw notFound('카드')
    if (x.version !== it.version) throw conflict('카드', x.version)
  }
  for (const it of items) {
    const x = card(it.card_id)
    if ('day_id' in it) x.day_id = it.day_id
    if ('sort_order' in it) x.sort_order = it.sort_order
    if ('start_at' in it) x.start_at = it.start_at
    x.version += 1
    x.updated_by = c.user
    x.updated_at = nowIso()
    recordChange('plan_card', x.id)
    cardChanged(t.id, 'reordered', x, c.user)
  }
  return { status: 204 }
})
