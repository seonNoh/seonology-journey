import { createHash, randomBytes } from 'node:crypto'
import { albumMedia } from './albums'
import { bad, HttpError, notFound } from './http'
import { byRecent } from './media'
import { addDays, store, type MediaRecord, type Rec } from './store'
import { nowIso } from './util'

/** 공유 링크. 응답은 아래에 적은 값만 골라 새로 만들고 `MediaItem`을 넘기지 않는다 */

/** 공개 경로의 모든 응답에 붙인다. 오류도 같다 */
export const PUBLIC_HEADERS = {
  'X-Robots-Tag': 'noindex, nofollow',
  'Referrer-Policy': 'no-referrer',
  'Cache-Control': 'private, no-store',
}
const DEFAULT_DAYS = 14
const MAX_DAYS = 90
const DAY = 86_400_000

/** `remaining`은 429가 되기 전까지 받을 공개 요청 수이다. null이면 제한하지 않는다 */
export const shareControl = { remaining: null as number | null, generation: 1 }

export function resetShares(): void {
  shareControl.remaining = null
  shareControl.generation = 1
}

export function countPublicRequest(): void {
  if (shareControl.remaining === null) return
  if (shareControl.remaining <= 0)
    throw new HttpError(429, 'RATE_LIMITED', '요청이 너무 많습니다. 잠시 뒤에 다시 여십시오.')
  shareControl.remaining--
}

/** 링크를 만료시킨다. 번호가 없으면 모두이다 */
export function expireShares(id?: string): number {
  const rows = [...store.shares.values()].filter((s) => !id || s.id === id)
  for (const s of rows) s.expires_at = new Date(Date.now() - 1000).toISOString()
  return rows.length
}

const hashOf = (token: string) => createHash('sha256').update(token).digest('hex')

export function shareOut(s: Rec): Rec {
  const { _token_hash, ...row } = s
  return row
}

/** 만든 직후의 응답에만 `url`이 있다. 같은 번호로 다시 요청하면 주소 없이 현재 상태를 돌려준다 */
export function createShare(b: Rec, site: string): Rec {
  const old = store.shares.get(b.id)
  if (old) return shareOut(old)
  const isTrip = b.kind === 'trip'
  const [own, other] = isTrip ? [b.trip_id, b.album_id] : [b.album_id, b.trip_id]
  if (!own || other) throw bad(`${b.kind} 공유에는 ${b.kind}_id만 보냅니다.`)
  if (!(isTrip ? store.trips : store.albums).has(own)) throw bad('공유할 대상이 없습니다.')
  if (!b.title.trim()) throw bad('제목을 입력하십시오.')
  const days = b.expires_in_days ?? DEFAULT_DAYS
  if (days < 1 || days > MAX_DAYS) throw bad(`기간은 1~${MAX_DAYS}일입니다.`)
  const token = randomBytes(32).toString('base64url')
  const row: Rec = {
    id: b.id,
    kind: b.kind,
    trip_id: isTrip ? own : null,
    album_id: isTrip ? null : own,
    title: b.title.trim(),
    include_plan: b.include_plan ?? false,
    allow_original: b.allow_original ?? false,
    expires_at: new Date(Date.now() + days * DAY).toISOString(),
    revoked_at: null,
    view_count: 0,
    created_at: nowIso(),
    _token_hash: hashOf(token),
  }
  store.shares.set(row.id, row)
  return { ...shareOut(row), url: `${site}/s/${token}` }
}

/** 없는 토큰, 지난 링크, 중지한 링크, 지운 여행과 앨범은 모두 같은 404이다 */
export function openShare(token: string): Rec {
  const hash = hashOf(token)
  const s = [...store.shares.values()].find((x) => x._token_hash === hash)
  const alive = s && !s.revoked_at && Date.parse(s.expires_at) > Date.now()
  const there = s?.kind === 'trip' ? store.trips.has(s.trip_id) : store.albums.has(s?.album_id)
  if (!alive || !there) throw notFound('공유 링크')
  return s
}

const isShown = ({ item: m, files }: MediaRecord): boolean =>
  m.media_type !== 'voucher' &&
  m.processing_status === 'ready' &&
  !!m.thumb_sm_url &&
  // 위치가 없는 재생본이 있는 동영상만 보인다
  (m.media_type === 'photo' || !!files?.playback)

export function sharedMedia(s: Rec): MediaRecord[] {
  if (s.kind === 'album')
    return albumMedia(store.albums.get(s.album_id)!)
      .map((id) => store.media.get(id)!)
      .filter(isShown)
  // 여행 공유에는 거래에 붙은 사진을 넣지 않는다. 영수증일 수 있다
  const paid = new Set([...store.transactions.values()].flatMap((t) => t.media_ids as string[]))
  return [...store.media.values()]
    .filter((x) => x.item.trip_id === s.trip_id && !paid.has(x.item.id) && isShown(x))
    .sort((a, b) => byRecent(b.item, a.item))
}

/** 15분짜리 주소를 흉내 낸다. 세대가 바뀌면 403이 된다 */
function signed(path: string): string {
  const url = new URL(path, store.origin)
  url.searchParams.set('share', String(shareControl.generation))
  return url.href
}

export function sharedItem(s: Rec, { item: m, files }: MediaRecord): Rec {
  const isVideo = m.media_type === 'video'
  const copy = String(m.thumb_lg_url).replace('s=lg', 's=share')
  return {
    id: m.id,
    kind: m.media_type,
    thumb_url: signed(m.thumb_sm_url),
    view_url: signed(isVideo ? files!.playback!.url : m.thumb_lg_url),
    original_url: s.allow_original && !isVideo ? signed(copy) : null,
    width_px: m.width_px ?? null,
    height_px: m.height_px ?? null,
    taken_on: m.taken_on ?? null,
  }
}

/** 날짜별 카드 제목. 숙소 카드, 하루 이야기, 날짜 메모는 뺀다 */
export function sharedDays(s: Rec): Rec[] {
  if (!s.include_plan || s.kind !== 'trip') return []
  const t = store.trips.get(s.trip_id)!
  const dates: string[] = []
  for (let d = t.start_date; d <= t.end_date; d = addDays(d, 1)) dates.push(d)
  return dates.map((date) => {
    const day = [...store.days.values()].find((x) => x.trip_id === t.id && x.travel_date === date)
    const cards = [...store.cards.values()]
      .filter((c) => day && c.day_id === day.id && c.category !== 'lodging')
      .sort((a, b) => a.sort_order - b.sort_order)
      .map((c) => c.title)
    return { date, title: null, cards }
  })
}
