import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useAccountMutations } from '@/api/ledger'
import type { AccountKind, AccountVisibility, LedgerAccount, Money } from '@/api/types'
import { uuid7 } from '@/api/uuid7'
import { DateField } from '@/components/DateField'
import { MoneyInput } from '@/components/MoneyInput'
import { Sheet } from '@/components/Sheet'
import { useToast } from '@/components/Toast'
import { useMoneyText } from '@/components/TransactionRow'
import { Button, Field, Input, Select, Toggle } from '@/components/ui'
import { useErrorReporter } from '@/hooks/useErrorReporter'
import { LEDGER_CURRENCIES } from '@/lib/money'
import { AccountSelect, openAccounts } from '../fields'
import { bpsToText, textToBps } from '../model'
import type { LedgerNames } from '../names'

export const ACCOUNT_KINDS = [
  'bank',
  'credit_card',
  'debit_card',
  'cash',
  'transit_card',
  'e_money',
  'points',
  'investment',
  'loan',
  'receivable',
] as const satisfies readonly AccountKind[]
const VISIBILITIES: readonly AccountVisibility[] = ['shared', 'balance_only', 'private']
/** 결제일이 있는 계정 */
const CARDS: readonly AccountKind[] = ['credit_card']

/** 비었으면 null, 1~31이 아니면 undefined */
export function readDay(text: string): number | null | undefined {
  const value = text.normalize('NFKC').trim()
  if (value === '') return null
  return /^\d{1,2}$/.test(value) && Number(value) >= 1 && Number(value) <= 31
    ? Number(value)
    : undefined
}

/** 0보다 큰 십진 문자열. 포인트 1개의 엔 가치이며 서버가 계산한다 */
export const isRate = (text: string) => /^\d{1,6}(\.\d{1,6})?$/.test(text) && !/^[0.]+$/.test(text)

