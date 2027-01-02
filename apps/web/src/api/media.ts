import {
  keepPreviousData,
  queryOptions,
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
  type QueryClient,
  type QueryKey,
} from '@tanstack/react-query'
import { api, fetchAllPages, PAGE_LIMIT, unwrap } from './client'
import { qk, qkAll } from './keys'
import { COVER_FILTERS, patchCachedMedia, refreshMedia } from './mediaCache'
import type { BatchResult, MediaBatchRequest, MediaItem, MediaUpdatedData, Scene } from './types'

export interface MediaFilters {
  tripId?: string
  dayId?: string
  cardId?: string
  mediaType?: 'photo' | 'video' | 'voucher'
  place?: string
  aiTag?: string
  scene?: Scene
  /** 문장 검색. 동영상은 맞은 장면의 시각(`match_ms`)이 함께 온다 */
  q?: string
  collapseBursts?: boolean
  favorite?: boolean
  /** 앨범의 사진만 앨범 순서로 */
  albumId?: string
  visitId?: string
  /** 촬영지 날짜 `YYYY-MM-DD`. 양 끝을 포함한다 */
  from?: string
  to?: string
  /** 휴지통의 사진만 */
  deleted?: boolean
  /** 휴대폰이 재생본을 만들어야 하는 동영상만 */
  needs_playback?: boolean
}

/** 날짜별 사진 수의 조건. 문장 검색은 날짜순이 아니므로 쓸 수 없다 */
export type MediaDateFilters = Omit<MediaFilters, 'q'>

/** 바뀐 사진은 동기화가 캐시에 반영하므로 화면을 오갈 때마다 다시 읽지 않는다 */
const SYNCED_STALE_MS = 5 * 60_000
/** 지도를 움직일 때마다 조회가 쌓이므로 짧게 둔다 */
const MAP_GC_MS = 60_000
/** `/media:batch` 한 번에 보낼 수 있는 사진 수 */
export const BATCH_LIMIT = 500

const fetchMediaPage = (filters: MediaFilters, cursor: string | undefined, limit: number) =>
  unwrap(api.GET('/api/v1/media', { params: { query: { ...filters, cursor, limit } } }))

/* ───────── 조회 ───────── */

export function useMediaInfinite(filters: MediaFilters, pageSize = 48, enabled = true) {
  // 서버는 100을 넘는 limit에 400을 돌려준다
  const limit = Math.min(pageSize, PAGE_LIMIT)
  return useInfiniteQuery({
    queryKey: qk.mediaList(filters, limit),
    enabled,
    initialPageParam: undefined as string | undefined,
    queryFn: ({ pageParam }) => fetchMediaPage(filters, pageParam, limit),
    getNextPageParam: (last) => last.nextCursor ?? undefined,
  })
}

/** 날짜별 사진 수. 최근 날짜부터 전부 온다. 격자의 높이와 빠른 스크롤 막대를 이 값으로 정한다 */
export function useMediaDates(filters: MediaDateFilters, enabled = true) {
  return useQuery({
    queryKey: qk.mediaDates(filters),
    enabled,
    staleTime: SYNCED_STALE_MS,
    queryFn: async () =>
      (await unwrap(api.GET('/api/v1/media/dates', { params: { query: filters } }))).items,
  })
}

/**
 * 날짜 범위의 사진 전부. 격자가 보이는 날짜만 `useQueries({ queries: days.map((d) => mediaRangeOptions({ ...filters, from: d, to: d })) })`로 읽는다.
 */
export const mediaRangeOptions = (filters: MediaDateFilters & { from: string; to: string }) =>
  queryOptions({
    queryKey: qk.mediaRange(filters),
    staleTime: SYNCED_STALE_MS,
    queryFn: () =>
      fetchAllPages<MediaItem>((cursor) => fetchMediaPage(filters, cursor, PAGE_LIMIT)),
  })

/** 한 장의 상세. 원본 주소는 15분만 유효하므로 내려받기는 파일마다 직전에 부른다 */
export const fetchMediaDetail = (mediaId: string, signal?: AbortSignal) =>
  unwrap(api.GET('/api/v1/media/{mediaId}', { params: { path: { mediaId } }, signal }))

export function useMediaDetail(mediaId: string | undefined) {
  return useQuery({
    queryKey: qk.mediaDetail(mediaId ?? ''),
    enabled: !!mediaId,
    queryFn: ({ signal }) => fetchMediaDetail(mediaId!, signal),
  })
}

export interface MediaMapQuery {
  /** 화면 범위 */
  west: number
  south: number
  east: number
  north: number
  zoom: number
  tripId?: string
  from?: string
  to?: string
}

