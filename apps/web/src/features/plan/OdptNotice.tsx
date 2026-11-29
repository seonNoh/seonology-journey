import { useTranslation } from 'react-i18next'
import type { PlanCard } from '@/api/types'
import { formatDateTime } from '@/lib/format'

/** ODPT에서 온 교통 상태의 출처·생성 시각·무보증 고지(지시서: ODPT 출처 표시) */
export function OdptNotice({ card }: { card: PlanCard }) {
  const { t } = useTranslation()
  return (
    <div
      className="rounded-md border-l-2 border-warn bg-warn-tint px-3 py-2 text-caption text-gray-100"
      data-testid="odpt-notice"
    >
      <p>
        {t('odpt.source')} · {t('odpt.generatedAt')}{' '}
        <span className="font-mono">{formatDateTime(card.updated_at, card.timezone)}</span>
      </p>
      <p className="mt-0.5 text-gray-80">{t('odpt.disclaimer')}</p>
    </div>
  )
}
