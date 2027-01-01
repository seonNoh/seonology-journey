import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useTrips } from '@/api/trips'
import type { Money, Transaction } from '@/api/types'
import { MoneyInput } from '@/components/MoneyInput'
import { Button, Field, Input } from '@/components/ui'
import { isoToZonedLocal, zonedLocalToIso } from '@/lib/format'
import { LEDGER_CURRENCIES, minorToInput, parseMinorInput } from '@/lib/money'
import { moved, needsYen, paidFrom, type LedgerSplitInput } from '../entry'
import { AccountSelect, CategorySelect, openAccounts, TripSelect } from '../fields'
import { bpsToText, textToBps } from '../model'
import type { LedgerNames } from '../names'
import { RefundPicker } from '../RefundPicker'
import { Segmented } from '../Segmented'
import { EditorForm, type EditorShell } from './EditRow'
import type { Patch } from './save'

export type EditorProps = EditorShell & {
  tx: Transaction
  names: LedgerNames
  onSave: (body: Patch) => void
}

const abs = (n: number) => (n < 0 ? -n : n)
const flowsOf = (tx: Transaction) =>
  tx.type === 'income' ? (['income'] as const) : (['expense', 'non_consumption'] as const)

/** 한 계정, 한 분류로 낸 거래의 금액과 통화 */
export function AmountEditor({ tx, names, onSave, ...shell }: EditorProps) {
  const { t } = useTranslation()
  const [currency, setCurrency] = useState(tx.total.currency)
  const [total, setTotal] = useState<Money | null>(tx.total)
  const [yen, setYen] = useState<Money | null>(
    needsYen(tx.total.currency) ? { minor: tx.base_minor_jpy, currency: 'JPY' } : null,
  )
  const account = tx.entries[0].account_id
  const manual = needsYen(currency)
  // 환율이 없는 통화는 엔 계정에만 저장할 수 있다
  const wrongAccount = manual && names.accountById.get(account)?.currency !== 'JPY'
  const ready = !!total && total.minor > 0 && !wrongAccount && (!manual || (!!yen && yen.minor > 0))
  return (
    <EditorForm
      {...shell}
      ready={ready}
      onSave={() =>
        total && onSave({ total, ...paidFrom(tx.type, total, account, manual ? yen!.minor : null) })
      }
    >
      <MoneyInput
        label={t('parts.amount')}
        value={total}
        currency={currency}
        currencies={LEDGER_CURRENCIES}
        onCurrencyChange={setCurrency}
        onChange={setTotal}
        autoFocus
        testId="edit-amount-input"
      />
      {manual ? (
        <MoneyInput
          label={t('book.new.yen')}
          value={yen}
          currency="JPY"
          onChange={setYen}
          testId="edit-yen-input"
        />
      ) : null}
      {wrongAccount ? (
        <p className="text-sub text-error">{t('book.new.yenHint', { currency })}</p>
      ) : null}
    </EditorForm>
  )
}

export function MerchantEditor({ tx, names: _names, onSave, ...shell }: EditorProps) {
  const { t } = useTranslation()
  const [name, setName] = useState(tx.merchant_name ?? '')
  return (
    <EditorForm {...shell} ready onSave={() => onSave({ merchant_name: name.trim() || null })}>
      <Field label={t('book.field.merchant')} htmlFor="edit-merchant-input">
        <Input
          id="edit-merchant-input"
          data-testid="edit-merchant-input"
          autoFocus
          value={name}
          onChange={(e) => setName(e.target.value)}
        />
      </Field>
    </EditorForm>
  )
}

interface Part {
  key: number
  category: string
  text: string
  receipt_item_id?: string | null
  memo?: string | null
}

