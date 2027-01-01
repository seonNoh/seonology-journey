import { useTranslation } from 'react-i18next'
import { LedgerFrame } from '@/features/ledger/LedgerFrame'
import { PricesView } from '@/features/ledger/PricesView'

/** 가격 이력. `?q=` */
export function LedgerPricesPage() {
  const { t } = useTranslation()
  return (
    <LedgerFrame title={t('bookSettings.prices.title')} testId="ledger-prices-page">
      <PricesView />
    </LedgerFrame>
  )
}
