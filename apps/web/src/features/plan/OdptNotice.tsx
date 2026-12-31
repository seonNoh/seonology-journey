import { useTranslation } from 'react-i18next'
import type { PlanCard } from '@/api/types'
import { formatDateTime } from '@/lib/format'

/** ODPT에서 온 교통 상태의 출처·생성 시각·무보증 고지(지시서: ODPT 출처 표시) */
export function OdptNotice({ card }: { card: PlanCard }) {
  const { t } = useTranslation()
  return (
    <div
      className="rounded-input border-l-2 border-warning bg-bg-weak px-3 py-2 text-caption text-text"
      data-testid="odpt-notice"
    >
      <p>
        {t('odpt.source')} · {t('odpt.generatedAt')}{' '}
        <span className="font-mono">{formatDateTime(card.updated_at, card.timezone)}</span>
      </p>
      <p className="mt-0.5 text-muted">{t('odpt.disclaimer')}</p>
    </div>
  )
}
