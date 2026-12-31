import {
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
  type QueryClient,
} from '@tanstack/react-query'
import { api, PAGE_LIMIT, unwrap } from './client'
import { qk, qkAll } from './keys'
import type { MediaItem, MediaUpdatedData, Scene } from './types'

export interface MediaFilters {
  tripId?: string
  dayId?: string
  cardId?: string
  mediaType?: 'photo' | 'video' | 'voucher'
  place?: string
  aiTag?: string
  scene?: Scene
  q?: string
  collapseBursts?: boolean
  favorite?: boolean
}

export function useMediaInfinite(filters: MediaFilters, pageSize = 48) {
  // 서버는 100을 넘는 limit에 400을 돌려준다
  const limit = Math.min(pageSize, PAGE_LIMIT)
  return useInfiniteQuery({
    queryKey: qk.mediaList(filters, limit),
    initialPageParam: undefined as string | undefined,
    queryFn: ({ pageParam }) =>
      unwrap(
        api.GET('/api/v1/media', { params: { query: { ...filters, cursor: pageParam, limit } } }),
      ),
    getNextPageParam: (last) => last.nextCursor ?? undefined,
  })
}

export function useMediaMutations() {
  const qc = useQueryClient()
  const invalidate = () =>
    Promise.all(
      [qk.media, qkAll.vouchers, qkAll.highlights].map((queryKey) =>
        qc.invalidateQueries({ queryKey }),
      ),
    )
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
      onSuccess: invalidate,
    }),
    remove: useMutation({
      mutationFn: (id: string) =>
        unwrap(api.DELETE('/api/v1/media/{mediaId}', { params: { path: { mediaId: id } } })),
      onSuccess: invalidate,
    }),
  }
}

export function applyMediaUpdated(qc: QueryClient, data: MediaUpdatedData) {
  qc.setQueriesData<{
    pages: { items: MediaItem[]; nextCursor: string | null }[]
    pageParams: unknown[]
  }>({ queryKey: qk.media }, (old) => {
    // 대표 사진(`qk.tripCovers`)은 쪽으로 나뉘지 않은 배열이다
    if (!old?.pages) return old
    return {
      ...old,
      pages: old.pages.map((p) => ({
        ...p,
        items: p.items.map((m) =>
          m.id === data.media_id
            ? {
                ...m,
                card_id: data.card_id,
                thumb_sm_url: data.thumb_sm_url ?? m.thumb_sm_url,
                ai_status: data.ai_status,
                ai_tags: data.ai_tags,
                burst_group_id: data.burst_group_id ?? undefined,
              }
            : m,
        ),
      })),
    }
  })
}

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
    queryFn: async () => {
      const page = await unwrap(
        api.GET('/api/v1/media', {
          params: { query: { mediaType: 'photo', collapseBursts: true, limit: PAGE_LIMIT } },
        }),
      )
      return page.items
    },
  })
}