/** 분류 하나를 바꾸거나 여러 분류로 나눈다. 나눈 금액의 합은 거래 금액과 같아야 한다 */
export function CategoryEditor({ tx, names, onSave, ...shell }: EditorProps) {
  const { t } = useTranslation()
  const { currency } = tx.total
  const [parts, setParts] = useState<Part[]>(() =>
    tx.splits.map((s, i) => ({
      key: i,
      category: s.category_id,
      text: minorToInput(abs(s.amount_minor), currency),
      receipt_item_id: s.receipt_item_id,
      memo: s.memo,
    })),
  )
  const [learn, setLearn] = useState(false)
  const change = (key: number, patch: Partial<Part>) =>
    setParts((old) => old.map((p) => (p.key === key ? { ...p, ...patch } : p)))
  const many = parts.length > 1
  const amounts = parts.map((p) => parseMinorInput(p.text, currency))
  const known = amounts.every((n) => n !== null && n > 0)
  const rest = tx.total.minor - amounts.reduce<number>((sum, n) => sum + (n ?? 0), 0)
  const ready = parts.every((p) => p.category) && (!many || (known && rest === 0))
  // 분류 쪽은 지출이 양수, 환불과 수입이 음수이다
  const sign = tx.type === 'expense' ? 1 : -1
  const canLearn = !many && tx.visibility === 'shared' && !!tx.merchant_name && tx.type !== 'income'

  const submit = () => {
    if (!many) {
      const [only] = parts
      return onSave({ category_id: only.category, ...(learn && canLearn ? { learn: true } : {}) })
    }
    const splits: LedgerSplitInput[] = parts.map((p, i) => ({
      category_id: p.category,
      amount_minor: sign * amounts[i]!,
      receipt_item_id: p.receipt_item_id,
      memo: p.memo,
    }))
    onSave({ splits })
  }

  return (
    <EditorForm {...shell} ready={ready} onSave={submit}>
      {parts.map((p, i) => (
        <div key={p.key} className="flex flex-col gap-2" data-testid="split-part">
          <CategorySelect
            id={`split-category-${p.key}`}
            data-testid="split-category"
            label={many ? t('book.detail.part', { n: i + 1 }) : t('book.field.category')}
            names={names}
            flows={flowsOf(tx)}
            empty={p.category ? undefined : t('book.choose')}
            value={p.category}
            onChange={(v) => change(p.key, { category: v })}
          />
          {many ? (
            <div className="flex items-center gap-2">
              <Input
                aria-label={t('book.detail.partAmount', { n: i + 1, currency })}
                inputMode="decimal"
                className="text-right tabular-nums"
                value={p.text}
                aria-invalid={amounts[i] === null}
                onChange={(e) => change(p.key, { text: e.target.value })}
                data-testid="split-amount"
              />
              <Button
                size="sm"
                variant="ghost"
                onClick={() => setParts((old) => old.filter((x) => x.key !== p.key))}
              >
                {t('common.delete')}
              </Button>
            </div>
          ) : null}
        </div>
      ))}
      <div className="flex flex-wrap items-center justify-between gap-2">
        <Button
          size="sm"
          onClick={() =>
            setParts((old) => [
              ...old,
              {
                key: Math.max(...old.map((p) => p.key)) + 1,
                category: '',
                text: rest > 0 ? minorToInput(rest, currency) : '',
              },
            ])
          }
          data-testid="split-add"
        >
          {t('book.detail.addPart')}
        </Button>
        {many ? (
          <p
            aria-live="polite"
            className={`text-sub tabular-nums ${rest === 0 ? 'text-muted' : 'text-error'}`}
            data-testid="split-rest"
          >
            {t('book.detail.rest', { amount: `${minorToInput(rest, currency)} ${currency}` })}
          </p>
        ) : null}
      </div>
      {canLearn ? (
        <label className="flex min-h-12 items-center gap-3 text-sub">
          <input
            type="checkbox"
            checked={learn}
            onChange={(e) => setLearn(e.target.checked)}
            className="h-5 w-5 accent-brand"
            data-testid="learn"
          />
          {t('book.detail.learn')}
        </label>
      ) : null}
    </EditorForm>
  )
}

/** 낸 계정. 이체는 두 계정과 두 금액을 함께 고친다 */
export function AccountEditor(props: EditorProps) {
  return props.tx.type === 'transfer' ? <TransferEditor {...props} /> : <PaidEditor {...props} />
}

function PaidEditor({ tx, names, onSave, ...shell }: EditorProps) {
  const { t } = useTranslation()
  const [account, setAccount] = useState(tx.entries[0].account_id)
  const manual = needsYen(tx.total.currency)
  const options = openAccounts(names.accounts, account).filter(
    (a) => !manual || a.currency === 'JPY',
  )
  return (
    <EditorForm
      {...shell}
      ready={options.some((a) => a.id === account)}
      onSave={() => onSave(paidFrom(tx.type, tx.total, account, manual ? tx.base_minor_jpy : null))}
    >
      <AccountSelect
        id="edit-account-select"
        data-testid="edit-account-select"
        label={t('book.field.account')}
        accounts={options}
        // 상대의 개인 계정은 목록에 없다
        empty={options.some((a) => a.id === account) ? undefined : t('book.privateAccount')}
        value={options.some((a) => a.id === account) ? account : ''}
        onChange={setAccount}
      />
    </EditorForm>
  )
}

