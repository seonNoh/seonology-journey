import { useTranslation } from 'react-i18next'
import { LedgerFrame } from '@/features/ledger/LedgerFrame'
import { useLedgerNames } from '@/features/ledger/names'
import { SettlementView } from '@/features/ledger/SettlementView'

/** 정산 */
export function LedgerSettlementPage() {
  const { t } = useTranslation()
  const names = useLedgerNames()
  return (
    <LedgerFrame title={t('bookSettings.settlement.title')} testId="ledger-settlement-page">
      <SettlementView names={names} />
    </LedgerFrame>
  )
}
