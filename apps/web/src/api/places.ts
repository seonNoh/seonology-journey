import {
  keepPreviousData,
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
  type QueryClient,
  type QueryKey,
} from '@tanstack/react-query'
import { api, fetchAllPages, PAGE_LIMIT, unwrap, withIdempotencyKey } from './client'
import { qk, qkAll } from './keys'
import type {
  CountryCode,
  PlaceCategory,
  PlaceResolveRequest,
  PrivateZone,
  PrivateZoneCreateRequest,
  SavedPlace,
  SavedPlaceCreateRequest,
  SavedPlacePatchRequest,
  Visit,
  VisitBatchResult,
  VisitCreateRequest,
  VisitDishInput,
  VisitDishPatchRequest,
  VisitPatchRequest,
  VisitRatingRequest,
  VisitState,
  WishPlace,
  WishPlaceCreateRequest,
  WishPlacePatchRequest,
} from './types'

/**
 * 장소, 방문, 찜, 기록 제외 구역의 조회와 저장. 첫 화면에 들어가지 않도록 `hooks.ts`에서 다시 내보내지 않는다.
 * 화면은 `@/api/places`에서 직접 가져온다.
 */

const refresh = (qc: QueryClient, keys: readonly QueryKey[]) =>
  Promise.all(keys.map((queryKey) => qc.invalidateQueries({ queryKey })))

/** 장소를 모르면 모든 상세를 다시 읽는다 */
const detail = (placeId?: string | null): QueryKey =>
  placeId ? qk.place(placeId) : qkAll.placeDetails

/** 방문이 바뀌면 횟수와 별점, 다녀온 지역, 확인함, 추천이 함께 바뀐다 */
export const refreshVisits = (qc: QueryClient, placeId?: string | null) =>
  refresh(qc, [
    qkAll.placeLists,
    detail(placeId),
    qk.visits,
    qkAll.visitedAreas,
    qkAll.review,
    qk.discover,
  ])

/* ───────── 장소 ───────── */

export interface PlaceFilters {
  status?: 'visited' | 'wished' | 'all'
  category?: PlaceCategory
  /** 시·군·구 코드 */
  area?: string
  trip?: string
  q?: string
  /** `distance`는 좌표가 필요하다. 좌표가 조회 키와 주소에 남으므로 여기서는 받지 않는다 */
  sort?: 'recent' | 'stars' | 'visits' | 'name'
}

export function usePlaces(filters: PlaceFilters = {}, limit = 50, enabled = true) {
  return useInfiniteQuery({
    queryKey: qk.placeList(filters, limit),
    enabled,
    initialPageParam: undefined as string | undefined,
    queryFn: ({ pageParam }) =>
      unwrap(
        api.GET('/api/v1/places', { params: { query: { ...filters, cursor: pageParam, limit } } }),
      ),
    getNextPageParam: (last) => last.nextCursor ?? undefined,
    // 조건을 바꾸는 동안 이전 목록을 남긴다
    placeholderData: keepPreviousData,
  })
}

/** 상세는 읽을 때마다 Google 하루 한도를 쓰므로 바뀐 것이 없으면 5분 동안 다시 읽지 않는다 */
export function usePlace(id: string | undefined) {
  return useQuery({
    queryKey: qk.place(id ?? ''),
    enabled: !!id,
    queryFn: () => unwrap(api.GET('/api/v1/places/{id}', { params: { path: { id: id! } } })),
    staleTime: 5 * 60_000,
  })
}

/** 링크, 글, 이름, 전화번호로 후보를 찾는다 */
export function usePlaceResolve() {
  return useMutation({
    mutationFn: async (body: PlaceResolveRequest) =>
      (await unwrap(api.POST('/api/v1/places:resolve', { body }))).items,
  })
}

export function usePlaceMutations() {
  const qc = useQueryClient()
  const onSuccess = (place: SavedPlace) =>
    refresh(qc, [qkAll.placeLists, qk.place(place.id), qk.visits, qk.discover])
  return {
    create: useMutation({
      mutationFn: (body: SavedPlaceCreateRequest) => unwrap(api.POST('/api/v1/places', { body })),
      onSuccess,
    }),
    /** 메모와 별명의 버전은 `version`이 아니라 `profile_version`이다 */
    patch: useMutation({
      mutationFn: ({ id, body }: { id: string; body: SavedPlacePatchRequest }) =>
        unwrap(api.PATCH('/api/v1/places/{id}', { params: { path: { id } }, body })),
      onSuccess,
    }),
  }
}

/* ───────── 방문 ───────── */

export interface VisitFilters {
  state?: VisitState
  place?: string
  trip?: string
  /** 현지 날짜 `YYYY-MM-DD` */
  from?: string
  to?: string
}

export function useVisitList(filters: VisitFilters = {}, limit = 50, enabled = true) {
  return useInfiniteQuery({
    queryKey: qk.visitList(filters, limit),
    enabled,
    initialPageParam: undefined as string | undefined,
    queryFn: ({ pageParam }) =>
      unwrap(
        api.GET('/api/v1/visits', { params: { query: { ...filters, cursor: pageParam, limit } } }),
      ),
    getNextPageParam: (last) => last.nextCursor ?? undefined,
    placeholderData: keepPreviousData,
  })
}

