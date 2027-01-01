import { useMemo, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'
import {
  useCategoryRules,
  useFxRates,
  useMerchants,
  useTransaction,
  useTransactionMutations,
  useTransactions,
} from '@/api/ledger'
import { useTrips } from '@/api/trips'
import type { Money, Transaction, TransactionCreateRequest } from '@/api/types'
import { uuid7 } from '@/api/uuid7'
import { Chip } from '@/components/Chip'
import { MoneyInput } from '@/components/MoneyInput'
import { useToast } from '@/components/Toast'
import { useMoneyText } from '@/components/TransactionRow'
import { Button, Field, Input, Toggle } from '@/components/ui'
import { useErrorReporter } from '@/hooks/useErrorReporter'
import { formatLongDate, isoToZonedLocal, zonedLocalToIso } from '@/lib/format'
import { LEDGER_CURRENCIES } from '@/lib/money'
import {
  ENTRY_TYPES,
  frequentMerchants,
  guessAccount,
  guessCategory,
  moved,
  needsYen,
  paidFrom,
  tripCurrency,
  tripOn,
  type EntryType,
} from './entry'
import { AccountSelect, CategorySelect, openAccounts, TripSelect } from './fields'
import { shortRate } from './model'
import type { LedgerNames } from './names'
import { RefundPicker } from './RefundPicker'
import { Segmented } from './Segmented'

/** 사용자가 직접 바꾼 칸만 담는다. 나머지는 그릴 때마다 기본값을 계산한다 */
interface Edits {
  currency?: string
  money?: Money | null
  yen?: Money | null
  received?: Money | null
  merchant?: { id?: string; name: string }
  category?: string
  account?: string
  to?: string
  /** 빈 문자열은 여행 없음 */
  trip?: string
  scope?: 'shared' | 'personal'
  private?: boolean
  /** 시간대가 없는 현지 시각 `YYYY-MM-DDTHH:mm` */
  at?: string
  note?: string
}

const NO_ITEMS: Transaction[] = []
const deviceZone = () => Intl.DateTimeFormat().resolvedOptions().timeZone

/**
 * 지출 입력(문서 03). 열면 금액 칸에 초점이 있고, 금액을 넣고 저장하면 끝난다.
 * 나머지 칸은 최근 거래와 여행, 규칙으로 채워 두고 틀렸을 때만 바꾼다.
 */
export function TransactionForm({
  names,
  initialType = 'expense',
  refundOf,
}: {
  names: LedgerNames
  initialType?: EntryType
  /** 환불할 거래. 거래 상세의 「환불 등록」이 넘긴다 */
  refundOf?: string
}) {
  const { t, i18n } = useTranslation()
  const nav = useNavigate()
  const money = useMoneyText()
  const { notify } = useToast()
  const report = useErrorReporter()
  const { create } = useTransactionMutations()
  const trips = useTrips()
  const rules = useCategoryRules()
  const recent = useTransactions({}, 50).data?.pages[0]?.items ?? NO_ITEMS
  const [type, setType] = useState<EntryType>(initialType)
  const [original, setOriginal] = useState<string | undefined>(refundOf)
  const refunded = useTransaction(type === 'refund' ? original : undefined).data
  const [e, setE] = useState<Edits>({})
  const edit = (patch: Edits) => setE((old) => ({ ...old, ...patch }))
  // 저장을 다시 눌러도 같은 거래이다
  const [id] = useState(() => uuid7())
  const [now] = useState(() => new Date())

  const transfer = type === 'transfer'
  const spending = type === 'expense' || type === 'refund'

  // 시각과 여행. 여행 중이면 여행지의 시간대를 쓴다
  const current = (trips.data ?? []).find(
    (x) => tripOn(isoToZonedLocal(now.toISOString(), x.timezone).slice(0, 10), [x]) === x,
  )
  const tz = current?.timezone ?? names.homeTz ?? deviceZone()
  const at = e.at ?? isoToZonedLocal(now.toISOString(), tz)
  const date = at.slice(0, 10)
  const here = tripOn(date, trips.data ?? [])

  const accounts = useMemo(() => openAccounts(names.accounts), [names.accounts])
  const suggested =
    refunded?.total.currency ??
    (here && tripCurrency(here, recent)) ??
    names.household?.base_currency ??
    'JPY'
  const fromAccount = accounts.find((a) => a.id === e.account)
  const sender = transfer ? (fromAccount ?? accounts.find((a) => a.kind === 'bank')) : undefined
  const currency = sender?.currency ?? e.currency ?? suggested

  // 가게
  const name =
    e.merchant?.name ??
    ((names.ja ? null : refunded?.merchant_name_ko) || refunded?.merchant_name || '')
  const merchantId = e.merchant ? e.merchant.id : (refunded?.merchant_id ?? undefined)
  const found = useMerchants(name, !transfer && name.trim() !== '').data ?? []
  const merchant = found.find((m) => m.id === merchantId)
  const candidates =
    name.trim() === ''
      ? frequentMerchants(recent)
      : merchantId
        ? []
        : found.slice(0, 5).map((m) => ({ id: m.id, name: m.name, name_ko: m.name_ko ?? null }))
  const nameOf = (m: { name: string; name_ko: string | null }) =>
    (names.ja ? null : m.name_ko) || m.name

  // 분류, 계정
  const category =
    e.category ??
    (refunded?.splits.length === 1 ? refunded.splits[0].category_id : undefined) ??
    guessCategory({
      type,
      name: merchant?.name ?? name,
      merchant,
      rules: rules.data ?? [],
      recent,
      categories: names.categories,
    }) ??
    ''
  const yenNeeded = !transfer && needsYen(currency)
  // 환율이 없는 통화는 엔 계정에만 저장할 수 있다
  const payable = yenNeeded ? accounts.filter((a) => a.currency === 'JPY') : accounts
  const account = transfer
    ? (sender?.id ?? '')
    : (payable.find((a) => a.id === e.account)?.id ??
      payable.find((a) => refunded?.entries.length === 1 && a.id === refunded.entries[0].account_id)
        ?.id ??
      guessAccount({ name: merchant?.name ?? name, currency, recent, accounts: payable }) ??
      '')
  const paying = names.accountById.get(account)
  const receiver = accounts.find((a) => a.id === e.to && a.id !== account)
  const exchange = transfer && !!receiver && receiver.currency !== currency

  // 여행, 분담, 공개 범위. 정기 지출은 여행에 넣지 않는다
  const fixed = names.categoryById.get(category)?.cost_type === 'fixed'
  const tripId = e.trip ?? (spending && !fixed ? (refunded?.trip_id ?? here?.id ?? '') : '')
  const hidden = e.private ?? (!!paying && paying.visibility !== 'shared')
  const scope = hidden
    ? 'personal'
    : (e.scope ?? refunded?.scope ?? merchant?.default_scope ?? 'shared')

  const total = e.money && e.money.currency === currency ? e.money : null
  const rate = useFxRates(date, currency, ['JPY'], !transfer && !yenNeeded && currency !== 'JPY')

  const problem =
    !total || total.minor <= 0
      ? 'amount'
      : !account
        ? 'account'
        : transfer && !receiver
          ? 'receiver'
          : exchange && !(e.received && e.received.minor > 0)
            ? 'received'
            : yenNeeded && !(e.yen && e.yen.minor > 0)
              ? 'yen'
              : !transfer && !category
                ? 'category'
                : null
  const [tried, setTried] = useState(false)

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    setTried(true)
    const occurred = zonedLocalToIso(at, tz)
    if (problem || !total || !occurred) return
    const body: TransactionCreateRequest = {
      id,
      type,
      occurred_at: occurred,
      occurred_tz: tz,
      total,
      trip_id: tripId || null,
      scope,
      visibility: hidden ? 'private' : 'shared',
      note: e.note?.trim() || undefined,
      ...(transfer
        ? {
            entries: moved(
              account,
              total.minor,
              receiver!.id,
              exchange ? e.received!.minor : total.minor,
            ),
          }
        : {
            ...paidFrom(type, total, account, yenNeeded ? e.yen!.minor : null),
            category_id: category,
            ...(merchantId ? { merchant_id: merchantId } : { merchant_name: name.trim() || null }),
          }),
      ...(type === 'refund' && original ? { refund_of: original } : {}),
    }
    try {
      const saved = await create.mutateAsync(body)
      notify(t('book.new.saved'), 'ok', {
        action: { label: t('book.new.view'), onAction: () => void nav(`/ledger/${saved.id}`) },
      })
      void nav('/ledger', { replace: true })
    } catch (err) {
      report(err, 'transaction')
    }
  }

  return (
    <form onSubmit={(ev) => void submit(ev)} className="flex flex-col gap-6" noValidate>
      <Segmented
        label={t('book.field.type')}
        value={type}
        options={ENTRY_TYPES.map((key) => ({ key, label: t(`book.type.${key}`) }))}
        onChange={(next) => {
          setType(next)
          // 분류와 계정은 종류마다 다르다
          setE((old) => ({ ...old, category: undefined, account: undefined, to: undefined }))
        }}
        testId="new-type"
      />

      <div className="flex flex-col gap-3">
        <MoneyInput
          label={t(transfer ? 'book.new.sent' : 'parts.amount')}
          value={total}
          currency={currency}
          currencies={LEDGER_CURRENCIES}
          // 이체의 통화는 보내는 계정이 정한다
          onCurrencyChange={transfer ? undefined : (c) => edit({ currency: c })}
          // 치는 동안 여행이나 설정을 받아 통화가 바뀌지 않게 한다
          onChange={(m) => edit(m && !transfer ? { money: m, currency: m.currency } : { money: m })}
          autoFocus
          testId="new-amount"
        />
        {rate.data?.rates.JPY ? (
          <p className="text-sub tabular-nums text-muted" data-testid="new-rate">
            {t('book.rate', {
              currency,
              rate: shortRate(rate.data.rates.JPY),
              date: formatLongDate(rate.data.date, i18n.language),
            })}
          </p>
        ) : null}
        {yenNeeded ? (
          <>
            <MoneyInput
              label={t('book.new.yen')}
              value={e.yen ?? null}
              currency="JPY"
              onChange={(yen) => edit({ yen })}
              testId="new-yen"
            />
            <p className="text-sub text-muted">{t('book.new.yenHint', { currency })}</p>
          </>
        ) : null}
        {exchange && receiver ? (
          <MoneyInput
            key={receiver.currency}
            label={t('book.new.received')}
            value={e.received ?? null}
            currency={receiver.currency}
            onChange={(received) => edit({ received })}
            testId="new-received"
          />
        ) : null}
      </div>

      {type === 'refund' ? (
        refunded ? (
          <div className="flex items-center justify-between gap-3 rounded-button bg-bg-weak px-4 py-2">
            <p className="min-w-0 text-sub" data-testid="refund-original">
              {[
                (names.ja ? null : refunded.merchant_name_ko) || refunded.merchant_name,
                formatLongDate(refunded.booked_on, i18n.language),
                money(refunded.total),
              ]
                .filter(Boolean)
                .join(' · ')}
            </p>
            <Button size="sm" variant="ghost" onClick={() => setOriginal(undefined)}>
              {t('book.unlink')}
            </Button>
          </div>
        ) : original ? null : (
          <Field label={t('book.field.refund_of')}>
            <RefundPicker names={names} onPick={(tx) => setOriginal(tx.id)} />
          </Field>
        )
      ) : null}

      {transfer ? (
        <div className="grid gap-4 sm:grid-cols-2">
          <AccountSelect
            id="new-from"
            data-testid="new-from"
            label={t('book.new.from')}
            accounts={accounts}
            value={account}
            // 통화가 다르면 넣은 금액의 뜻이 달라진다
            onChange={(v) => edit({ account: v, money: null, received: null })}
          />
          <AccountSelect
            id="new-to"
            data-testid="new-to"
            label={t('book.new.to')}
            accounts={accounts.filter((a) => a.id !== account)}
            empty={t('book.choose')}
            value={receiver?.id ?? ''}
            onChange={(v) => edit({ to: v, received: null })}
          />
        </div>
      ) : (
        <>
          <div className="flex flex-col gap-1">
            <Field label={t('book.field.merchant')} htmlFor="new-merchant">
              <Input
                id="new-merchant"
                data-testid="new-merchant"
                autoComplete="off"
                value={name}
                onChange={(ev) => edit({ merchant: { name: ev.target.value } })}
              />
            </Field>
            {candidates.length > 0 ? (
              <div
                role="group"
                aria-label={t('book.new.merchants')}
                className="scroll-x flex gap-2"
              >
                {candidates.map((m) => (
                  <Chip
                    key={m.id}
                    onClick={() => edit({ merchant: { id: m.id, name: nameOf(m) } })}
                    data-testid="merchant-candidate"
                  >
                    {nameOf(m)}
                  </Chip>
                ))}
              </div>
            ) : null}
          </div>
          <div className="grid gap-4 sm:grid-cols-2">
            <CategorySelect
              id="new-category"
              data-testid="new-category"
              label={t('book.field.category')}
              names={names}
              flows={type === 'income' ? ['income'] : ['expense', 'non_consumption']}
              empty={category ? undefined : t('book.choose')}
              value={category}
              onChange={(v) => edit({ category: v })}
            />
            <AccountSelect
              id="new-account"
              data-testid="new-account"
              label={t('book.field.account')}
              accounts={payable}
              empty={account ? undefined : t('book.choose')}
              value={account}
              onChange={(v) => edit({ account: v })}
            />
          </div>
        </>
      )}

      {spending ? (
        <div className="flex flex-col gap-1">
          <span className="text-sub font-medium text-text-sub">{t('book.field.shares')}</span>
          <Segmented
            label={t('book.field.shares')}
            value={scope}
            options={[
              { key: 'shared', label: t('book.ours') },
              { key: 'personal', label: t('book.me') },
            ]}
            disabled={hidden}
            onChange={(v) => edit({ scope: v })}
            testId="new-scope"
          />
        </div>
      ) : null}

      <div className="grid gap-4 sm:grid-cols-2">
        <Field
          label={t('book.field.occurred_at')}
          htmlFor="new-at"
          hint={tz === deviceZone() ? undefined : tz}
        >
          <Input
            id="new-at"
            type="datetime-local"
            data-testid="new-at"
            value={at}
            onChange={(ev) => ev.target.value && edit({ at: ev.target.value.slice(0, 16) })}
          />
        </Field>
        {spending ? (
          <TripSelect
            id="new-trip"
            data-testid="new-trip"
            label={t('book.field.trip')}
            trips={trips.data ?? []}
            empty={t('book.noTrip')}
            value={tripId}
            onChange={(v) => edit({ trip: v })}
          />
        ) : null}
      </div>
      <Field label={t('book.field.note')} htmlFor="new-note">
        <Input
          id="new-note"
          data-testid="new-note"
          value={e.note ?? ''}
          onChange={(ev) => edit({ note: ev.target.value })}
        />
      </Field>
      <div className="flex items-center justify-between gap-3">
        <div className="min-w-0">
          <p className="text-body">{t('book.private')}</p>
          <p className="text-sub text-muted">{t('book.privateHint')}</p>
        </div>
        <Toggle
          id="new-private"
          label={t('book.private')}
          checked={hidden}
          onChange={(v) => edit({ private: v })}
        />
      </div>

      {/* 기록 버튼과 겹치지 않게 오른쪽을 비운다 */}
      <div className="sticky bottom-[var(--float-bottom)] z-10 flex flex-col gap-2 pr-[72px] lg:pr-0">
        {tried && problem ? (
          <p
            role="alert"
            className="elevation-float rounded-button bg-bg-raised px-4 py-3 text-sub text-error"
            data-testid="new-problem"
          >
            {t(`book.new.problem.${problem}`)}
          </p>
        ) : null}
        <Button
          type="submit"
          variant="primary"
          size="lg"
          block
          disabled={create.isPending || names.loading}
          data-testid="new-save"
        >
          {t('common.save')}
        </Button>
      </div>
    </form>
  )
}
