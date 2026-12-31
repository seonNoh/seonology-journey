import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import type { PartnerPresence, PlanCard, TransitDetails } from '@/api/types'
import { LazyMap, type MapLine, type MapMarker } from '@/components/LazyMap'
import { CATEGORY_HEX, COLOR_PARTNER, COLOR_PRIMARY } from '@/lib/cardMeta'
import { decodePolyline } from '@/lib/polyline'
import type { Position } from '@/features/guide/useGeolocation'

interface Props {
  cards: PlanCard[]
  partner?: PartnerPresence | null
  me?: Position | null
  onOpenCard?: (id: string) => void
  /** 강조할 카드 */
  selectedId?: string | null
  /** 목록에서 고른 카드. 지도를 이 카드의 핀으로 옮긴다 */
  focusId?: string
  className?: string
}

/** 경로 폴리라인과 카드 마커를 그리는 지도 */
export function PlanMap({
  cards,
  partner,
  me,
  onOpenCard,
  selectedId,
  focusId,
  className = '',
}: Props) {
  const { t } = useTranslation()
  const markers = useMemo<MapMarker[]>(() => {
    const list: MapMarker[] = cards
      .filter((c) => c.geom)
      .map((c) => ({
        id: c.id,
        lat: c.geom!.lat,
        lng: c.geom!.lng,
        color: CATEGORY_HEX[c.category],
        label: c.title,
      }))
    const loc = partner?.location
    if (loc)
      list.push({
        id: 'partner',
        lat: loc.lat,
        lng: loc.lng,
        color: COLOR_PARTNER,
        label: partner!.username,
      })
    if (me)
      list.push({ id: 'me', lat: me.lat, lng: me.lng, color: COLOR_PRIMARY, label: t('guide.me') })
    return list
  }, [cards, partner, me, t])

  const lines = useMemo<MapLine[]>(() => {
    const out: MapLine[] = []
    for (const c of cards) {
      if (c.category !== 'transit') continue
      const d = c.details as TransitDetails
      const whole = decodePolyline(d.polyline)
      if (whole.length > 1) out.push({ id: c.id, coords: whole })
      else
        (d.segments ?? []).forEach((s, i) => {
          const pts = decodePolyline(s.polyline)
          if (pts.length > 1) out.push({ id: `${c.id}:${i}`, coords: pts })
        })
    }
    return out
  }, [cards])

  return (
    <LazyMap
      markers={markers}
      lines={lines}
      selectedId={selectedId}
      focusId={focusId}
      className={className}
      ariaLabel={t('map.label')}
      fallbackText={t('map.unavailable')}
      onMarkerClick={(id) => id !== 'partner' && id !== 'me' && onOpenCard?.(id)}
    />
  )
}