function TransferEditor({ tx, names, onSave, ...shell }: EditorProps) {
  const { t } = useTranslation()
  const out = tx.entries.find((e) => e.amount_minor < 0) ?? tx.entries[0]
  const into = tx.entries.find((e) => e !== out)
  const currencyOf = (id: string) => names.accountById.get(id)?.currency ?? 'JPY'
  const [from, setFrom] = useState(out.account_id)
  const [to, setTo] = useState(into?.account_id ?? '')
  const [sent, setSent] = useState<Money | null>({
    minor: abs(out.amount_minor),
    currency: currencyOf(out.account_id),
  })
  const [received, setReceived] = useState<Money | null>(
    into ? { minor: abs(into.amount_minor), currency: currencyOf(into.account_id) } : null,
  )
  const exchange = !!to && currencyOf(from) !== currencyOf(to)
  const usable = (m: Money | null, id: string) =>
    !!m && m.minor > 0 && m.currency === currencyOf(id)
  const ready = !!to && from !== to && usable(sent, from) && (!exchange || usable(received, to))
  return (
    <EditorForm
      {...shell}
      ready={ready}
      onSave={() =>
        sent &&
        onSave({
          total: sent,
          entries: moved(from, sent.minor, to, exchange ? received!.minor : sent.minor),
        })
      }
    >
      <AccountSelect
        id="edit-from"
        data-testid="edit-from"
        label={t('book.new.from')}
        accounts={openAccounts(names.accounts, from)}
        value={from}
        onChange={(v) => {
          setFrom(v)
          if (currencyOf(v) !== currencyOf(from)) setSent(null)
        }}
      />
      <MoneyInput
        label={t('book.new.sent')}
        value={sent}
        currency={currencyOf(from)}
        onChange={setSent}
        testId="edit-sent"
      />
      <AccountSelect
        id="edit-to"
        data-testid="edit-to"
        label={t('book.new.to')}
        accounts={openAccounts(names.accounts, to).filter((a) => a.id !== from)}
        empty={to ? undefined : t('book.choose')}
        value={to}
        onChange={(v) => {
          setTo(v)
          if (currencyOf(v) !== currencyOf(to)) setReceived(null)
        }}
      />
      {exchange ? (
        <MoneyInput
          label={t('book.new.received')}
          value={received}
          currency={currencyOf(to)}
          onChange={setReceived}
          testId="edit-received"
        />
      ) : null}
    </EditorForm>
  )
}

export function TimeEditor({ tx, names: _names, onSave, ...shell }: EditorProps) {
  const { t } = useTranslation()
  const [at, setAt] = useState(isoToZonedLocal(tx.occurred_at, tx.occurred_tz))
  const occurred = zonedLocalToIso(at.slice(0, 16), tx.occurred_tz)
  return (
    <EditorForm
      {...shell}
      ready={!!occurred}
      onSave={() => occurred && onSave({ occurred_at: occurred, occurred_tz: tx.occurred_tz })}
    >
      <Field label={t('book.field.occurred_at')} htmlFor="edit-at-input" hint={tx.occurred_tz}>
        <Input
          id="edit-at-input"
          data-testid="edit-at-input"
          type="datetime-local"
          value={at}
          onChange={(e) => setAt(e.target.value)}
        />
      </Field>
    </EditorForm>
  )
}

export function TripEditor({ tx, names: _names, onSave, ...shell }: EditorProps) {
  const { t } = useTranslation()
  const trips = useTrips()
  const [trip, setTrip] = useState(tx.trip_id ?? '')
  return (
    <EditorForm
      {...shell}
      ready={!trips.isLoading}
      onSave={() => onSave({ trip_id: trip || null })}
    >
      <TripSelect
        id="edit-trip-select"
        data-testid="edit-trip-select"
        label={t('book.field.trip')}
        trips={trips.data ?? []}
        empty={t('book.noTrip')}
        value={trip}
        onChange={setTrip}
      />
    </EditorForm>
  )
}

