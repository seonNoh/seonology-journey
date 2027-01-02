import { useEffect, useRef } from 'react'
import { COLOR_PRIMARY } from '@/lib/cardMeta'
import { MarkerContent } from './MarkerContent'
import {
  DEFAULT_MAP_CENTER,
  DEFAULT_MAP_ZOOM,
  markerStyle,
  NO_LINES,
  type MapProps,
  type MapTarget,
  type MapView,
} from './mapTypes'

/** 시험에서 지도를 움직인 것처럼 `onViewChange`를 부르게 하는 이벤트. `detail`은 `MapView`이다 */
export const MOCK_VIEW_EVENT = 'mock-map:view'
/** 마커를 모두 담은 화면의 배율. 실제 배율을 계산하지 않는다 */
const FIT_ZOOM = 10
/** Google 지도처럼 마커가 모여 있어도 이 배율보다 더 확대하지 않는다 */
const MAX_FIT_ZOOM = 15

/** 가로세로 512픽셀 지도의 범위. 배율 0은 지구 한 바퀴가 256픽셀이다 */
function viewAt({ lat, lng, zoom }: MapTarget): MapView {
  const half = 360 / 2 ** zoom
  return {
    west: Math.max(-180, lng - half),
    east: Math.min(180, lng + half),
    south: Math.max(-85, lat - half / 2),
    north: Math.min(85, lat + half / 2),
    zoom,
  }
}

/**
 * 시험용 지도(`VITE_MAP_PROVIDER=mock`). 키 없이 e2e를 돌리기 위해 마커와 경로를 평면 좌표로만 그린다.
 * 운영 빌드에는 쓰이지 않는다.
 */
export default function MockMap({
  markers,
  lines = NO_LINES,
  selectedId,
  hoverId,
  focusId,
  target,
  keepView = false,
  onViewChange,
  onMarkerClick,
  className = '',
  ariaLabel,
}: MapProps) {
  const pts = [
    ...markers.map((m) => [m.lng, m.lat] as const),
    ...lines.flatMap((l) => l.coords.map((c) => [c[0], c[1]] as const)),
  ]
  const minX = Math.min(...pts.map((p) => p[0]))
  const maxX = Math.max(...pts.map((p) => p[0]))
  const minY = Math.min(...pts.map((p) => p[1]))
  const maxY = Math.max(...pts.map((p) => p[1]))
  const sx = (x: number) => (maxX === minX ? 50 : 8 + ((x - minX) / (maxX - minX)) * 84)
  const sy = (y: number) => (maxY === minY ? 50 : 92 - ((y - minY) / (maxY - minY)) * 84)

  const root = useRef<HTMLDivElement>(null)
  const view = useRef(onViewChange)
  useEffect(() => {
    view.current = onViewChange
  })
  const fitted = useRef(false)
  useEffect(() => {
    if (keepView && fitted.current) return
    if (markers.length === 0) {
      if (!keepView) view.current?.(viewAt({ ...DEFAULT_MAP_CENTER, zoom: DEFAULT_MAP_ZOOM }))
      return
    }
    fitted.current = true
    const lngs = markers.map((m) => m.lng)
    const lats = markers.map((m) => m.lat)
    const [west, east] = [Math.min(...lngs), Math.max(...lngs)]
    const [south, north] = [Math.min(...lats), Math.max(...lats)]
    const least = viewAt({
      lat: (south + north) / 2,
      lng: (west + east) / 2,
      zoom: MAX_FIT_ZOOM,
    })
    view.current?.({
      west: Math.min(west, least.west),
      east: Math.max(east, least.east),
      south: Math.min(south, least.south),
      north: Math.max(north, least.north),
      zoom: FIT_ZOOM,
    })
  }, [markers, keepView])
  useEffect(() => {
    if (target) view.current?.(viewAt(target))
  }, [target])
  useEffect(() => {
    const el = root.current
    const onMove = (e: Event) => view.current?.((e as CustomEvent<MapView>).detail)
    el?.addEventListener(MOCK_VIEW_EVENT, onMove)
    return () => el?.removeEventListener(MOCK_VIEW_EVENT, onMove)
  }, [])

  return (
    <div
      ref={root}
      role="region"
      aria-label={ariaLabel}
      data-testid="map"
      data-provider="mock"
      data-ready="true"
      data-marker-count={markers.length}
      data-line-count={lines.length}
      data-focus-id={focusId}
      data-hover-id={hoverId ?? undefined}
      className={`relative overflow-hidden bg-bg-weak ${className}`}
    >
      <svg
        className="absolute inset-0 h-full w-full"
        viewBox="0 0 100 100"
        preserveAspectRatio="none"
        aria-hidden
      >
        {lines.map((l) => (
          <polyline
            key={l.id}
            points={l.coords.map(([x, y]) => `${sx(x)},${sy(y)}`).join(' ')}
            fill="none"
            strokeWidth="0.6"
            vectorEffect="non-scaling-stroke"
            style={{ stroke: COLOR_PRIMARY, strokeWidth: 3 }}
          />
        ))}
      </svg>
      {markers.map((m) => (
        <button
          key={m.id}
          type="button"
          aria-label={m.label ?? m.id}
          data-testid="map-marker"
          onClick={() => onMarkerClick?.(m.id)}
          className="absolute -translate-x-1/2 -translate-y-1/2"
          style={{
            ...markerStyle(m, m.id === selectedId, COLOR_PRIMARY, m.id === hoverId),
            position: 'absolute',
            // 옮길 화면이 없으므로 고른 마커를 키워 보인다
            ...(m.id === focusId ? { scale: '1.5', zIndex: 1 } : {}),
            left: `${sx(m.lng)}%`,
            top: `${sy(m.lat)}%`,
          }}
        >
          <MarkerContent marker={m} />
        </button>
      ))}
    </div>
  )
}
