import { notFound, page, route } from '../http'
import {
  countPublicRequest,
  createShare,
  openShare,
  PUBLIC_HEADERS,
  sharedDays,
  sharedItem,
  sharedMedia,
  shareOut,
} from '../shares'
import { store } from '../store'
import { nowIso } from '../util'

const strict = { strict: true }

route(
  'GET',
  '/api/v1/shares',
  'listShareLinks',
  (c) => page([...store.shares.values()].reverse().map(shareOut), c.query),
  strict,
)

route(
  'POST',
  '/api/v1/shares',
  'createShareLink',
  (c) => ({ status: 201, body: createShare(c.body, c.appOrigin || c.origin) }),
  strict,
)

route(
  'DELETE',
  '/api/v1/shares/{id}',
  'revokeShareLink',
  (c) => {
    const s = store.shares.get(c.params.id!)
    if (!s) throw notFound('공유 링크')
    s.revoked_at ??= nowIso()
    return { status: 204 }
  },
  strict,
)

route(
  'GET',
  '/api/v1/public/shares/{token}',
  'getPublicShare',
  (c) => {
    countPublicRequest()
    const s = openShare(c.params.token!)
    const first = !c.query.has('cursor')
    const out = page(
      sharedMedia(s).map((m) => sharedItem(s, m)),
      c.query,
      { kind: s.kind, title: s.title, days: first ? sharedDays(s) : [] },
    )
    if (first) s.view_count += 1
    return out
  },
  { ...strict, noAuth: true, headers: PUBLIC_HEADERS },
)
