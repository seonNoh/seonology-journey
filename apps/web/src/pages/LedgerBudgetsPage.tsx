import { useTranslation } from 'react-i18next'
import { useSearchParams } from 'react-router'
import { BudgetsView } from '@/features/ledger/budgets/BudgetsView'
import { LedgerFrame, Stepper } from '@/features/ledger/LedgerFrame'
import { isMonth, monthOf, shiftMonth } from '@/features/ledger/model'
import { useLedgerNames } from '@/features/ledger/names'

/** 예산. `?month=YYYY-MM` */
export function LedgerBudgetsPage() {
  const { t } = useTranslation()
  const names = useLedgerNames()
  const [sp, setSp] = useSearchParams()
  const asked = sp.get('month')
  const month = isMonth(asked) ? asked : monthOf(names.today, names.startDay)
  const [year, number] = month.split('-')
  return (
    <LedgerFrame
      title={t('bookSettings.budget.title')}
      testId="ledger-budgets-page"
      actions={
        <Stepper
          label={t('book.period')}
          text={t('book.yearMonth', { year, month: Number(number) })}
          onMove={(step) => setSp({ month: shiftMonth(month, step) }, { replace: true })}
          testId="budget-month"
        />
      }
    >
      <BudgetsView key={month} month={month} names={names} />
    </LedgerFrame>
  )
}
