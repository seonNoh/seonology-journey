import type { PlanCard } from '@/api/types'

/**
 * 카드 장소까지의 Google 지도 길찾기 주소. 출발지를 넣지 않으면 Google 지도가 현재 위치를 쓰거나 입력을 받는다.
 * https://developers.google.com/maps/documentation/urls/get-started
 */
export function placeDirectionsUrl(
  card: Pick<PlanCard, 'geom' | 'address' | 'place_name' | 'place_name_local'>,
): string | null {
  const destination = card.geom
    ? `${card.geom.lat},${card.geom.lng}`
    : (card.address ?? card.place_name_local ?? card.place_name)?.trim()
  if (!destination) return null
  return `https://www.google.com/maps/dir/?${new URLSearchParams({ api: '1', destination }).toString()}`
}
