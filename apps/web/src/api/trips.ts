import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api, fetchAllPages, PAGE_LIMIT, unwrap } from './client'
import { qk, qkAll } from './keys'
import type {
  CalendarConnectRequest,
  CalendarConnection,
  CalendarPatchRequest,
  Checklist,
  Expense,
  ExpenseCreateRequest,
  ExpenseTotals,
  FailedJob,
  HereContext,
  Trip,
  TripCreateRequest,
  TripDetail,
  TripPatchRequest,
} from './types'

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
      onSuccess: (_d, id) => {
        // 지운 여행을 다시 읽으면 404이므로 표시만 해 두고 다음에 열 때 읽는다
        void qc.invalidateQueries({ queryKey: qk.trip(id), refetchType: 'none' })
        return qc.invalidateQueries({ queryKey: qk.trips })
      },
    }),
    /** 휴지통의 여행을 되살린다. 30일이 지났거나 휴지통에 없으면 404이다 */
    restore: useMutation({
      mutationFn: (id: string) =>
        unwrap(api.POST('/api/v1/trips/{tripId}/restore', { params: { path: { tripId: id } } })),
      onSuccess: (detail: TripDetail) => {
        const id = detail.trip.id
        qc.setQueryData<TripDetail>(qk.trip(id), detail)
        // 하위 자료도 함께 숨겨졌다가 돌아오고 버전이 오른다
        for (const queryKey of [
          qk.cards(id),
          qk.cardCount(id),
          qk.checklists(id),
          qk.expenses(id),
          qk.highlights(id),
          [...qkAll.vouchers, id],
          qk.media,
        ])
          void qc.invalidateQueries({ queryKey })
        return qc.invalidateQueries({ queryKey: qk.trips })
      },
    }),
  }
}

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
  // 여행 지출은 가계부의 거래와 같은 자료이다
  const invalidate = () =>
    Promise.all(
      [qk.expenses(tripId), qk.ledger, qkAll.review].map((queryKey) =>
        qc.invalidateQueries({ queryKey }),
      ),
    )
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

/* ───────── 실패 작업 ───────── */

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

/* ───────── 현장 컨텍스트 ───────── */

export function useHereContext(
  tripId: string | undefined,
  pos: { lat: number; lng: number } | null,
) {
  return useQuery<HereContext>({
    queryKey: qk.here(tripId ?? '', pos?.lat.toFixed(4), pos?.lng.toFixed(4)),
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
