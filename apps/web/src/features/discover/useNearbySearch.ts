import { useCallback, useRef, useState } from 'react'
import { roundCoordinates, useNearby } from '@/api/discover'
import type { Coordinates } from '@/api/types'
import { TRAVELS, type Mood, type Travel } from './model'

export type GeoError = 'denied' | 'unavailable' | 'unsupported'

interface Filter {
  travel: Travel
  mood: Mood | null
}

/** 현재 위치를 한 번만 읽는다. 계속 따라가지 않는다 */
function readPosition(): Promise<Coordinates> {
  return new Promise((resolve, reject: (e: GeoError) => void) => {
    if (!('geolocation' in navigator)) return reject('unsupported')
    navigator.geolocation.getCurrentPosition(
      ({ coords }) => resolve(roundCoordinates({ lat: coords.latitude, lng: coords.longitude })),
      (e) => reject(e.code === e.PERMISSION_DENIED ? 'denied' : 'unavailable'),
      { enableHighAccuracy: true, maximumAge: 60_000, timeout: 20_000 },
    )
  })
}

/**
 * 「지금 주변」의 조건과 결과. 위치는 버튼을 누를 때만 읽고, 조건을 바꾸면 그 위치로 다시 찾는다.
 * 반올림한 좌표만 이 화면의 메모리에 두며 주소, 조회 키, 저장소에는 넣지 않는다.
 */
export function useNearbySearch() {
  const { mutate, data, error, isPending } = useNearby()
  const [filter, setFilter] = useState<Filter>({ travel: TRAVELS[0], mood: null })
  const [locating, setLocating] = useState(false)
  const [geoError, setGeoError] = useState<GeoError | null>(null)
  // 위치를 기다리는 동안 바꾼 조건도 요청에 들어가도록 가장 최근 값을 따로 둔다
  const latest = useRef(filter)
  const position = useRef<Coordinates | null>(null)

  const search = useCallback(() => {
    if (!position.current) return
    const { travel, mood } = latest.current
    mutate({
      location: position.current,
      mode: travel.mode,
      max_minutes: travel.minutes,
      ...(mood ? { mood } : {}),
    })
  }, [mutate])

  const change = useCallback(
    (next: Partial<Filter>) => {
      latest.current = { ...latest.current, ...next }
      setFilter(latest.current)
      search()
    },
    [search],
  )

  const locate = useCallback(async () => {
    setLocating(true)
    try {
      position.current = await readPosition()
      setGeoError(null)
      search()
    } catch (e) {
      position.current = null
      setGeoError(e as GeoError)
    } finally {
      setLocating(false)
    }
  }, [search])

  return { filter, change, locate, search, locating, geoError, data, error, isPending }
}

export type NearbySearch = ReturnType<typeof useNearbySearch>