/** `placeId`는 지금 연 장소이다. 없으면 열어 둔 모든 상세를 다시 읽는다 */
export function useVisitMutations(placeId?: string) {
  const qc = useQueryClient()
  const saved = async (visit: Visit) => {
    // 방문을 다른 장소로 옮기면 두 장소가 모두 바뀐다
    await refreshVisits(qc, placeId)
    if (placeId && visit.place_id && visit.place_id !== placeId)
      await refresh(qc, [qk.place(visit.place_id)])
  }
  const dishes = () => refresh(qc, [detail(placeId), qk.visits])
  return {
    /** 60분 안에 같은 장소의 방문이 있으면 서버가 합치므로 응답의 `id`가 보낸 값과 다를 수 있다 */
    create: useMutation({
      mutationFn: (body: VisitCreateRequest) => unwrap(api.POST('/api/v1/visits', { body })),
      onSuccess: saved,
    }),
    patch: useMutation({
      mutationFn: ({ id, body }: { id: string; body: VisitPatchRequest }) =>
        unwrap(api.PATCH('/api/v1/visits/{id}', { params: { path: { id } }, body })),
      onSuccess: saved,
    }),
    remove: useMutation({
      mutationFn: (id: string) =>
        unwrap(api.DELETE('/api/v1/visits/{id}', { params: { path: { id } } })),
      onSuccess: () => refreshVisits(qc, placeId),
    }),
    /** 내 평가를 통째로 바꾼다. 평가에는 버전이 없고 방문의 `version`이 올라간다 */
    rate: useMutation({
      mutationFn: ({ id, body }: { id: string; body: VisitRatingRequest }) =>
        unwrap(api.PUT('/api/v1/visits/{id}/rating', { params: { path: { id } }, body })),
      onSuccess: saved,
    }),
    addDish: useMutation({
      mutationFn: ({ id, body }: { id: string; body: VisitDishInput }) =>
        unwrap(api.POST('/api/v1/visits/{id}/dishes', { params: { path: { id } }, body })),
      onSuccess: dishes,
    }),
    patchDish: useMutation({
      mutationFn: ({ id, body }: { id: string; body: VisitDishPatchRequest }) =>
        unwrap(api.PATCH('/api/v1/dishes/{id}', { params: { path: { id } }, body })),
      onSuccess: dishes,
    }),
  }
}

/** 한 번에 보낼 수 있는 방문 수 */
export const VISIT_BATCH = 500

/** 지난 기록 한 묶음. 같은 묶음을 다시 보낼 때는 같은 `key`를 쓴다. 모두 보낸 뒤 `refreshVisits`를 부른다 */
export const importVisits = (
  visits: VisitCreateRequest[],
  key: string,
): Promise<VisitBatchResult> =>
  unwrap(api.POST('/api/v1/visits:batch', { ...withIdempotencyKey(key), body: { visits } }))

/* ───────── 찜 ───────── */

export function useWishes(filters: { trip?: string; archived?: boolean } = {}, enabled = true) {
  return useQuery({
    queryKey: qk.wishList(filters),
    enabled,
    queryFn: () =>
      fetchAllPages<WishPlace>((cursor) =>
        unwrap(
          api.GET('/api/v1/wishes', {
            params: { query: { ...filters, cursor, limit: PAGE_LIMIT } },
          }),
        ),
      ),
  })
}

export function useWishMutations() {
  const qc = useQueryClient()
  const changed = (placeId: string) =>
    refresh(qc, [qkAll.placeLists, qk.place(placeId), qk.wishes, qk.discover])
  return {
    create: useMutation({
      mutationFn: (body: WishPlaceCreateRequest) => unwrap(api.POST('/api/v1/wishes', { body })),
      onSuccess: (wish) => changed(wish.place_id),
    }),
    /** 상대가 찜한 곳에는 `liked`로 표시한다 */
    patch: useMutation({
      mutationFn: ({ id, body }: { id: string; body: WishPlacePatchRequest }) =>
        unwrap(api.PATCH('/api/v1/wishes/{id}', { params: { path: { id } }, body })),
      onSuccess: (wish) => changed(wish.place_id),
    }),
    remove: useMutation({
      mutationFn: ({ id }: Pick<WishPlace, 'id' | 'place_id'>) =>
        unwrap(api.DELETE('/api/v1/wishes/{id}', { params: { path: { id } } })),
      onSuccess: (_d, wish) => changed(wish.place_id),
    }),
  }
}

/* ───────── 기록 제외 구역 ───────── */

/** 내 구역만 온다. 상대의 구역은 볼 수 없다 */
export function usePrivateZones(enabled = true) {
  return useQuery({
    queryKey: qk.privateZones,
    enabled,
    queryFn: async (): Promise<PrivateZone[]> =>
      (await unwrap(api.GET('/api/v1/private-zones'))).items,
  })
}

export function usePrivateZoneMutations() {
  const qc = useQueryClient()
  const onSuccess = () => refresh(qc, [qk.privateZones])
  return {
    create: useMutation({
      mutationFn: (body: PrivateZoneCreateRequest) =>
        unwrap(api.POST('/api/v1/private-zones', { body })),
      onSuccess,
    }),
    remove: useMutation({
      mutationFn: (id: string) =>
        unwrap(api.DELETE('/api/v1/private-zones/{id}', { params: { path: { id } } })),
      onSuccess,
    }),
  }
}

/* ───────── 다녀온 시·군·구 ───────── */

/** 경계 파일은 응답의 `boundaries_url` 대신 같은 출처의 `/areas/`에서 읽는다 */
export function useVisitedAreas(country: CountryCode) {
  return useQuery({
    queryKey: qk.visitedAreas(country),
    queryFn: () => unwrap(api.GET('/api/v1/areas/visited', { params: { query: { country } } })),
  })
}
