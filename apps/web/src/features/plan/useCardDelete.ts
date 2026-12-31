import { useCallback } from 'react'
import { useTranslation } from 'react-i18next'
import { useCardMutations } from '@/api/hooks'
import { useDeferredDelete } from '@/features/trips/deferredDelete'

/** 카드를 숨기고 5초 뒤에 삭제한다. 그 안에 되돌릴 수 있다 */
export function useCardDelete(tripId: string): (cardId: string) => void {
  const { t } = useTranslation()
  const { remove } = useCardMutations(tripId)
  const deleteLater = useDeferredDelete()
  const commit = remove.mutateAsync
  return useCallback(
    (id) => deleteLater({ kind: 'card', id, message: t('card.deleted'), commit }),
    [deleteLater, t, commit],
  )
}
