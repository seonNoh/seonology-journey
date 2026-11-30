import { useEffect } from 'react'
import { AdvancedMarker, APIProvider, ColorScheme, Map, useMap } from '@vis.gl/react-google-maps'
import { useTranslation } from 'react-i18next'
import { env } from '@/lib/env'
import { useColorScheme } from '@/app/theme'
import { COLOR_PRIMARY, resolveColor } from '@/lib/cardMeta'
import {
  DEFAULT_MAP_CENTER,
  DEFAULT_MAP_ZOOM,
  markerStyle,
  type MapLine,
  type MapMarker,
  type MapProps,
} from './mapTypes'

/** 일반 Google 지도 위에 경로선(파란 3px)과 카드 마커를 그린다. 표시 규칙은 MapLibre 때와 같다. */
function Overlay({
  markers,
  lines,
  selectedId,
  onMarkerClick,
}: Pick<MapProps, 'markers' | 'selectedId' | 'onMarkerClick'> & { lines: MapLine[] }) {
  const map = useMap()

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
    return () => polylines.forEach((p) => p.setMap(null))
  }, [map, markers, lines])

  return (
    <>
      {markers.map((m: MapMarker) => (
        <AdvancedMarker
          key={m.id}
          position={{ lat: m.lat, lng: m.lng }}
          title={m.label}
          onClick={() => onMarkerClick?.(m.id)}
        >
          <button
            type="button"
            aria-label={m.label ?? m.id}
            data-testid="map-marker"
            style={markerStyle(m, m.id === selectedId, COLOR_PRIMARY)}
          >
            {m.count ? String(m.count) : null}
          </button>
        </AdvancedMarker>
      ))}
    </>
  )
}

export default function GoogleMapView({
  markers,
  lines = [],
  selectedId,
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
            onMarkerClick={onMarkerClick}
          />
        </Map>
      </APIProvider>
    </div>
  )
}
