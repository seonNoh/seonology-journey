import { useEffect, useRef } from 'react'
import { AdvancedMarker, APIProvider, ColorScheme, Map, useMap } from '@vis.gl/react-google-maps'
import { useTranslation } from 'react-i18next'
import { env } from '@/lib/env'
import { useColorScheme } from '@/app/theme'
import { COLOR_PRIMARY, resolveColor } from '@/lib/cardMeta'
import {
  DEFAULT_MAP_CENTER,
  DEFAULT_MAP_ZOOM,
  markerStyle,
  markerText,
  NO_LINES,
  type MapLine,
  type MapMarker,
  type MapProps,
} from './mapTypes'

/** 일반 Google 지도 위에 경로선(파란 3px)과 카드 마커를 그린다. 표시 규칙은 MapLibre 때와 같다. */
function Overlay({
  markers,
  lines,
  selectedId,
  hoverId,
  focusId,
  onMarkerClick,
}: Pick<MapProps, 'markers' | 'selectedId' | 'hoverId' | 'focusId' | 'onMarkerClick'> & {
  lines: MapLine[]
}) {
  const map = useMap()
  const focus = focusId ? markers.find((m) => m.id === focusId) : undefined
  const focused = useRef(false)
  focused.current = focus !== undefined

  useEffect(() => {
    if (!map) return
    const polylines = lines
      .filter((l) => l.coords.length > 1)
      .map(
        (l) =>
          new google.maps.Polyline({
            map,
            path: l.coords.map(([lng, lat]) => ({ lat, lng })),
            strokeColor: resolveColor(COLOR_PRIMARY),
            strokeWeight: 3,
            strokeOpacity: 1,
          }),
      )
    return () => polylines.forEach((p) => p.setMap(null))
  }, [map, lines])

  useEffect(() => {
    // 고른 카드를 보는 동안에는 내 위치 등이 바뀌어도 전체가 보이도록 되돌리지 않는다
    if (!map || focused.current) return
    const bounds = new google.maps.LatLngBounds()
    markers.forEach((m) => bounds.extend({ lat: m.lat, lng: m.lng }))
    lines.forEach((l) => l.coords.forEach(([lng, lat]) => bounds.extend({ lat, lng })))
    if (!bounds.isEmpty()) {
      map.fitBounds(bounds, 56)
      // 점 하나뿐일 때 과도하게 확대하지 않는다
      google.maps.event.addListenerOnce(map, 'idle', () => {
        if ((map.getZoom() ?? 0) > 15) map.setZoom(15)
      })
    } else {
      // 좌표가 있는 카드가 없으면(일자 필터로 비게 된 경우 포함) 기본 위치로 돌아간다
      map.setCenter(DEFAULT_MAP_CENTER)
      map.setZoom(DEFAULT_MAP_ZOOM)
    }
  }, [map, markers, lines])

  const [lat, lng] = [focus?.lat, focus?.lng]
  useEffect(() => {
    if (map && lat !== undefined && lng !== undefined) map.panTo({ lat, lng })
  }, [map, focusId, lat, lng])

  return (
    <>
      {markers.map((m: MapMarker) => (
        <AdvancedMarker
          key={m.id}
          position={{ lat: m.lat, lng: m.lng }}
          title={m.label}
          // 가리키거나 고른 핀이 겹친 핀에 가리지 않게 한다
          zIndex={m.id === hoverId ? 2 : m.id === selectedId ? 1 : null}
          onClick={() => onMarkerClick?.(m.id)}
        >
          <button
            type="button"
            aria-label={m.label ?? m.id}
            data-testid="map-marker"
            style={markerStyle(m, m.id === selectedId, COLOR_PRIMARY, m.id === hoverId)}
          >
            {markerText(m)}
          </button>
        </AdvancedMarker>
      ))}
    </>
  )
}

export default function GoogleMapView({
  markers,
  lines = NO_LINES,
  selectedId,
  hoverId,
  focusId,
  onMarkerClick,
  className = '',
  ariaLabel,
}: MapProps) {
  const { i18n } = useTranslation()
  const scheme = useColorScheme()
  return (
    <div
      role="region"
      aria-label={ariaLabel}
      data-testid="map"
      data-provider="google"
      data-marker-count={markers.length}
      data-line-count={lines.length}
      className={className}
    >
      <APIProvider apiKey={env.googleMapsApiKey} language={i18n.language}>
        <Map
          mapId={env.googleMapsMapId}
          // 다크 모드에서는 지도도 어둡게 그린다. 값이 바뀌면 라이브러리가 지도를 새로 만든다.
          colorScheme={scheme === 'dark' ? ColorScheme.DARK : ColorScheme.LIGHT}
          defaultCenter={DEFAULT_MAP_CENTER}
          defaultZoom={DEFAULT_MAP_ZOOM}
          gestureHandling="cooperative"
          disableDefaultUI
          zoomControl
          style={{ width: '100%', height: '100%' }}
        >
          <Overlay
            markers={markers}
            lines={lines}
            selectedId={selectedId}
            hoverId={hoverId}
            focusId={focusId}
            onMarkerClick={onMarkerClick}
          />
        </Map>
      </APIProvider>
    </div>
  )
}
