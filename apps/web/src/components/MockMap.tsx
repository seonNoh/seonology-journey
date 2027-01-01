import { COLOR_PRIMARY } from '@/lib/cardMeta'
import { markerStyle, markerText, NO_LINES, type MapProps } from './mapTypes'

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
  return (
    <div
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
          {markerText(m)}
        </button>
      ))}
    </div>
  )
}
