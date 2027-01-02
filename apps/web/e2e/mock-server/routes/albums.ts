import { albumMedia, albumOut } from '../albums'
import { recordChange } from '../changes'
import { bad, conflict, notFound, page, route, trip } from '../http'
import { referMedia } from '../media'
import { store, subOf, type Rec } from '../store'
import { nowIso } from '../util'

const strict = { strict: true }

function album(id: string): Rec {
  const a = store.albums.get(id)
  if (!a) throw notFound('앨범')
  return a
}

function titleOf(text: string): string {
  if (!text.trim()) throw bad('앨범 이름을 입력하십시오.')
  return text.trim()
}

function saved(a: Rec): Rec {
  a.version += 1
  a.updated_at = nowIso()
  recordChange('album', a.id)
  return albumOut(a)
}

route(
  'GET',
  '/api/v1/albums',
  'listAlbums',
  (c) => {
    const tripId = c.query.get('trip')
    const rows = [...store.albums.values()]
      .filter((a) => !tripId || a.trip_id === tripId)
      .sort((a, b) => b.updated_at.localeCompare(a.updated_at) || b.id.localeCompare(a.id))
    return page(rows.map(albumOut), c.query)
  },
  strict,
)

route(
  'POST',
  '/api/v1/albums',
  'createAlbum',
  (c) => {
    const b = c.body
    if (store.albums.has(b.id)) throw bad('이미 있는 앨범 번호입니다.')
    if (b.trip_id) trip(b.trip_id)
    const a: Rec = {
      id: b.id,
      title: titleOf(b.title),
      trip_id: b.trip_id ?? null,
      cover_media_id: null,
      created_by: subOf(c.user),
      version: 1,
      updated_at: nowIso(),
      _media_ids: referMedia(b.media_ids ?? []),
    }
    store.albums.set(a.id, a)
    recordChange('album', a.id)
    return { status: 201, body: albumOut(a) }
  },
  strict,
)

route(
  'PATCH',
  '/api/v1/albums/{id}',
  'patchAlbum',
  (c) => {
    const a = album(c.params.id!)
    const { version, title, cover_media_id: cover } = c.body
    if (version !== a.version) throw conflict('앨범', a.version)
    if (cover && !albumMedia(a).includes(cover)) throw bad('앨범에 없는 사진입니다.')
    if (title !== undefined) a.title = titleOf(title)
    if (cover !== undefined) a.cover_media_id = cover
    return { status: 200, body: saved(a) }
  },
  strict,
)

route(
  'DELETE',
  '/api/v1/albums/{id}',
  'deleteAlbum',
  (c) => {
    store.albums.delete(album(c.params.id!).id)
    recordChange('album', c.params.id!)
    return { status: 204 }
  },
  strict,
)

/** 빼기, 넣기, 순서의 차례로 적용한다 */
route(
  'PUT',
  '/api/v1/albums/{id}/items',
  'updateAlbumItems',
  (c) => {
    const a = album(c.params.id!)
    const { version, add = [], remove = [], order } = c.body
    if (version !== a.version) throw conflict('앨범', a.version)
    const kept = a._media_ids.filter((id: string) => !remove.includes(id))
    let ids = [...new Set<string>([...kept, ...referMedia(add)])]
    if (order) {
      const shown = ids.filter((id) => store.media.has(id))
      if (new Set(order).size !== order.length || order.length !== shown.length)
        throw bad('order에는 앨범의 모든 사진이 한 번씩 있어야 합니다.')
      if (order.some((id: string) => !shown.includes(id))) throw bad('앨범에 없는 사진입니다.')
      // 휴지통의 사진은 화면에 없어 순서를 받을 수 없다. 되살리면 맨 뒤에 나온다
      ids = [...order, ...ids.filter((id) => !store.media.has(id))]
    }
    a._media_ids = ids
    if (!ids.includes(a.cover_media_id)) a.cover_media_id = null
    return { status: 200, body: saved(a) }
  },
  strict,
)
