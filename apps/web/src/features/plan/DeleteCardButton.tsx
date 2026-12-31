import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui'

/** 두 번 눌러 삭제한다. 카드가 바뀌면 처음 상태로 돌아가도록 `key`를 준다 */
export function DeleteCardButton({ onDelete }: { onDelete: () => void }) {
  const { t } = useTranslation()
  const [asking, setAsking] = useState(false)
  return asking ? (
    <Button variant="danger" onClick={onDelete} data-testid="card-delete-confirm">
      {t('card.deleteConfirm')}
    </Button>
  ) : (
    <Button variant="danger" onClick={() => setAsking(true)} data-testid="card-delete">
      {t('common.delete')}
    </Button>
  )
}
