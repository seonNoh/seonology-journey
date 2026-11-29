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
  if (!card) return null
  const name = card.place_name_local ?? card.place_name ?? card.title
  const address = card.address
  return (
    <Sheet open={open} onClose={onClose} title={t('guide.showAddress')}>
      <div className="flex flex-col gap-4 py-2" data-testid="local-address" lang="ja">
        <p className="text-display font-extrabold leading-tight">{name}</p>
        {address ? <p className="text-card font-bold leading-snug">{address}</p> : null}
      </div>
    </Sheet>
  )
}
