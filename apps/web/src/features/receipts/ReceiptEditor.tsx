import { useId, useRef, useState } from 'react'
import { Link } from 'react-router'
import { useTranslation } from 'react-i18next'
import { useAccounts } from '@/api/ledger'
import { useMe } from '@/api/settings'
import { useTrips } from '@/api/trips'
import type { Receipt } from '@/api/types'
import { Card } from '@/components/Card'
import { ConfirmDialog } from '@/components/ConfirmDialog'
import { DateField } from '@/components/DateField'
import { Icon } from '@/components/Icon'
import { MoneyInput } from '@/components/MoneyInput'
import { useMoneyText } from '@/components/TransactionRow'
import { Badge, Button, Field, Input, Pill, Select } from '@/components/ui'
import { formatLongDate } from '@/lib/format'
import { LEDGER_CURRENCIES } from '@/lib/money'
import { CategorySelect, useCategoryNames } from './CategorySelect'
import { checkDraft, itemsNet, shareOf, unsureFields, type CheckResult } from './check'
import {
  addLine,
  changeCurrency,
  linesReady,
  needsWarranty,
  oneYearAfter,
  splitLine,
} from './draft'
import type { DraftLine } from './draft'
import { DuplicateCompare, issuedText, merchantName } from './DuplicateCompare'
import { ItemRow } from './ItemRow'
import { lineRatio } from './original'
import type { LineFocus } from './OriginalViewer'
import { choiceOf, useReceiptEditor, type ConfirmChoice } from './useReceiptEditor'
import { useVisits } from './useVisits'

/** 검산 결과. 색만으로 알리지 않고 아이콘이나 점과 글자를 함께 쓴다 */
export function CheckBadge({ result, currency }: { result: CheckResult; currency: string }) {
  const { t } = useTranslation()
  const money = useMoneyText()
  if (result.status === 'ok')
    return (
      <Badge tone="ok" className="gap-1">
        <Icon name="circle-check" size={16} />
        {t('receipt.check.ok')}
      </Badge>
    )
  if (result.status === 'unknown') return <Badge>{t('receipt.check.unknown')}</Badge>
  return (
    <Badge tone="warn">
      {result.gap
        ? t('receipt.check.gap', { amount: money({ minor: Math.abs(result.gap), currency }) })
        : t('receipt.check.off')}
    </Badge>
  )
}

function SumRow({ label, value, strong }: { label: string; value: string; strong?: boolean }) {
  return (
    <div
      className={`flex items-baseline justify-between gap-3 ${strong ? 'text-body' : 'text-sub'}`}
    >
      <dt className={strong ? 'font-semibold' : 'text-muted'}>{label}</dt>
      <dd className={`text-right tabular-nums ${strong ? 'font-semibold' : ''}`}>{value}</dd>
    </div>
  )
}

const markClass = (on: boolean) => (on ? 'rounded-button border-2 border-warning p-2' : '')