/** 화면 범위의 사진 묶음. 지도를 움직이는 동안 이전 묶음을 남긴다 */
export function useMediaMap(view: MediaMapQuery | null) {
  const query = view && {
    bbox: [view.west, view.south, view.east, view.north].map((v) => v.toFixed(5)).join(','),
    zoom: Math.round(view.zoom),
    trip: view.tripId,
    from: view.from,
    to: view.to,
  }
  return useQuery({
    queryKey: qk.mediaMap(query ?? {}),
    enabled: !!query,
    gcTime: MAP_GC_MS,
    placeholderData: keepPreviousData,
    queryFn: async () =>
      (await unwrap(api.GET('/api/v1/media/map', { params: { query: query! } }))).items,
  })
}

/** 정리할 사진의 묶음 */
export function useMediaCleanup(tripId?: string) {
  return useInfiniteQuery({
    queryKey: qk.mediaCleanup(tripId),
    initialPageParam: undefined as string | undefined,
    queryFn: ({ pageParam }) =>
      unwrap(
        api.GET('/api/v1/media/cleanup', {
          params: { query: { trip: tripId, cursor: pageParam, limit: PAGE_LIMIT } },
        }),
      ),
    getNextPageParam: (last) => last.nextCursor ?? undefined,
  })
}

/* ───────── 저장 ───────── */

/** 500장씩 나눠 차례로 보내고 결과를 합친다. 버전이 다르거나 없는 사진은 오류가 아니라 결과로 온다 */
export async function batchMedia(body: MediaBatchRequest): Promise<BatchResult> {
  const total: BatchResult = { succeeded: [], conflicts: [], missing: [] }
  for (let i = 0; i < body.items.length; i += BATCH_LIMIT) {
    const part = await unwrap(
      api.POST('/api/v1/media:batch', {
        body: { ...body, items: body.items.slice(i, i + BATCH_LIMIT) },
      }),
    )
    total.succeeded.push(...part.succeeded)
    total.conflicts.push(...part.conflicts)
    total.missing.push(...part.missing)
  }
  return total
}

export function useMediaMutations() {
  const qc = useQueryClient()
  return {
    patch: useMutation({
      mutationFn: ({
        id,
        body,
      }: {
        id: string
        body: {
          version: number
          is_favorite?: boolean
          card_id?: string | null
          day_id?: string | null
        }
      }) =>
        unwrap(api.PATCH('/api/v1/media/{mediaId}', { params: { path: { mediaId: id } }, body })),
      onSuccess: (item) => refreshMedia(qc, new Map([[item.id, item]])),
    }),
    /** 30일 휴지통으로 옮긴다. 되돌리기는 `batch`의 `restore`이다 */
    remove: useMutation({
      mutationFn: (id: string) =>
        unwrap(api.DELETE('/api/v1/media/{mediaId}', { params: { path: { mediaId: id } } })),
      onSuccess: (_d, id) => refreshMedia(qc, new Map([[id, null]])),
    }),
    batch: useMutation({
      mutationFn: batchMedia,
      // 나눠 보내다 실패해도 앞의 묶음은 저장되었으므로 실패한 때에도 다시 읽는다
      onSettled: (result, _error, { action }) => {
        if (action === 'trash' && result)
          return refreshMedia(qc, new Map(result.succeeded.map((id) => [id, null])))
        const keys: QueryKey[] = [qk.media, qk.albums, qkAll.vouchers, qkAll.highlights]
        if (action === 'set_visit') keys.push(qk.visits, qkAll.placeDetails)
        return Promise.all(keys.map((queryKey) => qc.invalidateQueries({ queryKey })))
      },
    }),
  }
}

export function applyMediaUpdated(qc: QueryClient, data: MediaUpdatedData) {
  patchCachedMedia(qc, data.media_id, (m) => ({
    ...m,
    card_id: data.card_id,
    thumb_sm_url: data.thumb_sm_url ?? m.thumb_sm_url,
    ai_status: data.ai_status,
    ai_tags: data.ai_tags,
    burst_group_id: data.burst_group_id ?? undefined,
  }))
}

/* ───────── 여행과 카드 ───────── */

export function useCardVouchers(tripId: string | undefined, cardId: string | undefined) {
  return useQuery({
    queryKey: qk.vouchers(tripId ?? '', cardId ?? ''),
    enabled: !!tripId && !!cardId,
    queryFn: async () => {
      const page = await unwrap(
        api.GET('/api/v1/media', {
          params: { query: { tripId, cardId, mediaType: 'voucher', limit: PAGE_LIMIT } },
        }),
      )
      return page.items
    },
  })
}

export function useHighlights(tripId: string | undefined) {
  return useQuery({
    queryKey: qk.highlights(tripId ?? ''),
    enabled: !!tripId,
    queryFn: () =>
      unwrap(
        api.GET('/api/v1/trips/{tripId}/media/highlights', {
          params: { path: { tripId: tripId! } },
        }),
      ),
  })
}

/** 홈 카드의 대표 사진: 여정마다 `cover_media_id`와 같은 사진, 없으면 가장 앞의 사진 */
export function useTripCovers() {
  return useQuery({
    queryKey: qk.tripCovers,
    queryFn: async () => (await fetchMediaPage(COVER_FILTERS, undefined, PAGE_LIMIT)).items,
  })
}
