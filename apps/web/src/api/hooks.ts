import {
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
  type QueryClient,
} from '@tanstack/react-query'
import { api, fetchAllPages, PAGE_LIMIT, unwrap } from './client'
import type {
  CalendarConnectRequest,
  CalendarConnection,
  CalendarPatchRequest,
  CardCategory,
  CardChangedData,
  Checklist,
  Expense,
  ExpenseCreateRequest,
  ExpenseTotals,
  FailedJob,
  HereContext,
  MediaItem,
  MediaUpdatedData,
  PlanCard,
  PlanCardCreateRequest,
  PlanCardPatchRequest,
  ReorderItem,
  Scene,
  Trip,
  TripCreateRequest,
  TripDetail,
  TripPatchRequest,
} from './types'

export const qk = {
  me: ['me'] as const,
  trips: ['trips'] as const,
  trip: (id: string) => ['trip', id] as const,
  cards: (tripId: string) => ['cards', tripId] as const,
  media: ['media'] as const,
  expenses: (tripId: string) => ['expenses', tripId] as const,
  checklists: (tripId: string) => ['checklists', tripId] as const,
  calendars: ['calendars'] as const,
  failedJobs: (tripId: string) => ['failed-jobs', tripId] as const,
  highlights: (tripId: string) => ['highlights', tripId] as const,
  here: (tripId: string) => ['here', tripId] as const,
  vouchers: (tripId: string, cardId: string) => ['vouchers', tripId, cardId] as const,
}

/* ───────── 내 정보 ───────── */

export function useMe(enabled = true) {
  return useQuery({
    queryKey: qk.me,
    enabled,
    queryFn: () => unwrap(api.GET('/api/v1/me')),
    refetchInterval: 30_000,
  })
}

/* ───────── 여정 ───────── */

export function useTrips() {
  return useQuery({
    queryKey: qk.trips,
    queryFn: () =>
      fetchAllPages<Trip>((cursor) =>
        unwrap(api.GET('/api/v1/trips', { params: { query: { cursor, limit: PAGE_LIMIT } } })),
      ),
  })
}

export function useTrip(tripId: string | undefined) {
  return useQuery({
    queryKey: qk.trip(tripId ?? ''),
    enabled: !!tripId,
    queryFn: () =>
      unwrap(api.GET('/api/v1/trips/{tripId}', { params: { path: { tripId: tripId! } } })),
  })
}

export function useTripMutations() {
  const qc = useQueryClient()
  return {
    create: useMutation({
      mutationFn: (body: TripCreateRequest) => unwrap(api.POST('/api/v1/trips', { body })),
      onSuccess: () => qc.invalidateQueries({ queryKey: qk.trips }),
    }),
    patch: useMutation({
      mutationFn: ({ id, body }: { id: string; body: TripPatchRequest }) =>
        unwrap(api.PATCH('/api/v1/trips/{tripId}', { params: { path: { tripId: id } }, body })),
      onSuccess: (trip: Trip) => {
        qc.setQueryData<TripDetail>(qk.trip(trip.id), (old) => (old ? { ...old, trip } : old))
        qc.invalidateQueries({ queryKey: qk.trips })
      },
    }),
    remove: useMutation({
      mutationFn: (id: string) =>
        unwrap(api.DELETE('/api/v1/trips/{tripId}', { params: { path: { tripId: id } } })),
      onSuccess: () => qc.invalidateQueries({ queryKey: qk.trips }),
    }),
  }
}

/* ───────── 플랜 카드 ───────── */

export function useCards(tripId: string | undefined) {
  return useQuery({
    queryKey: qk.cards(tripId ?? ''),
    enabled: !!tripId,
    queryFn: () =>
      fetchAllPages<PlanCard>((cursor) =>
        unwrap(
          api.GET('/api/v1/trips/{tripId}/cards', {
            params: { path: { tripId: tripId! }, query: { cursor, limit: PAGE_LIMIT } },
          }),
        ),
      ),
  })
}

/** 여정 카드 수 표시용: 첫 쪽만 읽는다(100개를 넘으면 100+) */
export function useCardCount(tripId: string) {
  return useQuery({
    queryKey: ['card-count', tripId],
    queryFn: async () => {
      const page = await unwrap(
        api.GET('/api/v1/trips/{tripId}/cards', {
          params: { path: { tripId }, query: { limit: PAGE_LIMIT } },
        }),
      )
      return { count: page.items.length, more: page.nextCursor !== null }
    },
    staleTime: 30_000,
  })
}

