import type { Station, TransitMode } from '@/api/types'

/** 역 이름 또는 좌표. 좌표가 있으면 좌표를 쓴다. */
export type MapsPlace = string | Pick<Station, 'name' | 'geom'>

/** Google Maps URLs의 travelmode 값 */
export type MapsTravelMode = 'transit' | 'driving' | 'walking'

function placeParam(place: MapsPlace): string {
  if (typeof place === 'string') return place.trim()
  if (place.geom) return `${place.geom.lat},${place.geom.lng}`
  return place.name.trim()
}

/** 교통 카드의 이동 수단에 맞는 travelmode. 항공편은 Google 지도 길찾기 대상이 아니다. */
export function mapsTravelMode(mode: TransitMode | undefined): MapsTravelMode | null {
  switch (mode) {
    case 'flight':
      return null
    case 'car':
    case 'taxi':
      return 'driving'
    case 'walk':
      return 'walking'
    default:
      return 'transit'
  }
}

/**
 * Google 지도 길찾기 주소(Google Maps URLs, API 키 불필요).
 * 앱이 설치된 기기에서는 Google 지도 앱이, 없으면 브라우저가 열린다.
 * 출발 시각 파라미터는 Maps URLs에 없다.
 */
export function googleDirectionsUrl(
  origin: MapsPlace,
  destination: MapsPlace,
  travelmode: MapsTravelMode = 'transit',
): string | null {
  const o = placeParam(origin)
  const d = placeParam(destination)
  if (!o || !d) return null
  const q = new URLSearchParams({ api: '1', origin: o, destination: d, travelmode })
  return `https://www.google.com/maps/dir/?${q.toString()}`
}
