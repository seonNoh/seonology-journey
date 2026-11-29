import type { CardCategory, PlanCard, TripDay } from '@/api/types'
import { CATEGORIES } from '@/api/types'

/** `all`, `unassigned`, 또는 일차 id */
export type DaySelection = string

export function sortByOrder(cards: PlanCard[]): PlanCard[] {
  return [...cards].sort(
    (a, b) => a.sort_order - b.sort_order || (a.start_at ?? '').localeCompare(b.start_at ?? ''),
  )
}

export function filterCards(
  cards: PlanCard[],
  day: DaySelection,
  category: CardCategory | 'all',
): PlanCard[] {
  return cards.filter((c) => {
    if (category !== 'all' && c.category !== category) return false
    if (day === 'all') return true
    if (day === 'unassigned') return !c.day_id
    return c.day_id === day
  })
}

export function groupByCategory(
  cards: PlanCard[],
): { category: CardCategory; cards: PlanCard[] }[] {
  return CATEGORIES.map((category) => ({
    category,
    cards: sortByOrder(cards.filter((c) => c.category === category)),
  })).filter((g) => g.cards.length > 0)
}

/** 시간축: 시작 시각 오름차순, 시각이 없는 카드는 정렬 순서로 뒤에 둔다 */
export function timelineOrder(cards: PlanCard[]): PlanCard[] {
  const timed = cards
    .filter((c) => c.start_at)
    .sort((a, b) => a.start_at!.localeCompare(b.start_at!) || a.sort_order - b.sort_order)
  const untimed = sortByOrder(cards.filter((c) => !c.start_at))
  return [...timed, ...untimed]
}

export interface DayGroup {
  key: string
  day: TripDay | null
  cards: PlanCard[]
}

/** 전체 보기에서 일차별로 묶고 미배정은 마지막 */
export function groupByDay(cards: PlanCard[], days: TripDay[]): DayGroup[] {
  const groups: DayGroup[] = days
    .map((day) => ({
      key: day.id,
      day,
      cards: timelineOrder(cards.filter((c) => c.day_id === day.id)),
    }))
    .filter((g) => g.cards.length > 0)
  const rest = cards.filter((c) => !c.day_id || !days.some((d) => d.id === c.day_id))
  if (rest.length > 0) groups.push({ key: 'unassigned', day: null, cards: timelineOrder(rest) })
  return groups
}

export function countByDay(cards: PlanCard[]): Map<string, number> {
  const m = new Map<string, number>()
  for (const c of cards) {
    const k = c.day_id ?? 'unassigned'
    m.set(k, (m.get(k) ?? 0) + 1)
  }
  return m
}

/** 일차로 끌어 놓을 때 만들 정렬 값: 그 일차의 마지막 카드 뒤 */
export function nextSortOrder(cards: PlanCard[], dayId: string | null): number {
  const same = cards.filter((c) => (c.day_id ?? null) === dayId)
  return same.length === 0 ? 1000 : Math.max(...same.map((c) => c.sort_order)) + 1000
}