export function useCardMutations(tripId: string) {
  const qc = useQueryClient()
  const upsert = (card: PlanCard) =>
    qc.setQueryData<PlanCard[]>(qk.cards(tripId), (old) => {
      if (!old) return old
      const i = old.findIndex((c) => c.id === card.id)
      if (i < 0) return [...old, card]
      const next = old.slice()
      next[i] = card
      return next
    })
  return {
    create: useMutation({
      mutationFn: (body: PlanCardCreateRequest) =>
        unwrap(api.POST('/api/v1/trips/{tripId}/cards', { params: { path: { tripId } }, body })),
      onSuccess: (card: PlanCard) => {
        upsert(card)
        qc.invalidateQueries({ queryKey: ['card-count', tripId] })
      },
    }),
    patch: useMutation({
      mutationFn: ({ id, body }: { id: string; body: PlanCardPatchRequest }) =>
        unwrap(api.PATCH('/api/v1/cards/{cardId}', { params: { path: { cardId: id } }, body })),
      onSuccess: upsert,
    }),
    remove: useMutation({
      mutationFn: (id: string) =>
        unwrap(api.DELETE('/api/v1/cards/{cardId}', { params: { path: { cardId: id } } })),
      onSuccess: (_d, id) => {
        qc.setQueryData<PlanCard[]>(qk.cards(tripId), (old) => old?.filter((c) => c.id !== id))
        qc.invalidateQueries({ queryKey: ['card-count', tripId] })
      },
    }),
    reorder: useMutation({
      mutationFn: (items: ReorderItem[]) =>
        unwrap(
          api.POST('/api/v1/trips/{tripId}/cards:reorder', {
            params: { path: { tripId } },
            body: { items },
          }),
        ),
      // 응답 본문이 없으므로 최신 목록을 다시 읽는다
      onSuccess: () => qc.invalidateQueries({ queryKey: qk.cards(tripId) }),
    }),
  }
}

export function applyCardChanged(qc: QueryClient, tripId: string, data: CardChangedData) {
  qc.setQueryData<PlanCard[]>(qk.cards(tripId), (old) => {
    if (!old) return old
    const { action, card } = data
    if (action === 'deleted') return old.filter((c) => c.id !== card.id)
    const i = old.findIndex((c) => c.id === card.id)
    if (i < 0) return [...old, card]
    if (old[i].version > card.version) return old
    const next = old.slice()
    next[i] = card
    return next
  })
  qc.invalidateQueries({ queryKey: ['card-count', tripId] })
}

/* ───────── 미디어 ───────── */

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

