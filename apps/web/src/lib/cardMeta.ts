import type { CardCategory, PlanCard, TransitDetails } from '@/api/types'

export const CATEGORY_DOT_CLASS: Record<CardCategory, string> = {
  schedule: 'bg-cat-schedule',
  transit: 'bg-cat-transit',
  lodging: 'bg-cat-lodging',
  dining: 'bg-cat-dining',
  visit_candidate: 'bg-cat-visit',
  etc: 'bg-cat-etc',
}

/** 지도 마커용 색(토큰 값과 같다) */
export const CATEGORY_HEX: Record<CardCategory, string> = {
  schedule: '#0e4799',
  transit: '#592bca',
  lodging: '#085e22',
  dining: '#744701',
  visit_candidate: '#6c7c94',
  etc: '#a1a1a2',
}

export const COLOR_PRIMARY = '#0e4799'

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
