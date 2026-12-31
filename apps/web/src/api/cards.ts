import { useMutation, useQuery, useQueryClient, type QueryClient } from '@tanstack/react-query'
import { api, fetchAllPages, PAGE_LIMIT, unwrap } from './client'
import { qk } from './keys'
import type {
  CardChangedData,
  PlanCard,
  PlanCardCreateRequest,
  PlanCardPatchRequest,
  ReorderItem,
} from './types'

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
    queryKey: qk.cardCount(tripId),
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
      // 응답보다 먼저 도착한 실시간 이벤트가 더 새 버전일 수 있다
      if (old[i].version > card.version) return old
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
        qc.invalidateQueries({ queryKey: qk.cardCount(tripId) })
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
        qc.invalidateQueries({ queryKey: qk.cardCount(tripId) })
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

/**
 * 여행 방의 `card.changed`를 캐시에 반영한다. 낮은 버전은 무시한다.
 * 카드의 `updated_by`를 그대로 두므로 화면은 새 버전을 누가 저장했는지 알 수 있다.
 */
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
  qc.invalidateQueries({ queryKey: qk.cardCount(tripId) })
}
