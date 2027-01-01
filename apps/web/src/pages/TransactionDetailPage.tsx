import { useTranslation } from 'react-i18next'
import { useParams } from 'react-router'
import { TransactionDetail } from '@/features/ledger/detail/TransactionDetail'
import { LedgerFrame } from '@/features/ledger/LedgerFrame'
import { useLedgerNames } from '@/features/ledger/names'

/** 거래 상세 */
export function TransactionDetailPage() {
  const { t } = useTranslation()
  const { id = '' } = useParams()
  const names = useLedgerNames()
  return (
    <LedgerFrame title={t('book.detail.title')} testId="transaction-page">
      {/* 환불의 원래 거래로 옮겨도 열어 둔 입력이 남지 않게 한다 */}
      <TransactionDetail key={id} id={id} names={names} />
    </LedgerFrame>
  )
}
