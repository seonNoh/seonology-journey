import { recordChange } from './changes'
import { bad } from './http'
import { canSee } from './ledger'
import { parseSeedName, SEED_CLIP, seedClip, seedOriginal } from './media-files'
import { dateInTz, store, withOrigin, type MediaRecord, type Rec } from './store'
import { nowIso } from './util'

/** 사진의 휴지통, 상세, 원본 파일. 목록과 일괄 처리는 `routes/media.ts`에 있다 */

/** 휴지통의 사진도 찾는다 */
export const anyMedia = (id: string): MediaRecord | undefined =>
  store.media.get(id) ?? store.mediaTrash.get(id)

/** 촬영지 날짜. 촬영 날짜가 없으면 등록한 날짜이다 */
export const dateOf = (m: Rec): string =>
  m.taken_on ?? dateInTz(new Date(m.created_at), m.taken_tz ?? 'Asia/Seoul')

const timeOf = (m: Rec): string => String(m.taken_at ?? m.created_at)
/** 최근에 찍은 순서 */
export const byRecent = (a: Rec, b: Rec): number =>
  timeOf(b).localeCompare(timeOf(a)) || b.id.localeCompare(a.id)

export function touchMedia(rec: MediaRecord): void {
  rec.item.version += 1
  recordChange('media', rec.item.id)
}

/** 30일 휴지통으로 옮긴다 */
export function trashMedia(rec: MediaRecord): void {
  const { id } = rec.item
  store.media.delete(id)
  store.mediaTrash.set(id, rec)
  rec.item.deleted_at = nowIso()
  touchMedia(rec)
  touchAlbums(id)
}

export function restoreMedia(rec: MediaRecord): void {
  const { id } = rec.item
  store.mediaTrash.delete(id)
  store.media.set(id, rec)
  delete rec.item.deleted_at
  touchMedia(rec)
  touchAlbums(id)
}

/** 사진이 빠지거나 돌아온 앨범의 버전을 올려 다른 기기가 다시 읽게 한다 */
function touchAlbums(mediaId: string): void {
  for (const a of store.albums.values()) {
    if (!a._media_ids.includes(mediaId)) continue
    a.version += 1
    a.updated_at = nowIso()
    recordChange('album', a.id)
  }
}

/** 원본은 있고 재생본이 없어 휴대폰의 변환을 기다리는 동영상 */
export const needsPlayback = (rec: MediaRecord): boolean =>
  rec.item.media_type === 'video' && rec.item.original_state === 'stored' && !rec.files?.playback

export const burstOf = (m: Rec): MediaRecord[] =>
  m.burst_group_id
    ? [...store.media.values()]
        .filter((x) => x.item.burst_group_id === m.burst_group_id)
        .sort((a, b) => byRecent(b.item, a.item))
    : []

/** `MediaDetail`. 거래는 보는 사람이 볼 수 있는 것만 넣는다 */
export function detailOut(rec: MediaRecord, user: string): Rec {
  const media = withOrigin(rec.item, store.origin)
  return {
    media,
    variants: media.variants,
    original_url: media.original_url ?? null,
    original_state: media.original_state,
    original_name: media.original_name ?? null,
    duration_ms: media.duration_ms ?? null,
    is_motion_photo: media.is_motion_photo,
    processing_status: media.processing_status,
    place_id: media.place_id ?? null,
    visit_id: media.visit_id ?? null,
    transaction_ids: [...store.transactions.values()]
      .filter(
        (t) => t.media_ids.includes(media.id) && !t.deleted_at && canSee('transaction', t, user),
      )
      .map((t) => t.id),
    burst: burstOf(media).map((x) => x.item.id),
    deleted_at: media.deleted_at ?? null,
    backed_up_at: rec.backedUpAt ?? null,
    scenes: (rec.scenes ?? []).map(({ ms }) => ({ ms })),
  }
}

/** 원본 주소가 내보내는 파일과 같은 내용. 원본이 서버에 없으면 null이다 */
export function originalBytes(rec: MediaRecord): Buffer | null {
  if (rec.item.original_state !== 'stored') return null
  if (rec.bytes) return rec.bytes
  const url = new URL(String(rec.item.original_url), 'http://x')
  const name = decodeURIComponent(url.pathname.slice('/files/'.length))
  return originalFile(name, url.searchParams)
}

/** 예시 사진과 동영상의 원본 */
export function originalFile(name: string, q: URLSearchParams): Buffer | null {
  // 번호가 없는 주소는 재생본이다
  if (name === 'seed-clip.webm') return q.has('id') ? seedClip(q.get('id')!) : SEED_CLIP
  const image = parseSeedName(name)
  return image && seedOriginal(image)
}

/** 본문의 사진 번호를 확인하고 되풀이한 번호를 뺀다 */
export function referMedia(ids: string[]): string[] {
  const unknown = ids.find((id) => !store.media.has(id))
  if (unknown) throw bad(`사진을 찾을 수 없습니다: ${unknown}`)
  return [...new Set(ids)]
}
