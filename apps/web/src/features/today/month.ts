import type { Trip } from '@/api/types'
import { daysBetween } from './model'

const iso = (ms: number) => new Date(ms).toISOString().slice(0, 10)
const addDays = (date: string, n: number) => iso(Date.parse(`${date}T00:00:00Z`) + n * 86_400_000)

/** 주소의 `month`. `YYYY-MM`이 아니면 null */
export function parseMonth(value: string | null): string | null {
  return value && /^(19|20)\d{2}-(0[1-9]|1[0-2])$/.test(value) ? value : null
}

export function shiftMonth(month: string, by: number): string {
  const [y, m] = month.split('-').map(Number)
  return iso(Date.UTC(y, m - 1 + by, 1)).slice(0, 7)
}

/** 그 달이 들어가는 주. 일요일부터 시작하고 앞뒤 달의 날짜로 채운다 */
export function monthWeeks(month: string): string[][] {
  const first = `${month}-01`
  const start = addDays(first, -new Date(`${first}T00:00:00Z`).getUTCDay())
  const next = `${shiftMonth(month, 1)}-01`
  const weeks: string[][] = []
  for (let d = start; d < next; d = addDays(d, 7))
    weeks.push(Array.from({ length: 7 }, (_, i) => addDays(d, i)))
  return weeks
}

/** 그 달에 하루라도 걸치는 여행을 출발일 순서로 */
export function tripsInMonth(trips: Trip[], month: string): Trip[] {
  const next = `${shiftMonth(month, 1)}-01`
  return trips
    .filter((t) => t.start_date < next && t.end_date >= `${month}-01`)
    .sort((a, b) => a.start_date.localeCompare(b.start_date) || a.id.localeCompare(b.id))
}

export interface WeekBar {
  trip: Trip
  /** 주 안의 칸 번호 0~6 */
  from: number
  to: number
  /** 겹치는 여행을 아래로 내린 줄 번호 */
  lane: number
  starts: boolean
  ends: boolean
  /** 윗줄에 같은 여행의 막대가 이미 있다 */
  repeated: boolean
}

/** 한 주에 그릴 여행 막대. `trips`는 출발일 순서여야 한다. `top`은 화면의 첫 주인지 */
export function weekBars(week: string[], trips: Trip[], top = false): WeekBar[] {
  const lanes: number[] = []
  const [first, last] = [week[0], week[6]]
  return trips
    .filter((t) => t.start_date <= last && t.end_date >= first)
    .map((trip) => {
      const starts = trip.start_date >= first
      const ends = trip.end_date <= last
      const from = starts ? daysBetween(first, trip.start_date) : 0
      const to = ends ? daysBetween(first, trip.end_date) : 6
      let lane = lanes.findIndex((end) => end < from)
      if (lane < 0) lane = lanes.length
      lanes[lane] = to
      return { trip, from, to, lane, starts, ends, repeated: !starts && !top }
    })
}
