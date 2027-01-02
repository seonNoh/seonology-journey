import { albumMedia } from '../albums'
import { bad, notFound, route, trip } from '../http'
import { byRecent } from '../media'
import { countPublicRequest, PUBLIC_HEADERS } from '../shares'
import { store, type MediaRecord, type Rec } from '../store'
import { attachment, createArchives, findArchive, zipStream } from '../zip'

/** 대상 사진과 zip의 제목. 휴지통의 사진과, 여행과 앨범에서는 예약 바우처를 뺀다 */
function chosen(b: Rec): { title: string; media: MediaRecord[] } {
  if (b.trip_id) {
    const t = trip(b.trip_id)
    const media = [...store.media.values()].filter(
      (m) => m.item.trip_id === t.id && m.item.media_type !== 'voucher',
    )
    return { title: t.title, media }
  }
  let ids: string[] = b.media_ids
  let title = 'journey'
  if (b.album_id) {
    const a = store.albums.get(b.album_id)
    if (!a) throw notFound('앨범')
    ids = albumMedia(a).filter((id) => store.media.get(id)!.item.media_type !== 'voucher')
    title = a.title
  } else if (ids.some((id) => !store.media.has(id))) throw notFound('사진')
  return { title, media: [...new Set(ids)].map((id) => store.media.get(id)!) }
}

route(
  'POST',
  '/api/v1/downloads',
  'createDownload',
  (c) => {
    const keys = ['trip_id', 'album_id', 'media_ids'].filter((k) => c.body[k] !== undefined)
    if (keys.length !== 1) throw bad('trip_id, album_id, media_ids 가운데 하나만 보냅니다.')
    const { title, media } = chosen(c.body)
    const stored = media
      .map((m) => m.item)
      .filter((m) => m.original_state === 'stored')
      .sort((a, b) => byRecent(b, a))
    return {
      status: 201,
      body: {
        items: createArchives(stored, title, c.origin),
        skipped_count: media.length - stored.length,
      },
    }
  },
  { strict: true },
)

route(
  'GET',
  '/api/v1/public/downloads/{token}',
  'getPublicDownload',
  (c) => {
    countPublicRequest()
    const archive = findArchive(c.params.token!)
    if (!archive) throw notFound('내려받기')
    const log = {
      file_name: archive.file_name,
      names: archive.entries.map((e) => e.name),
      completed: false,
    }
    store.downloadLog.push(log)
    return {
      status: 200,
      headers: {
        'Content-Type': 'application/zip',
        'Content-Disposition': attachment(archive.file_name),
      },
      stream: zipStream(archive, () => (log.completed = true)),
    }
  },
  { strict: true, noAuth: true, headers: PUBLIC_HEADERS },
)