export function AccountSheet({
  account,
  names,
  onClose,
}: {
  /** 고칠 계정. 새로 만들면 null이다 */
  account: LedgerAccount | null
  names: LedgerNames
  onClose: () => void
}) {
  const { t } = useTranslation()
  const { notify } = useToast()
  const report = useErrorReporter()
  const { create, patch } = useAccountMutations()
  const [id] = useState(() => account?.id ?? uuid7())
  const [touched, setTouched] = useState(false)
  const [f, setF] = useState({
    name: account?.name ?? '',
    kind: account?.kind ?? ('bank' as AccountKind),
    currency: account?.currency ?? names.household?.base_currency ?? 'JPY',
    owner: account ? (account.owner_sub ?? '') : '',
    visibility: account?.visibility ?? ('shared' as AccountVisibility),
    issuer: account?.issuer ?? '',
    mask: account?.mask ?? '',
    closing: account?.closing_day?.toString() ?? '',
    payment: account?.payment_day?.toString() ?? '',
    offset: String(account?.payment_month_offset ?? 1),
    settle: account?.settle_account_id ?? '',
    fee: bpsToText(account?.fx_fee_bps ?? 0),
    point: account?.point_rate ?? '1',
    worth: account?.in_net_worth ?? true,
    closed: !!account?.closed_at,
  })
  const [opening, setOpening] = useState<Money | null>(null)
  const set = (next: Partial<typeof f>) => {
    setTouched(true)
    setF((old) => ({ ...old, ...next }))
  }

  const card = CARDS.includes(f.kind)
  const points = f.kind === 'points'
  // 본인의 계정만 공개 범위를 좁힐 수 있다
  const mine = !!names.mySub && f.owner === names.mySub
  const visibility = mine ? f.visibility : 'shared'
  const closing = readDay(f.closing)
  const payment = readDay(f.payment)
  const fee = textToBps(f.fee)
  const mask = f.mask.normalize('NFKC').trim()
  const maskOk = mask === '' || /^\d{2,4}$/.test(mask)
  const ready =
    f.name.trim() !== '' &&
    maskOk &&
    fee !== null &&
    (!card || (closing !== undefined && payment !== undefined)) &&
    (!points || isRate(f.point))
  const busy = create.isPending || patch.isPending

  const submit = async () => {
    const shared = {
      name: f.name.trim(),
      visibility,
      in_net_worth: f.worth,
      issuer: f.issuer.trim() || null,
      mask: mask || null,
      fx_fee_bps: fee ?? 0,
      ...(card
        ? {
            closing_day: closing,
            payment_day: payment,
            payment_month_offset: Number(f.offset),
            settle_account_id: f.settle || null,
          }
        : {}),
      ...(points ? { point_rate: f.point } : {}),
    }
    try {
      if (account)
        await patch.mutateAsync({
          id,
          body: {
            version: account.version,
            ...shared,
            ...(f.closed === !!account.closed_at
              ? {}
              : { closed_at: f.closed ? names.today : null }),
          },
        })
      else
        await create.mutateAsync({
          id,
          kind: f.kind,
          currency: f.currency,
          owner_sub: f.owner || null,
          ...shared,
          ...(opening && opening.minor !== 0
            ? { opening_minor: opening.minor, opening_on: names.today }
            : {}),
        })
      notify(t('bookSettings.saved'), 'ok')
      onClose()
    } catch (e) {
      // 최신 값을 다시 읽어 열도록 닫는다
      if (report(e, 'account') === 'conflict') onClose()
    }
  }

  return (
    <Sheet
      open
      title={account ? account.name : t('bookSettings.account.add')}
      onClose={onClose}
      dirty={touched}
      footer={
        <Button
          variant="primary"
          block
          disabled={!ready || busy}
          onClick={() => void submit()}
          data-testid="account-save"
        >
          {t('common.save')}
        </Button>
      }
    >
      <div className="flex flex-col gap-4" data-testid="account-form">
        <Field label={t('bookSettings.account.name')} htmlFor="account-name">
          <Input
            id="account-name"
            data-testid="account-name"
            value={f.name}
            onChange={(e) => set({ name: e.target.value })}
          />
        </Field>
        {account ? null : (
          <>
            <div className="grid grid-cols-2 gap-3">
              <Field label={t('bookSettings.account.kind')} htmlFor="account-kind">
                <Select
                  id="account-kind"
                  data-testid="account-kind"
                  value={f.kind}
                  onChange={(e) => set({ kind: e.target.value as AccountKind })}
                >
                  {ACCOUNT_KINDS.map((k) => (
                    <option key={k} value={k}>
                      {t(`bookSettings.account.kinds.${k}`)}
                    </option>
                  ))}
                </Select>
              </Field>
              <Field label={t('parts.currency')} htmlFor="account-currency">
                <Select
                  id="account-currency"
                  data-testid="account-currency"
                  value={f.currency}
                  onChange={(e) => {
                    setOpening(null)
                    set({ currency: e.target.value })
                  }}
                >
                  {LEDGER_CURRENCIES.map((c) => (
                    <option key={c}>{c}</option>
                  ))}
                </Select>
              </Field>
            </div>
            <Field label={t('bookSettings.account.owner')} htmlFor="account-owner">
              <Select
                id="account-owner"
                data-testid="account-owner"
                value={f.owner}
                onChange={(e) => set({ owner: e.target.value })}
              >
                <option value="">{t('book.shared')}</option>
                {[names.mySub, names.partnerSub]
                  .filter((s) => !!s)
                  .map((s) => (
                    <option key={s} value={s}>
                      {names.personName(s)}
                    </option>
                  ))}
              </Select>
            </Field>
          </>
        )}
        {mine ? (
          <Field
            label={t('book.field.visibility')}
            htmlFor="account-visibility"
            hint={t(`bookSettings.account.visibilityHint.${visibility}`)}
          >
            <Select
              id="account-visibility"
              data-testid="account-visibility"
              value={visibility}
              onChange={(e) => set({ visibility: e.target.value as AccountVisibility })}
            >
              {VISIBILITIES.map((v) => (
                <option key={v} value={v}>
                  {t(`bookSettings.account.visibility.${v}`)}
                </option>
              ))}
            </Select>
          </Field>
        ) : null}
        {account ? null : (
          <MoneyInput
            key={f.currency}
            label={t('bookSettings.account.opening')}
            value={opening}
            currency={f.currency}
            allowNegative
            onChange={(m) => {
              setTouched(true)
              setOpening(m)
            }}
            testId="account-opening"
          />
        )}
        <div className="grid grid-cols-2 gap-3">
          <Field label={t('bookSettings.account.issuer')} htmlFor="account-issuer">
            <Input
              id="account-issuer"
              value={f.issuer}
              onChange={(e) => set({ issuer: e.target.value })}
            />
          </Field>
          <Field
            label={t('bookSettings.account.mask')}
            htmlFor="account-mask"
            hint={maskOk ? undefined : t('bookSettings.account.maskInvalid')}
          >
            <Input
              id="account-mask"
              data-testid="account-mask"
              inputMode="numeric"
              maxLength={4}
              value={f.mask}
              aria-invalid={!maskOk}
              onChange={(e) => set({ mask: e.target.value })}
            />
          </Field>
        </div>
        {card ? (
          <>
            <div className="grid grid-cols-2 gap-3">
              <Field
                label={t('bookSettings.account.closingDay')}
                htmlFor="account-closing"
                hint={closing === undefined ? t('bookSettings.account.dayInvalid') : undefined}
              >
                <Input
                  id="account-closing"
                  inputMode="numeric"
                  value={f.closing}
                  aria-invalid={closing === undefined}
                  onChange={(e) => set({ closing: e.target.value })}
                />
              </Field>
              <Field
                label={t('bookSettings.account.paymentDay')}
                htmlFor="account-payment"
                hint={payment === undefined ? t('bookSettings.account.dayInvalid') : undefined}
              >
                <Input
                  id="account-payment"
                  inputMode="numeric"
                  value={f.payment}
                  aria-invalid={payment === undefined}
                  onChange={(e) => set({ payment: e.target.value })}
                />
              </Field>
            </div>
            <Field label={t('bookSettings.account.paymentMonth')} htmlFor="account-offset">
              <Select
                id="account-offset"
                value={f.offset}
                onChange={(e) => set({ offset: e.target.value })}
              >
                {['0', '1', '2'].map((n) => (
                  <option key={n} value={n}>
                    {t(`bookSettings.account.monthOffset.${n}`)}
                  </option>
                ))}
              </Select>
            </Field>
            <AccountSelect
              id="account-settle"
              label={t('bookSettings.account.settle')}
              accounts={openAccounts(names.accounts, f.settle).filter(
                (a) => a.kind === 'bank' && a.id !== id,
              )}
              empty={t('common.unset')}
              value={f.settle}
              onChange={(v) => set({ settle: v })}
            />
          </>
        ) : null}
        {points ? (
          <Field
            label={t('bookSettings.account.pointRate')}
            htmlFor="account-point"
            hint={t('bookSettings.account.pointHint')}
          >
            <Input
              id="account-point"
              inputMode="decimal"
              value={f.point}
              aria-invalid={!isRate(f.point)}
              onChange={(e) => set({ point: e.target.value.normalize('NFKC').trim() })}
            />
          </Field>
        ) : (
          <Field
            label={t('bookSettings.account.fee')}
            htmlFor="account-fee"
            hint={
              fee === null
                ? t('bookSettings.account.feeInvalid')
                : t('bookSettings.account.feeHint')
            }
          >
            <Input
              id="account-fee"
              data-testid="account-fee"
              inputMode="decimal"
              value={f.fee}
              aria-invalid={fee === null}
              onChange={(e) => set({ fee: e.target.value })}
            />
          </Field>
        )}
        <div className="flex items-center justify-between gap-3">
          <span className="text-body">{t('bookSettings.account.netWorth')}</span>
          <Toggle
            checked={f.worth}
            onChange={(v) => set({ worth: v })}
            label={t('bookSettings.account.netWorth')}
          />
        </div>
        {account ? (
          <div className="flex items-center justify-between gap-3">
            <span className="text-body">{t('bookSettings.account.closed')}</span>
            <Toggle
              id="account-closed"
              checked={f.closed}
              onChange={(v) => set({ closed: v })}
              label={t('bookSettings.account.closed')}
            />
          </div>
        ) : null}
      </div>
    </Sheet>
  )
}

