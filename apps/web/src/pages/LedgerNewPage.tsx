import { useTranslation } from 'react-i18next'
import { useSearchParams } from 'react-router'
import { ENTRY_TYPES } from '@/features/ledger/entry'
import { LedgerFrame } from '@/features/ledger/LedgerFrame'
import { useLedgerNames } from '@/features/ledger/names'
import { TransactionForm } from '@/features/ledger/TransactionForm'

/** 지출 입력. 거래 상세의 「환불 등록」은 `?type=refund&refund_of=`로 연다 */
export function LedgerNewPage() {
  const { t } = useTranslation()
  const [sp] = useSearchParams()
  const names = useLedgerNames()
  return (
    <LedgerFrame title={t('book.new.title')} testId="ledger-new-page">
      <TransactionForm
        names={names}
        initialType={ENTRY_TYPES.find((x) => x === sp.get('type'))}
        refundOf={sp.get('refund_of') ?? undefined}
      />
    </LedgerFrame>
  )
}
