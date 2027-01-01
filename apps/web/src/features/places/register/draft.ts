import type { Coordinates, CountryCode, PlaceResolveRequest } from '@/api/types'

const LINK = /https?:\/\/[^\s<>"'「」『』()（）[\]]+/g
/** 숫자 9자리 이상이고 글자가 없으면 전화번호로 본다 */
const isPhone = (s: string) => s.replace(/\D/g, '').length >= 9 && !/\p{L}/u.test(s)
/** 이보다 길면 이름이 아니라 글이다. 서버의 기준과 같다 */
const NAME_LIMIT = 40

/** 주소 하나뿐이면 `url`, 그 밖은 `text`로 보낸다. 글에 섞인 주소는 서버가 떼어 낸다 */
export function resolveBody(input: string): PlaceResolveRequest {
  const text = input.trim()
  return text.match(LINK)?.[0] === text ? { url: text } : { text }
}

export const firstLink = (input: string): string | null => input.match(LINK)?.[0] ?? null

/** 입력에서 사용자가 이름으로 적은 부분. 주소, 전화번호, 긴 글이면 빈 글자이다 */
export function typedName(input: string): string {
  const lines = input
    .replace(LINK, '\n')
    .split('\n')
    .map((l) => l.trim())
    .filter(Boolean)
  const [line = ''] = lines
  return lines.length === 1 && line.length <= NAME_LIMIT && !isPhone(line) ? line : ''
}

/** 핀이 놓인 나라의 처음 값. 대마도와 규슈를 한국으로 보지 않도록 위도에 따라 경도를 나눈다. 틀리면 사용자가 고친다 */
export function countryAt({ lat, lng }: Coordinates): CountryCode {
  const korea =
    lat >= 32.9 &&
    lat <= 38.7 &&
    lng >= 124.5 &&
    (lng < 127.5 || (lat >= 34.2 && lng < 129.1) || (lat >= 34.75 && lng < 131))
  if (korea) return 'KR'
  return lat >= 24 && lat <= 45.6 && lng >= 122.9 && lng <= 146 ? 'JP' : 'OTHER'
}

/** 소수점 여섯째 자리(약 0.1m)까지 남긴다 */
export const roundPin = ({ lat, lng }: Coordinates): Coordinates => ({
  lat: Math.round(lat * 1e6) / 1e6,
  lng: Math.round(lng * 1e6) / 1e6,
})

/** Google에서 찾은 곳을 Google 지도에서 여는 주소. https://developers.google.com/maps/documentation/urls/get-started */
export const googlePlaceUrl = (name: string, placeId: string): string =>
  `https://www.google.com/maps/search/?${new URLSearchParams({ api: '1', query: name, query_place_id: placeId }).toString()}`