/** 실제 잔액을 넣으면 서버가 차이를 조정 거래로 남긴다 */
export function BalanceSheet({
  account,
  names,
  onClose,
}: {
  account: LedgerAccount
  names: LedgerNames
  onClose: () => void
}) {
  const { t } = useTranslation()
  const money = useMoneyText()
  const { notify } = useToast()
  const report = useErrorReporter()
  const { adjustBalance } = useAccountMutations()
  const [balance, setBalance] = useState<Money | null>(null)
  const [on, setOn] = useState(names.today)
  const submit = async () => {
    if (!balance) return
    try {
      await adjustBalance.mutateAsync({
        id: account.id,
        body: { on_date: on, balance_minor: balance.minor },
      })
      notify(t('bookSettings.account.balanced'), 'ok')
      onClose()
    } catch (e) {
      report(e, 'account')
    }
  }
  return (
    <Sheet
      open
      title={t('bookSettings.account.balanceOf', { name: account.name })}
      onClose={onClose}
      dirty={balance !== null}
      footer={
        <Button
          variant="primary"
          block
          disabled={!balance || adjustBalance.isPending}
          onClick={() => void submit()}
          data-testid="balance-save"
        >
          {t('bookSettings.account.adjust')}
        </Button>
      }
    >
      <div className="flex flex-col gap-4">
        <p className="text-sub tabular-nums text-muted">
          {t('bookSettings.account.current', {
            amount: money({ minor: account.balance_minor, currency: account.currency }),
          })}
        </p>
        <MoneyInput
          label={t('bookSettings.account.actual')}
          value={balance}
          currency={account.currency}
          allowNegative
          onChange={setBalance}
          testId="balance-input"
        />
        <DateField
          label={t('parts.date')}
          value={on}
          max={names.today}
          onChange={(v) => v && setOn(v)}
        />
        <p className="text-sub text-muted">{t('bookSettings.account.adjustHint')}</p>
      </div>
    </Sheet>
  )
}
