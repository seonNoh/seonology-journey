import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useTransactions } from '@/api/ledger'
import type { Transaction } from '@/api/types'
import { ListRow } from '@/components/ListRow'
import { useMoneyText } from '@/components/TransactionRow'
import { formatLongDate } from '@/lib/format'
import { SearchField } from './ListFilters'
import type { LedgerNames } from './names'

/** 환불할 원래 지출을 찾아 고른다 */
export function RefundPicker({
  names,
  onPick,
}: {
  names: LedgerNames
  onPick: (tx: Transaction) => void
}) {
  const { t, i18n } = useTranslation()
  const money = useMoneyText()
  const [q, setQ] = useState('')
  const query = useTransactions({ type: 'expense', q: q || undefined }, 10)
  const items = query.data?.pages.flatMap((p) => p.items) ?? []
  return (
    <div className="flex flex-col gap-2" data-testid="refund-picker">
      <SearchField
        value={q}
        onSearch={(v) => setQ(v ?? '')}
        label={t('book.searchExpense')}
        testId="refund-search"
      />
      <div className="max-h-80 divide-y divide-line overflow-auto rounded-input border border-line">
        {items.map((tx) => (
          <ListRow
            key={tx.id}
            onClick={() => onPick(tx)}
            icon={names.iconOf(tx.splits[0]?.category_id)}
            title={
              (names.ja ? null : tx.merchant_name_ko) || tx.merchant_name || t('parts.noMerchant')
            }
            subtitle={formatLongDate(tx.booked_on, i18n.language)}
            trailing={money(tx.total)}
            testId="refund-option"
          />
        ))}
        {!query.isLoading && items.length === 0 ? (
          <p className="p-4 text-sub text-muted">{t('common.noResults')}</p>
        ) : null}
      </div>
    </div>
  )
}
