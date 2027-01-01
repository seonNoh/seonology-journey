import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { useLedgerCategories, useTransactionMutations } from '@/api/ledger'
import { useMe } from '@/api/settings'
import type { LedgerAccount, Money } from '@/api/types'
import { uuid7 } from '@/api/uuid7'
import { MoneyInput } from '@/components/MoneyInput'
import { useToast } from '@/components/Toast'
import { Button, ErrorNotice, Field, Input, Select } from '@/components/ui'
import { useErrorReporter } from '@/hooks/useErrorReporter'
import { zonedLocalToIso } from '@/lib/format'
import { LEDGER_CURRENCIES } from '@/lib/money'

/** 빠른 입력의 분류와 가계부 분류의 코드. 기존 지출을 옮긴 기준과 같다 */
const CATEGORIES = {
  meal: 'food.eatout',
  transport: 'travel.transport',
  lodging: 'travel.lodging',
  shopping: 'souvenir',
  etc: 'misc',
} as const
type Category = keyof typeof CATEGORIES

/** 기준 환율이 없는 통화는 엔 금액도 넣어야 하므로 가계부의 지출 입력에서 받는다 */
const CURRENCIES = LEDGER_CURRENCIES.filter((c) => c !== 'TWD' && c !== 'VND')

/** 물건값을 낼 수 있는 계정의 종류. 처음에 고를 순서이다 */
const PAYABLE = [
  'credit_card',
  'debit_card',
  'cash',
  'e_money',
  'transit_card',
  'bank',
  'points',
] as const
/** 기존 지출을 옮기면서 만든 계정 */
const LEGACY_ISSUER = 'journey-v3'

const payable = (accounts: readonly LedgerAccount[]) =>
  accounts.filter((a) => !a.closed_at && PAYABLE.some((k) => k === a.kind))

/** 처음에 고를 계정: 공동이거나 본인의 공개 계정, 통화가 같은 계정, 카드 순서 */
export function defaultAccount(
  accounts: readonly LedgerAccount[],
  currency: string,
  me: string | undefined,
): LedgerAccount | undefined {
  const rank = (a: LedgerAccount) =>
    [
      a.visibility !== 'shared',
      !!a.owner_sub && a.owner_sub !== me,
      a.issuer === LEGACY_ISSUER,
      a.currency !== currency,
    ].map(Number)
  const order = (a: LedgerAccount) => [
    ...rank(a),
    PAYABLE.findIndex((k) => k === a.kind),
    a.sort_order,
  ]
  return payable(accounts).sort((a, b) => {
    const [x, y] = [order(a), order(b)]
    const i = x.findIndex((v, n) => v !== y[n])
    return i < 0 ? 0 : x[i] - y[i]
  })[0]
}

interface ExpenseFormProps {
  tripId: string
  tz: string
  /** 불러오는 중이면 undefined */
  accounts: readonly LedgerAccount[] | undefined
  onSaved: () => void
}

