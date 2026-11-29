import { useMatch } from 'react-router'
import { useEffect } from 'react'
import { useTrips } from '@/api/hooks'

const LAST_TRIP_KEY = 'journey:last-trip'

function readLast(): string | null {
  try {
    return localStorage.getItem(LAST_TRIP_KEY)
  } catch {
    return null
  }
}

/**
 * 하단 내비게이션과 즉시 촬영 버튼이 가리키는 여정.
 * 경로의 여정 → 마지막으로 연 여정 → 진행 중 여정 → 계획 중 여정 → 가장 앞의 여정 순이다.
 */
export function useActiveTripId(): string | undefined {
  const match = useMatch('/trips/:tripId/*')
  const fromPath = match?.params.tripId
  const trips = useTrips()

  useEffect(() => {
    if (!fromPath) return
    try {
      localStorage.setItem(LAST_TRIP_KEY, fromPath)
    } catch {
      /* 편의 기능이므로 무시 */
    }
  }, [fromPath])

  if (fromPath) return fromPath
  const list = trips.data ?? []
  const last = readLast()
  if (last && list.some((t) => t.id === last)) return last
  return (
    list.find((t) => t.status === 'ongoing') ??
    list.find((t) => t.status === 'planning') ??
    list[0]
  )?.id
}
