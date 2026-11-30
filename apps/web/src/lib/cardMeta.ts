import type { CardCategory, PlanCard, TransitDetails } from '@/api/types'

export const CATEGORY_DOT_CLASS: Record<CardCategory, string> = {
  schedule: 'bg-cat-schedule',
  transit: 'bg-cat-transit',
  lodging: 'bg-cat-lodging',
  dining: 'bg-cat-dining',
  visit_candidate: 'bg-cat-visit',
  etc: 'bg-cat-etc',
}

/** 지도 마커용 색. 토큰 변수를 그대로 써서 라이트·다크 값을 따라간다. */
export const CATEGORY_HEX: Record<CardCategory, string> = {
  schedule: 'var(--color-cat-schedule)',
  transit: 'var(--color-cat-transit)',
  lodging: 'var(--color-cat-lodging)',
  dining: 'var(--color-cat-dining)',
  visit_candidate: 'var(--color-cat-visit)',
  etc: 'var(--color-cat-etc)',
}

export const COLOR_PRIMARY = 'var(--color-primary)'
/** 동행자 위치 마커 색(본문 글자색) */
export const COLOR_PARTNER = 'var(--color-gray-100)'

/**
 * var(--x) 를 지금 모드의 실제 색 값으로 바꾼다. 지도 선처럼 CSS 를 거치지 않고
 * 캔버스에 그리는 곳에서 쓴다.
 */
export function resolveColor(color: string): string {
  const m = /^var\((--[\w-]+)\)$/.exec(color)
  if (!m || typeof document === 'undefined') return color
  return getComputedStyle(document.documentElement).getPropertyValue(m[1]).trim() || color
}

/** 교통 상태가 ODPT에서 온 카드인지. 설계서 6.2: 지연 정보는 OdptRealtimeAdapter(일본)만 제공한다. */
export function isOdptCard(card: PlanCard): boolean {
  if (card.category !== 'transit') return false
  if ((card.external_provider ?? '').toLowerCase().includes('odpt')) return true
  const d = card.details as TransitDetails
  return card.country_code === 'JP' && !!d.delay_status
}

/** 설계서 6.7 카테고리별 기본 알람(분) */
export function defaultAlarmMinutes(category: CardCategory, mode?: string): number[] {
  switch (category) {
    case 'transit':
      return [mode === 'flight' ? 180 : 60]
    case 'lodging':
      return [60]
    case 'schedule':
    case 'dining':
      return [30]
    default:
      return []
  }
}

/** transit·lodging, 확정 일정은 일차가 필요하다(설계서 5.3, OpenAPI PlanCard) */
export function requiresDay(category: CardCategory, status: PlanCard['status']): boolean {
  return (
    category === 'transit' ||
    category === 'lodging' ||
    (category === 'schedule' && status === 'confirmed')
  )
}