/** 여행 지출의 빠른 입력: 분류 5개, 결제 계정, 가게, 금액, 시각 */
export function ExpenseForm({ tripId, tz, accounts, onSaved }: ExpenseFormProps) {
  const { t } = useTranslation()
  const { notify } = useToast()
  const report = useErrorReporter()
  const me = useMe()
  const categories = useLedgerCategories()
  const { create } = useTransactionMutations()
  // 저장에 실패해 다시 보내도 같은 거래가 두 번 생기지 않는다
  const [id] = useState(() => uuid7())
  const [category, setCategory] = useState<Category>('meal')
  const [merchant, setMerchant] = useState('')
  const [currency, setCurrency] = useState<string>('JPY')
  const [amount, setAmount] = useState<Money | null>(null)
  const [picked, setPicked] = useState<string | null>(null)
  const [spent, setSpent] = useState('')
  const [error, setError] = useState<string | null>(null)

  const options = accounts ? payable(accounts) : []
  const account =
    options.find((a) => a.id === picked) ?? defaultAccount(options, currency, me.data?.sub)
  const categoryId = categories.data?.find((c) => c.code === CATEGORIES[category])?.id

  const submit = async () => {
    if (!merchant.trim() || !amount || amount.minor <= 0) return setError(t('expense.error'))
    if (!account || !categoryId || create.isPending) return
    setError(null)
    try {
      await create.mutateAsync({
        id,
        type: 'expense',
        occurred_at: (spent && zonedLocalToIso(spent, tz)) || new Date().toISOString(),
        occurred_tz: tz,
        total: amount,
        merchant_name: merchant.trim(),
        trip_id: tripId,
        account_id: account.id,
        category_id: categoryId,
      })
      notify(t('expense.added'), 'ok')
      onSaved()
    } catch (e) {
      report(e, 'transaction')
    }
  }

  return (
    <form
      className="flex flex-col gap-3 rounded-card border border-line p-4"
      onSubmit={(e) => {
        e.preventDefault()
        void submit()
      }}
    >
      <div className="grid grid-cols-2 gap-3">
        <Field label={t('expense.category')} htmlFor="ex-cat">
          <Select
            id="ex-cat"
            value={category}
            onChange={(e) => setCategory(e.target.value as Category)}
          >
            {(Object.keys(CATEGORIES) as Category[]).map((c) => (
              <option key={c} value={c}>
                {t(`expense.cat.${c}`)}
              </option>
            ))}
          </Select>
        </Field>
        <Field label={t('expense.account')} htmlFor="ex-account">
          <Select
            id="ex-account"
            data-testid="ex-account"
            value={account?.id ?? ''}
            disabled={options.length === 0}
            onChange={(e) => setPicked(e.target.value)}
          >
            {options.map((a) => (
              <option key={a.id} value={a.id}>
                {a.name}
              </option>
            ))}
          </Select>
        </Field>
      </div>
      {account && account.visibility !== 'shared' ? (
        <p className="text-sub text-muted">{t('expense.privateHint')}</p>
      ) : null}
      {accounts && options.length === 0 ? (
        <p className="text-sub text-text-sub">
          {t('expense.noAccount')}{' '}
          <Link to="/ledger/settings?tab=accounts" className="text-brand-text underline">
            {t('expense.addAccount')}
          </Link>
        </p>
      ) : null}
      <Field label={t('expense.merchant')} htmlFor="ex-merchant">
        <Input
          id="ex-merchant"
          data-testid="ex-merchant"
          value={merchant}
          onChange={(e) => setMerchant(e.target.value)}
        />
      </Field>
      <MoneyInput
        id="ex-amount"
        testId="ex-amount"
        label={t('expense.amount')}
        value={amount}
        currency={currency}
        currencies={CURRENCIES}
        onChange={setAmount}
        onCurrencyChange={setCurrency}
      />
      <Field label={t('expense.spent')} htmlFor="ex-spent">
        <Input
          id="ex-spent"
          type="datetime-local"
          className="tabular-nums"
          value={spent}
          onChange={(e) => setSpent(e.target.value)}
        />
      </Field>
      {error ? (
        <p role="alert" className="text-sub text-error">
          {error}
        </p>
      ) : null}
      {categories.isError ? (
        <ErrorNotice
          text={t('common.error')}
          retryLabel={t('common.retry')}
          onRetry={() => void categories.refetch()}
        />
      ) : null}
      <div className="flex flex-wrap items-center gap-2">
        <Button
          variant="primary"
          type="submit"
          data-testid="ex-save"
          disabled={!account || !categoryId || create.isPending}
        >
          {t('common.save')}
        </Button>
        <Link
          to="/ledger/new"
          className="motion-press inline-flex min-h-12 items-center rounded-button px-3 text-sub text-brand-text hover:bg-bg-weak"
        >
          {t('expense.detailed')}
        </Link>
      </div>
    </form>
  )
}
