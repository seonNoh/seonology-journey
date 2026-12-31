import type { PlanCard, Trip } from '@/api/types'
import { todayIn } from '@/lib/format'

const DAY_MS = 86_400_000

/** 두 날짜(`YYYY-MM-DD`)의 차이 */
export function daysBetween(from: string, to: string): number {
  return Math.round((Date.parse(`${to}T00:00:00Z`) - Date.parse(`${from}T00:00:00Z`)) / DAY_MS)
}

export interface UpcomingTrip {
  trip: Trip
  /** 여행지 날짜로 센 출발까지 남은 날. 1 이상이다 */
  daysLeft: number
}

/** 여행 중인 여행과 아직 떠나지 않은 여행을 나눈다. 날짜는 여행지의 오늘로 센다 */
export function splitTrips(
  trips: Trip[],
  now: Date,
): { current: Trip[]; upcoming: UpcomingTrip[] } {
  const current: Trip[] = []
  const upcoming: UpcomingTrip[] = []
  for (const trip of trips) {
    const today = todayIn(trip.timezone, now)
    if (trip.status === 'completed' || trip.end_date < today) continue
    if (trip.start_date <= today) current.push(trip)
    else upcoming.push({ trip, daysLeft: daysBetween(today, trip.start_date) })
  }
  current.sort((a, b) => a.start_date.localeCompare(b.start_date))
  upcoming.sort((a, b) => a.trip.start_date.localeCompare(b.trip.start_date))
  return { current, upcoming }
}

/** 카드의 시작 날짜(카드 시간대) */
export const cardDate = (card: PlanCard) => todayIn(card.timezone, new Date(card.start_at!))

/**
 * 아직 시작하지 않은 가장 이른 일정. 시각이 없는 카드와 후보, 끝났거나 건너뛴 카드는 빼고,
 * 종일 일정은 그날이 끝날 때까지 남긴다.
 */
export function nextCard(cards: PlanCard[], now: Date): PlanCard | undefined {
  return cards
    .filter((c) => {
      if (!c.start_at || (c.status !== 'planned' && c.status !== 'confirmed')) return false
      return c.all_day
        ? cardDate(c) >= todayIn(c.timezone, now)
        : Date.parse(c.start_at) > now.getTime()
    })
    .sort((a, b) => Date.parse(a.start_at!) - Date.parse(b.start_at!))[0]
}
