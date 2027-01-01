import { useCallback, useMemo } from 'react'
import { useSearchParams } from 'react-router'
import type { PlaceFilters } from '@/api/places'
import { PLACE_CATEGORIES } from '../placeMeta'

export const PLACE_STATUSES = ['all', 'visited', 'wished'] as const
export type PlaceStatus = (typeof PLACE_STATUSES)[number]

type Key = 'status' | 'category' | 'area' | 'q' | 'place' | 'view' | 'add' | 'visit'
export type PlaceParamsPatch = Partial<Record<Key, string | undefined>>

/**
 * 장소 목록의 조건과 고른 장소는 모두 주소에 둔다. 새로 고치거나 상세에서 돌아와도 그대로이다.
 * `place`는 두 칸 화면에서 연 장소, `view=map`은 좁은 화면에서 지도를 보는 상태이다.
 */
export function usePlaceParams() {
  const [sp, setSp] = useSearchParams()
  const status: PlaceStatus = PLACE_STATUSES.find((s) => s === sp.get('status')) ?? 'all'
  const category = PLACE_CATEGORIES.find((c) => c === sp.get('category'))
  const area = sp.get('area') || undefined
  const q = sp.get('q') || undefined

  const set = useCallback(
    (patch: PlaceParamsPatch) =>
      setSp(
        (cur) => {
          const next = new URLSearchParams(cur)
          for (const [key, value] of Object.entries(patch))
            if (value) next.set(key, value)
            else next.delete(key)
          return next
        },
        { replace: true },
      ),
    [setSp],
  )

  const filters = useMemo<PlaceFilters>(
    () => ({ status: status === 'all' ? undefined : status, category, area, q }),
    [status, category, area, q],
  )
  return {
    status,
    category,
    area,
    q,
    filters,
    filtered: status !== 'all' || !!category || !!area || !!q,
    place: sp.get('place') || undefined,
    map: sp.get('view') === 'map',
    add: sp.get('add') === '1',
    set,
  }
}

export type PlaceParams = ReturnType<typeof usePlaceParams>
