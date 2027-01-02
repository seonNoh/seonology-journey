import { store, withOrigin, type Rec } from './store'

/** 앨범에 보이는 사진 번호. 휴지통의 사진은 빠지지만 `_media_ids`에는 남아 있다 */
export const albumMedia = (a: Rec): string[] =>
  a._media_ids.filter((id: string) => store.media.has(id))

export function albumOut(a: Rec): Rec {
  const { _media_ids, ...row } = a
  const media_ids = albumMedia(a)
  const cover_media_id = store.media.has(a.cover_media_id) ? a.cover_media_id : null
  const first = store.media.get(cover_media_id ?? media_ids[0] ?? '')
  const cover_url = first && withOrigin(first.item, store.origin).thumb_sm_url
  return {
    ...row,
    cover_media_id,
    media_ids,
    item_count: media_ids.length,
    ...(cover_url ? { cover_url } : {}),
  }
}