export function useMediaInfinite(filters: MediaFilters, limit = 48) {
  return useInfiniteQuery({
    queryKey: [...qk.media, filters, limit],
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
  const invalidate = () => qc.invalidateQueries({ queryKey: qk.media })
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

/* ───────── 지출·체크리스트 ───────── */

export function useExpenses(tripId: string | undefined) {
  return useQuery({
    queryKey: qk.expenses(tripId ?? ''),
    enabled: !!tripId,
    queryFn: async () => {
      let totals: ExpenseTotals = { JPY: 0, KRW: 0 }
      const items = await fetchAllPages<Expense>(async (cursor) => {
        const page = await unwrap(
          api.GET('/api/v1/trips/{tripId}/expenses', {
            params: { path: { tripId: tripId! }, query: { cursor, limit: PAGE_LIMIT } },
          }),
        )
        totals = page.totals
        return page
      })
      return { items, totals }
    },
  })
}

export function useExpenseMutations(tripId: string) {
  const qc = useQueryClient()
  const invalidate = () => qc.invalidateQueries({ queryKey: qk.expenses(tripId) })
  return {
    create: useMutation({
      mutationFn: (body: ExpenseCreateRequest) =>
        unwrap(api.POST('/api/v1/trips/{tripId}/expenses', { params: { path: { tripId } }, body })),
      onSuccess: invalidate,
    }),
    remove: useMutation({
      mutationFn: (id: string) =>
        unwrap(api.DELETE('/api/v1/expenses/{id}', { params: { path: { id } } })),
      onSuccess: invalidate,
    }),
  }
}

export function useChecklists(tripId: string | undefined) {
  return useQuery({
    queryKey: qk.checklists(tripId ?? ''),
    enabled: !!tripId,
    queryFn: () =>
      fetchAllPages<Checklist>((cursor) =>
        unwrap(
          api.GET('/api/v1/trips/{tripId}/checklists', {
            params: { path: { tripId: tripId! }, query: { cursor, limit: PAGE_LIMIT } },
          }),
        ),
      ),
  })
}

export function useChecklistMutations(tripId: string) {
  const qc = useQueryClient()
  const invalidate = () => qc.invalidateQueries({ queryKey: qk.checklists(tripId) })
  return {
    create: useMutation({
      mutationFn: (body: { group_name: Checklist['group_name']; title: string }) =>
        unwrap(
          api.POST('/api/v1/trips/{tripId}/checklists', { params: { path: { tripId } }, body }),
        ),
      onSuccess: invalidate,
    }),
    patch: useMutation({
      mutationFn: ({
        id,
        body,
      }: {
        id: string
        body: { version: number; is_checked?: boolean; title?: string }
      }) => unwrap(api.PATCH('/api/v1/checklists/{id}', { params: { path: { id } }, body })),
      onSuccess: invalidate,
    }),
    remove: useMutation({
      mutationFn: (id: string) =>
        unwrap(api.DELETE('/api/v1/checklists/{id}', { params: { path: { id } } })),
      onSuccess: invalidate,
    }),
  }
}

/* ───────── Google 캘린더 ───────── */

export function useGoogleCalendars(enabled: boolean) {
  return useQuery({
    queryKey: qk.calendars,
    enabled,
    queryFn: () =>
      fetchAllPages((cursor) =>
        unwrap(
          api.GET('/api/v1/integrations/google-calendar/calendars', {
            params: { query: { cursor, limit: PAGE_LIMIT } },
          }),
        ),
      ),
  })
}

export function useCalendarMutations() {
  const qc = useQueryClient()
  /**
   * 최초 `/me` 조회가 진행 중이면 무효화해도 새로 조회하지 않고 그 응답을 그대로 쓴다.
   * 연동을 바꾸기 전에 만든 응답이 남지 않도록 진행 중인 조회를 버리고 다시 조회한다.
   */
  const refreshMe = async () => {
    await qc.cancelQueries({ queryKey: qk.me })
    await qc.invalidateQueries({ queryKey: qk.me })
  }
  return {
    /** 서버가 state를 서명해 담은 인증 주소를 받는다. 웹은 state를 만들지 않는다 */
    authorize: useMutation({
      mutationFn: () => unwrap(api.POST('/api/v1/integrations/google-calendar:authorize')),
    }),
    connect: useMutation<CalendarConnection, Error, CalendarConnectRequest>({
      mutationFn: (body) =>
        unwrap(api.POST('/api/v1/integrations/google-calendar:connect', { body })),
      onSuccess: refreshMe,
    }),
    patch: useMutation<CalendarConnection, Error, CalendarPatchRequest>({
      mutationFn: (body) => unwrap(api.PATCH('/api/v1/integrations/google-calendar', { body })),
      onSuccess: refreshMe,
    }),
    disconnect: useMutation({
      mutationFn: () => unwrap(api.DELETE('/api/v1/integrations/google-calendar')),
      onSuccess: () => {
        void refreshMe()
        qc.removeQueries({ queryKey: qk.calendars })
      },
    }),
    syncTrip: useMutation({
      mutationFn: (tripId: string) =>
        unwrap(api.POST('/api/v1/trips/{tripId}/calendar:sync', { params: { path: { tripId } } })),
    }),
  }
}

/* ───────── 실패 작업·하이라이트 ───────── */

export function useFailedJobs(tripId: string | undefined) {
  return useQuery({
    queryKey: qk.failedJobs(tripId ?? ''),
    enabled: !!tripId,
    refetchInterval: 60_000,
    queryFn: () =>
      fetchAllPages<FailedJob>((cursor) =>
        unwrap(
          api.GET('/api/v1/trips/{tripId}/jobs/failed', {
            params: { path: { tripId: tripId! }, query: { cursor, limit: PAGE_LIMIT } },
          }),
        ),
      ),
  })
}

export function useRetryJob(tripId: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (jobId: string) =>
      unwrap(
        api.POST('/api/v1/trips/{tripId}/jobs/{jobId}/retry', {
          params: { path: { tripId, jobId } },
        }),
      ),
    onSuccess: () => qc.invalidateQueries({ queryKey: qk.failedJobs(tripId) }),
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

/* ───────── 현장 컨텍스트 ───────── */

export function useHereContext(
  tripId: string | undefined,
  pos: { lat: number; lng: number } | null,
) {
  return useQuery<HereContext>({
    queryKey: [...qk.here(tripId ?? ''), pos?.lat.toFixed(4), pos?.lng.toFixed(4)],
    enabled: !!tripId && !!pos,
    refetchInterval: 60_000,
    queryFn: () =>
      unwrap(
        api.GET('/api/v1/trips/{tripId}/context/here', {
          params: { path: { tripId: tripId! }, query: { lat: pos!.lat, lng: pos!.lng } },
        }),
      ),
  })
}

export type { CardCategory }

/* ───────── 일차 ───────── */

export function useDayPatch(tripId: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({
      dayId,
      body,
    }: {
      dayId: string
      body: { version: number; region_label?: string | null; daily_note?: string | null }
    }) =>
      unwrap(
        api.PATCH('/api/v1/trips/{tripId}/days/{dayId}', {
          params: { path: { tripId, dayId } },
          body,
        }),
      ),
    onSuccess: () => qc.invalidateQueries({ queryKey: qk.trip(tripId) }),
  })
}

/* ───────── 여정 대표 사진 ───────── */

/** 홈 카드의 대표 사진: 여정마다 `cover_media_id`와 같은 사진, 없으면 가장 앞의 사진 */
export function useTripCovers() {
  return useQuery({
    queryKey: [...qk.media, 'covers'],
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
