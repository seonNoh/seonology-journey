import type { Coordinates, SavedPlace, Visit } from '@/api/types'
import { localName, placeName } from '../placeMeta'

const HANGUL = /[\u1100-\u11ff\u3130-\u318f\uac00-\ud7af]/

/**
 * 외부 자료의 글 가운데 지금 화면 언어로 읽을 수 있는 것만 돌려준다.
 * 한국 지역에는 일본어 이름이 없고 Google의 영업시간은 한국어로 오므로, 일본어 화면에서는 그 칸을 비운다.
 */
export const readable = (text: string | null | undefined, lang: string): string | null =>
  !text || (lang.startsWith('ja') && HANGUL.test(text)) ? null : text

/** 이름 아래에 적을 다른 이름. 겹치는 이름과 화면 언어로 읽을 수 없는 이름을 뺀다 */
export function otherNames(place: Pick<SavedPlace, 'name' | 'alias'>, lang: string): string[] {
  const shown = placeName(place, lang)
  return [...new Set([localName(place.name, lang), place.name.original])].filter(
    (n) => n !== shown && readable(n, lang),
  )
}

/** 저장된 주소라도 http와 https만 연다 */
export function webUrl(text: string | null | undefined): URL | null {
  if (!text) return null
  try {
    const url = new URL(text)
    return url.protocol === 'https:' || url.protocol === 'http:' ? url : null
  } catch {
    return null
  }
}

/**
 * Google 지도 길찾기 주소. 장소 번호가 있으면 함께 보내 같은 가게로 안내한다.
 * https://developers.google.com/maps/documentation/urls/get-started
 */
export function directionsUrl(place: {
  geom: Coordinates
  google_place_id?: string | null
}): string {
  const q = new URLSearchParams({
    api: '1',
    destination: `${place.geom.lat},${place.geom.lng}`,
    ...(place.google_place_id ? { destination_place_id: place.google_place_id } : {}),
  })
  return `https://www.google.com/maps/dir/?${q.toString()}`
}

/** 장소가 있는 곳의 시간대 */
export const placeTimeZone = (place: Pick<SavedPlace, 'country_code'>): string =>
  ({ JP: 'Asia/Tokyo', KR: 'Asia/Seoul', OTHER: undefined })[place.country_code] ??
  Intl.DateTimeFormat().resolvedOptions().timeZone

/** 도착 시각을 옮기면 머문 시간을 유지한다. 떠난 시각이 도착보다 빠르면 서버가 거절한다 */
export function movedLeftAt(visit: Pick<Visit, 'arrived_at' | 'left_at'>, arrived: string) {
  if (!visit.left_at) return visit.left_at
  const stay = Date.parse(visit.left_at) - Date.parse(visit.arrived_at)
  return new Date(Date.parse(arrived) + stay).toISOString()
}

/** 내 메뉴 평가: 좋음 1, 아쉬움 -1, 없음 0 */
export const verdictOf = (
  dish: { liked_by: string[]; disliked_by: string[] },
  sub: string | undefined,
): -1 | 0 | 1 =>
  !sub ? 0 : dish.liked_by.includes(sub) ? 1 : dish.disliked_by.includes(sub) ? -1 : 0
