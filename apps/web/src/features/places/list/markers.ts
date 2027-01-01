import type { TFunction } from 'i18next'
import type { SavedPlace } from '@/api/types'
import type { MapMarker } from '@/components/mapTypes'
import { placeMeta, placeName } from '../placeMeta'

/**
 * 장소의 핀. 평점이나 「찜」이 있으면 글자를 적고, 없으면 분류 색의 점으로 그린다.
 * 분류 색은 작은 글자와의 대비가 4.5:1에 못 미쳐 글자가 있는 핀에는 글자색 바탕을 쓴다(문서 03의 검은 알약 핀).
 */
export function placeMarkers(places: SavedPlace[], lang: string, t: TFunction): MapMarker[] {
  return places.map((p) => {
    const name = placeName(p, lang)
    const stars = p.average_stars?.toFixed(1)
    const text = stars ?? (p.wished ? t('places.wishPin') : undefined)
    return {
      id: p.id,
      lat: p.geom.lat,
      lng: p.geom.lng,
      color: text === undefined ? placeMeta(p.category).color : 'var(--color-text)',
      label: stars ? t('places.pin', { name, n: stars }) : name,
      text,
    }
  })
}
