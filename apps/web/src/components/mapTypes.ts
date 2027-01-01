import type { CSSProperties } from 'react'
import type { LngLat } from '@/lib/polyline'

/**
 * 좌표가 있는 카드가 하나도 없을 때 지도가 보여 줄 기본 위치다.
 * 北海道札幌市中央区南六条西十三丁目4番32号 (국토지리원 주소 검색 결과)
 */
export const DEFAULT_MAP_CENTER = { lat: 43.051487, lng: 141.338181 } as const
export const DEFAULT_MAP_ZOOM = 14

export interface MapMarker {
  id: string
  lng: number
  lat: number
  color: string
  label?: string
  /** 도시 묶음 마커에 표시할 개수 */
  count?: number
  ring?: boolean
  /** 핀 안에 보일 짧은 글자(평점 등). 있으면 점 대신 알약 모양으로 그린다 */
  text?: string
}

export interface MapLine {
  id: string
  coords: LngLat[]
}

export interface MapProps {
  markers: MapMarker[]
  lines?: MapLine[]
  selectedId?: string | null
  /** 목록에서 가리킨 마커. 키우기만 하고 지도는 옮기지 않는다. `markers`에 섞으면 전체 범위로 되돌아간다 */
  hoverId?: string | null
  /** 이 마커가 가운데에 오도록 지도를 옮긴다. 값이 바뀔 때만 옮긴다 */
  focusId?: string
  onMarkerClick?: (id: string) => void
  className?: string
  ariaLabel: string
  fallbackText: string
}

/** 경로가 없을 때의 값. 그릴 때마다 새 배열을 만들면 지도가 전체 범위로 되돌아간다 */
export const NO_LINES: MapLine[] = []

/** 마커에 적을 글자 */
export const markerText = (m: MapMarker): string | null =>
  m.text ?? (m.count ? String(m.count) : null)

/** 마커 겉모양: 지름 12px 점(묶음 28px, 글자가 있으면 높이 28px 알약), 가리키면 1.25배, 흰 외곽 3px, 선택 시 파란 고리(설계서 8.5 근거 유지) */
export function markerStyle(
  m: MapMarker,
  selected: boolean,
  primary: string,
  hovered = false,
): CSSProperties {
  const large = markerText(m) !== null
  const size = large ? 28 : 12
  const ring = large ? 2 : 3
  return {
    ...(m.text === undefined
      ? { width: size, padding: 0 }
      : { minWidth: size, padding: '0 8px', whiteSpace: 'nowrap' }),
    height: size,
    borderRadius: 9999,
    background: m.color,
    border: 0,
    cursor: 'pointer',
    color: 'var(--color-brand-on)',
    font: '500 12px/1 var(--font-sans)',
    display: 'flex',
    alignItems: 'center',
    justifyContent: 'center',
    boxShadow: `0 0 0 ${ring}px #fff${selected ? `, 0 0 0 ${large ? 4 : 5}px ${primary}` : ''}`,
    ...(hovered ? { scale: '1.25', zIndex: 1 } : {}),
  }
}