/** 읽은 내용을 확인하고 고쳐서 거래로 저장한다. 원본은 이 화면을 쓰는 쪽이 옆에 둔다 */
export function ReceiptEditor({
  receipt,
  onFocusLine,
  onDone,
}: {
  receipt: Receipt
  onFocusLine: (focus: LineFocus) => void
  /** 저장하거나 제외한 뒤 */
  onDone?: () => void
}) {
  const { t, i18n } = useTranslation()
  const money = useMoneyText()
  const id = useId()
  const editor = useReceiptEditor(receipt, onDone)
  const { base, draft, setDraft, busy } = editor
  const accounts = useAccounts()
  const trips = useTrips()
  const me = useMe()
  const visits = useVisits(base)
  const { livingId } = useCategoryNames()
  const [choice, setChoice] = useState<ConfirmChoice>(() => choiceOf(receipt))
  /** 직접 적은 우리 부담. undefined이면 고른 품목으로 계산한다 */
  const [typedShare, setTypedShare] = useState<number | null | undefined>(undefined)
  /** undefined이면 1년 뒤, null이면 적지 않음 */
  const [warranty, setWarranty] = useState<string | null | undefined>(undefined)
  const [open, setOpen] = useState<string | null>(null)
  const [detaching, setDetaching] = useState(false)
  const focusToken = useRef(0)

  const currency = draft.currency
  const show = (minor: number) => money({ minor, currency })
  const result = checkDraft(base, draft)
  const unsure = unsureFields(base.unsure)
  const linked = base.transaction_id ?? null
  const isPrivate = draft.visibility === 'private'
  const lineCount = base.items.length
  const photo = base.images.length === 1 ? base.images[0] : undefined

  const autoShare = draft.total_minor === null ? null : shareOf(draft.total_minor, draft.lines)
  const share = typedShare === undefined ? autoShare : typedShare
  const shareTooBig = share !== null && draft.total_minor !== null && share > draft.total_minor
  const attaching = linked !== null || choice.match_id !== null
  const askWarranty = needsWarranty(draft, livingId)
  const warrantyDate = askWarranty
    ? warranty === undefined
      ? draft.issued_on && oneYearAfter(draft.issued_on)
      : warranty
    : null

  const needs =
    draft.total_minor === null
      ? t('receipt.needTotal')
      : draft.issued_on === null
        ? t('receipt.needDate')
        : !attaching && !choice.account_id
          ? t('receipt.needAccount')
          : shareTooBig
            ? t('receipt.shareTooBig')
            : null
  const itemsReady = linesReady(draft.lines)
  const finalChoice: ConfirmChoice = { ...choice, our_share_minor: isPrivate ? null : share }

  const setLine = (key: string, patch: Partial<DraftLine>) =>
    setDraft((d) => ({
      ...d,
      lines: d.lines.map((l) => (l.key === key ? { ...l, ...patch } : l)),
    }))
  const focusLine = (line: number) =>
    onFocusLine({ ratio: lineRatio(line, lineCount), token: ++focusToken.current })

  /** 합계보다 적게 읽었으면 모자란 금액을 새 줄에 넣어 둔다 */
  const missing = result.gap !== null && result.gap < 0 ? -result.gap : null
  const totalSuspect =
    draft.total_minor === null ||
    unsure.fields.has('total') ||
    (result.status === 'off' && result.badLines.size === 0)
  const itemsSuspect =
    unsure.fields.has('items') ||
    result.failed.some((c) => c === 'subtotal' || c === 'included' || c === 'excluded')

  const state = base.review_state
  const openAccounts = (accounts.data ?? []).filter((a) => !a.closed_at)

  return (
    <div
      className="flex flex-col gap-6 [&_button]:scroll-mb-28 [&_input]:scroll-mb-28 [&_select]:scroll-mb-28"
      data-testid="receipt-editor"
    >
      <header className="flex flex-col gap-2">
        <div className="flex flex-wrap items-center gap-2">
          <CheckBadge result={result} currency={currency} />
          {state === 'needs_review' ? null : (
            <Badge tone={state === 'confirmed' || state === 'auto_confirmed' ? 'ok' : 'neutral'}>
              {t(`receipt.state.${state}`)}
            </Badge>
          )}
          {base.kind === 'sale' ? null : <Badge>{t(`receipt.kind.${base.kind}`)}</Badge>}
          {isPrivate ? <Badge>{t('receipt.visibleMe')}</Badge> : null}
        </div>
        <h1 className="break-words text-title-lg">
          {merchantName(base, i18n.language) ?? t('parts.noMerchant')}
          {base.branch ? ` ${base.branch}` : ''}
        </h1>
        <p className="text-sub text-muted">
          {[
            issuedText(base, i18n.language),
            visits === null
              ? null
              : visits === 1
                ? t('receipt.firstVisit')
                : t('receipt.visits', { count: visits }),
          ]
            .filter(Boolean)
            .join(' · ')}
        </p>
        {base.cut_off ? <p className="text-sub">{t('receipt.cutOff')}</p> : null}
        {base.handwritten ? <p className="text-sub">{t('receipt.handwritten')}</p> : null}
        {linked ? (
          <Link
            to={`/ledger/${linked}`}
            data-testid="receipt-transaction"
            className="flex min-h-12 items-center gap-2 text-body font-semibold text-brand-text"
          >
            <Icon name="wallet" size={20} />
            {t('receipt.openTransaction')}
          </Link>
        ) : null}
      </header>

      <DuplicateCompare receipt={base} busy={busy} onSame={() => void editor.exclude()} />

      {result.status === 'off' && draft.total_minor !== null ? (
        <Card
          as="section"
          className="border-2 border-warning"
          data-testid="check-notice"
          aria-label={t('receipt.check.title')}
        >
          <p className="text-body font-semibold">
            {result.gap
              ? t(result.gap < 0 ? 'receipt.check.less' : 'receipt.check.more', {
                  amount: show(Math.abs(result.gap)),
                })
              : t('receipt.check.offBody')}
          </p>
          <ul className="mt-1 text-sub text-muted">
            {result.failed
              .filter((c) => c !== 'included' && c !== 'excluded')
              .map((c) => (
                <li key={c}>{t(`receipt.check.codes.${c}`)}</li>
              ))}
          </ul>
        </Card>
      ) : null}

      <section aria-label={t('receipt.basics')} className="flex flex-col gap-4">
        <div className={markClass(unsure.fields.has('merchant'))}>
          <Field label={t('receipt.merchant')} htmlFor={`${id}-merchant`}>
            <Input
              id={`${id}-merchant`}
              data-testid="receipt-merchant"
              value={draft.merchant_name}
              onChange={(e) => setDraft((d) => ({ ...d, merchant_name: e.target.value }))}
            />
          </Field>
        </div>
        <div className={markClass(unsure.fields.has('date') || draft.issued_on === null)}>
          <DateField
            label={t('receipt.date')}
            value={draft.issued_on}
            onChange={(issued_on) => setDraft((d) => ({ ...d, issued_on }))}
            testId="receipt-date"
          />
        </div>
      </section>

      <section
        aria-label={t('receipt.items')}
        className={`flex flex-col gap-2 ${markClass(itemsSuspect)}`}
        data-testid="receipt-items"
        data-suspect={itemsSuspect}
      >
        <h2 className="text-title">{t('receipt.itemsCount', { count: draft.lines.length })}</h2>
        <ul className="flex flex-col divide-y divide-line">
          {draft.lines.map((l) => (
            <ItemRow
              key={l.key}
              line={l}
              item={base.items.find((i) => i.id === l.id)}
              count={lineCount}
              currency={currency}
              page={photo}
              open={open === l.key}
              suspect={result.badLines.has(l.key) || (!!l.id && unsure.lines.has(l.line - 1))}
              onFocusLine={() => focusLine(l.line)}
              onToggle={() => setOpen((cur) => (cur === l.key ? null : l.key))}
              onChange={(patch) => setLine(l.key, patch)}
              onSplit={() => setDraft((d) => ({ ...d, lines: splitLine(d.lines, l.key) }))}
              onRemove={() =>
                setDraft((d) => ({ ...d, lines: d.lines.filter((x) => x.key !== l.key) }))
              }
            />
          ))}
        </ul>
        <div>
          <Button
            onClick={() => {
              const lines = addLine(draft.lines, t('receipt.item.newName'), missing)
              setDraft((d) => ({ ...d, lines }))
              setOpen(lines[lines.length - 1].key)
            }}
            data-testid="item-add"
          >
            <Icon name="plus" size={20} />
            {missing === null
              ? t('receipt.item.add')
              : t('receipt.item.addMissing', { amount: show(missing) })}
          </Button>
        </div>
      </section>

      <dl className="flex flex-col gap-2 border-y border-line py-4" data-testid="receipt-sums">
        <SumRow
          label={t('receipt.subtotal')}
          value={show(base.subtotal_minor ?? itemsNet(draft.lines))}
        />
        {base.discounts.map((d, i) => (
          <SumRow key={i} label={d.name} value={show(-d.amount_minor)} />
        ))}
        {base.taxes.map((x, i) => (
          <SumRow
            key={i}
            label={t(x.included ? 'receipt.taxIncluded' : 'receipt.tax', { rate: x.rate })}
            value={x.tax_minor == null ? '-' : show(x.tax_minor)}
          />
        ))}
        {base.taxes.length === 0 && base.tax_minor != null ? (
          <SumRow label={t('receipt.taxTotal')} value={show(base.tax_minor)} />
        ) : null}
        {base.points_used_minor ? (
          <SumRow label={t('receipt.points')} value={show(-base.points_used_minor)} />
        ) : null}
        {base.payments.map((p, i) => (
          <SumRow
            key={`p${i}`}
            label={[
              t(`receipt.method.${p.method}`),
              p.brand,
              p.last4 && t('receipt.last4', { last4: p.last4 }),
            ]
              .filter(Boolean)
              .join(' ')}
            value={p.amount_minor == null ? '-' : show(p.amount_minor)}
          />
        ))}
      </dl>

      <div
        className={markClass(totalSuspect)}
        data-testid="receipt-total"
        data-suspect={totalSuspect}
      >
        <MoneyInput
          label={t('receipt.total')}
          value={draft.total_minor === null ? null : { minor: draft.total_minor, currency }}
          currency={currency}
          currencies={LEDGER_CURRENCIES}
          onCurrencyChange={(next) => setDraft((d) => changeCurrency(d, next))}
          onChange={(v) => setDraft((d) => ({ ...d, total_minor: v?.minor ?? null }))}
          testId="receipt-total-input"
        />
      </div>

      {linked === null && base.suggested.matches.length > 0 ? (
        <fieldset className="flex flex-col gap-2" data-testid="receipt-matches">
          <legend className="mb-2 text-title">{t('receipt.match.title')}</legend>
          {base.suggested.matches.map((m) => (
            <label
              key={m.transaction_id}
              className="flex min-h-12 items-center gap-3 rounded-button border border-line px-4 py-2 has-checked:border-brand-text has-checked:bg-brand-weak"
            >
              <input
                type="radio"
                name={`${id}-match`}
                checked={choice.match_id === m.transaction_id}
                onChange={() => setChoice((c) => ({ ...c, match_id: m.transaction_id }))}
              />
              <span className="min-w-0 flex-1">
                <span className="block truncate text-body font-semibold">
                  {m.merchant_name ?? t('parts.noMerchant')}
                </span>
                <span className="block text-sub text-muted">
                  {formatLongDate(m.booked_on, i18n.language)}
                </span>
              </span>
              <span className="text-body tabular-nums">{money(m.total)}</span>
            </label>
          ))}
          <label className="flex min-h-12 items-center gap-3 rounded-button border border-line px-4 py-2 has-checked:border-brand-text has-checked:bg-brand-weak">
            <input
              type="radio"
              name={`${id}-match`}
              checked={choice.match_id === null}
              onChange={() => setChoice((c) => ({ ...c, match_id: null }))}
              data-testid="match-new"
            />
            <span className="text-body">{t('receipt.match.none')}</span>
          </label>
        </fieldset>
      ) : null}

      <section aria-label={t('receipt.saveOptions')} className="flex flex-col gap-4">
        <CategorySelect
          id={`${id}-main-category`}
          label={t('receipt.mainCategory')}
          value={choice.category_id}
          onChange={(category_id) => setChoice((c) => ({ ...c, category_id }))}
          emptyLabel={t('receipt.noCategory')}
          testId="receipt-category"
        />
        {attaching ? null : (
          <>
            <Field label={t('receipt.account')} htmlFor={`${id}-account`}>
              <Select
                id={`${id}-account`}
                data-testid="receipt-account"
                value={choice.account_id ?? ''}
                onChange={(e) => setChoice((c) => ({ ...c, account_id: e.target.value || null }))}
              >
                <option value="">{t('receipt.pickAccount')}</option>
                {openAccounts.map((a) => (
                  <option key={a.id} value={a.id}>
                    {a.mask ? `${a.name} (${a.mask})` : a.name}
                  </option>
                ))}
              </Select>
            </Field>
            <Field label={t('receipt.trip')} htmlFor={`${id}-trip`}>
              <Select
                id={`${id}-trip`}
                value={choice.trip_id ?? ''}
                onChange={(e) => setChoice((c) => ({ ...c, trip_id: e.target.value || null }))}
              >
                <option value="">{t('receipt.noTrip')}</option>
                {(trips.data ?? []).map((trip) => (
                  <option key={trip.id} value={trip.id}>
                    {trip.title}
                  </option>
                ))}
              </Select>
            </Field>
          </>
        )}
        {isPrivate ? null : (
          <fieldset>
            <legend className="mb-2 text-sub font-medium text-text-sub">
              {t('receipt.scope')}
            </legend>
            <div className="flex flex-wrap gap-2">
              <Pill
                active={choice.scope === 'shared'}
                onClick={() => setChoice((c) => ({ ...c, scope: 'shared' }))}
                data-testid="scope-shared"
              >
                <Icon name="users" size={16} />
                {t('receipt.scopeShared')}
              </Pill>
              <Pill
                active={choice.scope === 'personal'}
                onClick={() => setChoice((c) => ({ ...c, scope: 'personal' }))}
                data-testid="scope-personal"
              >
                <Icon name="user" size={16} />
                {t('receipt.scopeMe')}
              </Pill>
            </div>
          </fieldset>
        )}
        {me.data?.sub === base.owner_sub ? (
          <fieldset>
            <legend className="mb-2 text-sub font-medium text-text-sub">
              {t('receipt.visibility')}
            </legend>
            <div className="flex flex-wrap gap-2">
              {(['shared', 'private'] as const).map((v) => (
                <Pill
                  key={v}
                  active={draft.visibility === v}
                  onClick={() => setDraft((d) => ({ ...d, visibility: v }))}
                  data-testid={`visibility-${v}`}
                >
                  {t(v === 'shared' ? 'receipt.visibleBoth' : 'receipt.visibleMe')}
                </Pill>
              ))}
            </div>
          </fieldset>
        ) : null}
        {attaching || isPrivate || draft.total_minor === null ? null : (
          <div className={markClass(shareTooBig)}>
            <MoneyInput
              label={t('receipt.ourShare')}
              value={{ minor: share ?? draft.total_minor, currency }}
              currency={currency}
              onChange={(v) => setTypedShare(v === null ? null : v.minor)}
              testId="receipt-share"
            />
            <p className="text-sub text-muted">{t('receipt.ourShareHint')}</p>
          </div>
        )}
        {askWarranty ? (
          <Card as="section" data-testid="receipt-warranty" className="flex flex-col gap-2">
            <p className="text-sub text-muted">{t('receipt.warrantyHint')}</p>
            <DateField
              label={t('receipt.warranty')}
              value={warrantyDate}
              onChange={setWarranty}
              min={draft.issued_on ?? undefined}
              clearable
              testId="receipt-warranty-date"
            />
          </Card>
        ) : null}
      </section>

      <div className="flex flex-wrap gap-2">
        <Button
          onClick={() => void editor.save(finalChoice, false, warrantyDate)}
          disabled={busy || needs !== null}
          data-testid="receipt-save-total"
        >
          {t('receipt.saveTotal')}
        </Button>
        {linked ? (
          <Button
            onClick={() => setDetaching(true)}
            disabled={busy || needs !== null || !itemsReady}
            data-testid="receipt-detach"
          >
            {t('receipt.detach.button')}
          </Button>
        ) : null}
        {state === 'rejected' ? null : (
          <Button
            variant="danger"
            onClick={() => void editor.exclude()}
            disabled={busy}
            data-testid="receipt-exclude"
          >
            {t('receipt.exclude')}
          </Button>
        )}
      </div>

      {/* 좁은 화면에서는 기록 버튼(56)과 겹치지 않도록 오른쪽을 비운다 */}
      <div className="elevation-float sticky bottom-[calc(var(--float-bottom)-8px)] z-[10] flex items-center justify-between gap-3 rounded-card border border-line bg-bg-raised p-3 max-sm:mr-[68px] sm:bottom-4">
        <div className="min-w-0 pl-1">
          <p className="truncate text-title tabular-nums" data-testid="receipt-amount">
            {draft.total_minor === null
              ? '-'
              : show(attaching ? draft.total_minor : (share ?? draft.total_minor))}
          </p>
          <p className="text-caption text-muted" role="status">
            {needs ??
              (itemsReady
                ? t(share === null || attaching ? 'receipt.totalLabel' : 'receipt.ourShare')
                : t('receipt.needItems'))}
          </p>
        </div>
        <Button
          variant="primary"
          onClick={() => void editor.save(finalChoice, true, warrantyDate)}
          disabled={busy || needs !== null || !itemsReady}
          data-testid="receipt-save"
        >
          {t('receipt.save')}
        </Button>
      </div>

      <ConfirmDialog
        open={detaching}
        title={t('receipt.detach.title')}
        message={t('receipt.detach.message')}
        confirmLabel={t('receipt.detach.button')}
        cancelLabel={t('common.cancel')}
        onCancel={() => setDetaching(false)}
        onConfirm={() => {
          setDetaching(false)
          void editor.detach(finalChoice)
        }}
      />
    </div>
  )
}