/** 두 사람이 나눌지, 한 사람의 지출인지, 나눈다면 몇 %씩인지 */
export function ShareEditor({ tx, names, onSave, ...shell }: EditorProps) {
  const { t } = useTranslation()
  const { mySub, partnerSub } = names
  const payer = tx.entries.map((e) => names.accountById.get(e.account_id)?.owner_sub).find(Boolean)
  const owner = tx.beneficiary_sub ?? payer ?? tx.created_by
  const [who, setWho] = useState<'shared' | 'me' | 'partner'>(
    tx.scope === 'shared' ? 'shared' : owner === mySub ? 'me' : 'partner',
  )
  const [text, setText] = useState(() =>
    bpsToText(
      tx.shares.find((s) => s.user_sub === mySub)?.share_bps ??
        names.household?.share_bps[mySub ?? ''] ??
        5000,
    ),
  )
  const mine = textToBps(text)
  const submit = () => {
    if (!mySub || !partnerSub) return
    if (who === 'shared')
      return onSave({
        scope: 'shared',
        visibility: 'shared',
        beneficiary_sub: null,
        shares: [
          { user_sub: mySub, share_bps: mine! },
          { user_sub: partnerSub, share_bps: 10_000 - mine! },
        ],
      })
    onSave({ scope: 'personal', beneficiary_sub: who === 'me' ? mySub : partnerSub })
  }
  return (
    <EditorForm
      {...shell}
      ready={!!mySub && !!partnerSub && (who !== 'shared' || mine !== null)}
      onSave={submit}
    >
      <Segmented
        label={t('book.field.shares')}
        value={who}
        options={[
          { key: 'shared', label: t('book.ours') },
          { key: 'me', label: t('book.me') },
          { key: 'partner', label: names.partnerName },
        ]}
        onChange={setWho}
        testId="edit-scope"
      />
      {who === 'shared' ? (
        <Field
          label={t('book.detail.myShare')}
          htmlFor="edit-share-input"
          hint={
            mine === null
              ? t('book.detail.shareInvalid')
              : t('book.detail.partnerShare', {
                  name: names.partnerName,
                  percent: bpsToText(10_000 - mine),
                })
          }
        >
          <Input
            id="edit-share-input"
            data-testid="edit-share-input"
            inputMode="decimal"
            className="tabular-nums"
            value={text}
            aria-invalid={mine === null}
            onChange={(e) => setText(e.target.value)}
          />
        </Field>
      ) : null}
    </EditorForm>
  )
}

export function NoteEditor({ tx, names: _names, onSave, ...shell }: EditorProps) {
  const { t } = useTranslation()
  const [note, setNote] = useState(tx.note ?? '')
  return (
    <EditorForm {...shell} ready onSave={() => onSave({ note: note.trim() || null })}>
      <Field label={t('book.field.note')} htmlFor="edit-note-input">
        <Input
          id="edit-note-input"
          data-testid="edit-note-input"
          autoFocus
          value={note}
          onChange={(e) => setNote(e.target.value)}
        />
      </Field>
    </EditorForm>
  )
}

export function VisibilityEditor({ tx, names: _names, onSave, ...shell }: EditorProps) {
  const { t } = useTranslation()
  const [value, setValue] = useState(tx.visibility)
  return (
    <EditorForm
      {...shell}
      ready
      onSave={() =>
        onSave(
          value === 'private'
            ? { visibility: 'private', scope: 'personal', beneficiary_sub: null }
            : { visibility: 'shared' },
        )
      }
    >
      <Segmented
        label={t('book.field.visibility')}
        value={value}
        options={[
          { key: 'shared', label: t('book.visibleToBoth') },
          { key: 'private', label: t('book.private') },
        ]}
        onChange={setValue}
        testId="edit-visibility"
      />
      <p className="text-sub text-muted">{t('book.privateHint')}</p>
    </EditorForm>
  )
}

export function RefundEditor({ tx, names, onSave, ...shell }: EditorProps) {
  const { t } = useTranslation()
  const [picked, setPicked] = useState(tx.refund_of ?? null)
  return (
    <EditorForm {...shell} ready={picked !== null} onSave={() => onSave({ refund_of: picked })}>
      <RefundPicker names={names} onPick={(x) => onSave({ refund_of: x.id })} />
      {tx.refund_of ? (
        <Button
          size="sm"
          className="self-start"
          disabled={shell.busy}
          onClick={() => {
            setPicked(null)
            onSave({ refund_of: null })
          }}
        >
          {t('book.unlink')}
        </Button>
      ) : null}
    </EditorForm>
  )
}
