import { createPortal } from 'react-dom'
import { useTranslation } from 'react-i18next'
import type { PlanCard } from '@/api/types'
import { Sheet } from '@/components/Sheet'

/** 현지어 주소를 택시 기사에게 보여 주는 큰 글씨 시트(설계서 6.5) */
export function LocalAddressSheet({
  card,
  open,
  onClose,
}: {
  card: PlanCard | null
  open: boolean
  onClose: () => void
}) {
  const { t } = useTranslation()
  if (!card || !open) return null
  const name = card.place_name_local ?? card.place_name ?? card.title
  const address = card.address
  // 다른 시트나 고정된 칸 안에서 열려도 화면 전체를 기준으로 놓이도록 body에 그린다
  return createPortal(
    <Sheet open onClose={onClose} title={t('guide.showAddress')}>
      <div className="flex flex-col gap-4 py-2" data-testid="local-address" lang="ja">
        <p className="break-words text-title-lg">{name}</p>
        {address ? <p className="break-words text-title">{address}</p> : null}
      </div>
    </Sheet>,
    document.body,
  )
}
