import { useQueryClient } from '@tanstack/react-query'
import { api, ApiError, unwrap } from '@/api/client'
import { qk, qkAll } from '@/api/keys'
import { useTransactionMutations } from '@/api/ledger'
import { useReceiptMutations, useReceiptScanMutations } from '@/api/receipts'
import { useVisitMutations } from '@/api/places'
import type { Place, Receipt, ReviewItem } from '@/api/types'
import { choiceOf, confirmBody } from '@/features/receipts/useReceiptEditor'

/** 카드에서 고른 값 */
export interface CardChoice {
  /** 고른 분류. 없으면 제안한 분류를 그대로 쓴다 */
  category_id: string | null
  /** 붙일 거래. undefined이면 가장 비슷한 후보이고, null이면 새 거래로 저장한다 */
  match_id?: string | null
  /** 방문을 연결할 장소. undefined이면 가장 비슷한 후보이고, null이면 장소 없이 확정한다 */
  place_id?: string | null
}

export const NO_CHOICE: CardChoice = { category_id: null }

/** 확인함의 카드에서 보내는 요청 */
export function useReviewActions() {
  const qc = useQueryClient()
  const { confirm, reject } = useReceiptMutations()
  const { remove: removeScan } = useReceiptScanMutations()
  const { patch, batch } = useTransactionMutations()
  const { patch: patchVisit } = useVisitMutations()

  /** 연결된 거래와 후보를 알아야 거래가 둘로 늘지 않는다 */
  const load = (item: ReviewItem) =>
    qc.fetchQuery<Receipt>({
      queryKey: qk.receipt(item.id),
      queryFn: () =>
        unwrap(api.GET('/api/v1/receipts/{id}', { params: { path: { id: item.id } } })),
      staleTime: 30_000,
    })

  const batchOne = async (action: 'confirm' | 'delete', id: string, version: number) => {
    const result = await batch.mutateAsync({ action, items: [{ id, version }] })
    if (result.conflicts.length > 0)
      throw new ApiError(409, 'VERSION_CONFLICT', 'transaction changed')
    if (result.missing.length > 0) throw new ApiError(404, 'NOT_FOUND', 'transaction missing')
  }

  return {
    load,
    /** 확정하면 붙을 거래. 없으면 null이고, 영수증을 아직 받지 못해 모르면 undefined이다 */
    targetOf: (item: ReviewItem, choice: CardChoice): string | null | undefined => {
      const receipt = qc.getQueryData<Receipt>(qk.receipt(item.id))
      if (!receipt) return undefined
      if (receipt.transaction_id) return receipt.transaction_id
      return choice.match_id === undefined ? choiceOf(receipt).match_id : choice.match_id
    },
    confirm: async (item: ReviewItem, choice: CardChoice, byItem: boolean) => {
      if (item.kind === 'transaction') {
        let version = item.version
        if (choice.category_id) {
          const tx = await patch.mutateAsync({
            id: item.id,
            body: { version, category_id: choice.category_id },
          })
          version = tx.version
        }
        return batchOne('confirm', item.id, version)
      }
      const receipt = await load(item)
      const base = choiceOf(receipt)
      const body = confirmBody(
        // 카드를 본 뒤에 바뀐 영수증을 모르고 확정하지 않는다
        { ...receipt, version: item.version },
        {
          ...base,
          category_id: choice.category_id ?? base.category_id,
          match_id: choice.match_id === undefined ? base.match_id : choice.match_id,
        },
        // 분류를 하나 고르면 품목으로 나누지 않고 그 분류로 저장한다
        byItem && !choice.category_id,
      )
      await confirm.mutateAsync({ id: item.id, body })
    },
    /** `place_id`를 주지 않으면 방문의 장소를 그대로 둔다 */
    confirmVisit: async (item: ReviewItem, place_id?: string | null) => {
      await patchVisit.mutateAsync({
        id: item.id,
        body: {
          version: item.version,
          state: 'confirmed',
          ...(place_id === undefined ? {} : { place_id }),
        },
      })
    },
    /** 일정 카드의 위치를 고른 장소로 정한다. 제목과 시각은 바꾸지 않는다 */
    locateCard: async (item: ReviewItem, place: Place) => {
      await unwrap(
        api.PATCH('/api/v1/cards/{cardId}', {
          params: { path: { cardId: item.id } },
          body: {
            version: item.version,
            geom: place.geom,
            external_provider: place.provider,
            external_place_id: place.id,
            place_name: place.name,
            ...(place.name_local ? { place_name_local: place.name_local } : {}),
            ...(place.address ? { address: place.address } : {}),
          },
        }),
      )
      await Promise.all(
        [qkAll.review, qkAll.cards].map((queryKey) => qc.invalidateQueries({ queryKey })),
      )
    },
    exclude: async (item: ReviewItem) => {
      if (item.kind === 'receipt') await reject.mutateAsync({ id: item.id, version: item.version })
      else if (item.kind === 'transaction') await batchOne('delete', item.id, item.version)
      else if (item.kind === 'visit')
        await patchVisit.mutateAsync({
          id: item.id,
          body: { version: item.version, state: 'rejected' },
        })
      else if (item.kind === 'receipt_failed' || item.kind === 'booking')
        await removeScan.mutateAsync(item.id)
    },
  }
}
