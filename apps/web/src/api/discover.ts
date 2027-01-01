import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api, unwrap } from './client'
import { qk } from './keys'
import type { Coordinates, NearbyRequest } from './types'

/**
 * 추천의 조회와 저장. 첫 화면에 들어가지 않도록 `hooks.ts`에서 다시 내보내지 않는다.
 * 화면은 `@/api/discover`에서 직접 가져온다.
 */

const round = (n: number) => Math.round(n * 1000) / 1000

/** 서버에는 소수점 셋째 자리(약 100m)까지만 보낸다 */
export const roundCoordinates = ({ lat, lng }: Coordinates): Coordinates => ({
  lat: round(lat),
  lng: round(lng),
})

/**
 * 지금 주변의 추천. 좌표가 조회 키에 남지 않고 Google 자료를 캐시에 두지 않도록 조회가 아니라 요청으로 보낸다.
 * 위치 버튼이나 조건을 누를 때 `mutate`를 부르고 결과는 `data`에서 읽는다.
 */
export function useNearby() {
  return useMutation({
    gcTime: 0,
    mutationFn: (body: NearbyRequest) =>
      unwrap(
        api.POST('/api/v1/discover/nearby', {
          body: { ...body, location: roundCoordinates(body.location) },
        }),
      ),
  })
}

/** 이번 주말. 0은 당일, 1은 1박이다 */
export function useWeekend(nights: 0 | 1 = 0, enabled = true) {
  return useQuery({
    queryKey: qk.weekend(nights),
    enabled,
    queryFn: () => unwrap(api.GET('/api/v1/discover/weekend', { params: { query: { nights } } })),
  })
}

/** 다시 갈 곳 */
export function useRevisits(limit = 20, enabled = true) {
  return useInfiniteQuery({
    queryKey: qk.revisits(limit),
    enabled,
    initialPageParam: undefined as string | undefined,
    queryFn: ({ pageParam }) =>
      unwrap(
        api.GET('/api/v1/discover/revisit', { params: { query: { cursor: pageParam, limit } } }),
      ),
    getNextPageParam: (last) => last.nextCursor ?? undefined,
  })
}

/** 14일 동안 내 추천에서 뺀다. 보내는 값은 추천 번호가 아니라 장소 번호이며 취소하는 요청은 없다 */
export function useDismiss() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (placeId: string) =>
      unwrap(
        api.POST('/api/v1/discover/recommendations/{id}/dismiss', {
          params: { path: { id: placeId } },
        }),
      ),
    onSuccess: () => qc.invalidateQueries({ queryKey: qk.discover }),
  })
}
