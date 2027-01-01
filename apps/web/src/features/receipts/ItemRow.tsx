import { useId } from 'react'
import { useTranslation } from 'react-i18next'
import type { ReceiptItem } from '@/api/types'
import { Icon } from '@/components/Icon'
import { useMoneyText } from '@/components/TransactionRow'
import { Badge, Button, Field, Input, Toggle } from '@/components/ui'
import { CategorySelect, useCategoryNames } from './CategorySelect'
import { lineNet, parseDecimal, priceChange } from './check'
import type { DraftLine } from './draft'
import { MinorField } from './MinorField'
import { lineRatio, type OriginalPage } from './original'
import { OriginalCrop } from './OriginalViewer'

/** 품목 한 줄. 초점을 받으면 원본의 그 줄을 보이고, 누르면 고치는 칸이 펼쳐진다 */
export function ItemRow({
  line,
  item,
  count,
  currency,
  page,
  open,
  suspect,
  onFocusLine,
  onToggle,
  onChange,
  onSplit,
  onRemove,
}: {
  line: DraftLine
  /** 서버의 품목. 나누거나 더한 줄에는 없다 */
  item?: ReceiptItem
  /** 원본의 전체 품목 수 */
  count: number
  currency: string
  /** 좁은 화면에서 펼친 줄 아래에 보일 원본. 한 장일 때만 위치를 어림할 수 있다 */
  page?: OriginalPage
  open: boolean
  suspect: boolean
  onFocusLine: () => void
  onToggle: () => void
  onChange: (patch: Partial<DraftLine>) => void
  onSplit: () => void
  onRemove: () => void
}) {
  const { t, i18n } = useTranslation()
  const money = useMoneyText()
  const { nameOf } = useCategoryNames()
  const id = useId()
  const ja = i18n.language.startsWith('ja')
  const show = (minor: number) => money({ minor, currency })

  const main = (ja ? null : line.name_ko) || line.name_raw || t('receipt.item.noName')
  const change = priceChange(line, item?.last_price?.unit_price, currency)
  const details = [
    main === line.name_raw ? null : line.name_raw,
    line.quantity && line.unit_price_minor !== null
      ? t('receipt.item.times', { quantity: line.quantity, price: show(line.unit_price_minor) })
      : null,
    line.discount_minor
      ? t('receipt.item.discounted', { amount: show(line.discount_minor) })
      : null,
    line.tax_rate ? t('receipt.item.rate', { rate: line.tax_rate }) : null,
  ].filter(Boolean)
  const compared =
    change === null
      ? null
      : change === 0
        ? t('receipt.item.sameAsLast')
        : t(change > 0 ? 'receipt.item.moreThanLast' : 'receipt.item.lessThanLast', {
            amount: show(Math.abs(change)),
          })
  const quantityBad = !!line.quantity && parseDecimal(line.quantity) === null

  return (
    <li
      data-testid="receipt-item"
      className={`rounded-button border ${
        suspect ? 'border-2 border-warning' : open ? 'border-line' : 'border-transparent'
      }`}
    >
      <button
        type="button"
        aria-expanded={open}
        aria-controls={open ? `${id}-edit` : undefined}
        data-testid="receipt-item-button"
        onFocus={onFocusLine}
        onClick={() => {
          onFocusLine()
          onToggle()
        }}
        className="motion-press flex min-h-[76px] w-full items-center gap-3 rounded-button px-3 py-2 text-left hover:bg-bg-weak"
      >
        <span className="min-w-0 flex-1">
          <span className="block break-words text-body font-semibold">{main}</span>
          {details.length > 0 ? (
            <span className="block break-words text-sub text-muted">{details.join(' · ')}</span>
          ) : null}
          {compared ? <span className="block text-sub text-muted">{compared}</span> : null}
          <span className="mt-1 flex flex-wrap items-center gap-1">
            <Badge>{nameOf(line.category_id) ?? t('receipt.noCategory')}</Badge>
            {line.ours ? null : <Badge tone="primary">{t('receipt.item.notOurs')}</Badge>}
            {suspect ? <Badge tone="warn">{t('receipt.checkThis')}</Badge> : null}
          </span>
        </span>
        <span className="shrink-0 text-right text-body font-semibold tabular-nums">
          {line.amount_minor === null ? '-' : show(lineNet(line))}
        </span>
        <span className="shrink-0 text-icon-soft">
          <Icon name={open ? 'chevron-down' : 'chevron-right'} size={20} />
        </span>
      </button>
      {open ? (
        <div id={`${id}-edit`} className="flex flex-col gap-4 px-3 pb-4 pt-2">
          {page ? (
            <div className="sm:hidden">
              <OriginalCrop page={page} ratio={lineRatio(line.line, count)} />
            </div>
          ) : null}
          <CategorySelect
            id={`${id}-category`}
            label={t('receipt.category')}
            value={line.category_id}
            onChange={(category_id) => onChange({ category_id })}
            emptyLabel={t('receipt.noCategory')}
            testId="item-category"
          />
          <Field label={t('receipt.item.name')} htmlFor={`${id}-name`}>
            <Input
              id={`${id}-name`}
              value={line.name_raw}
              aria-invalid={line.name_raw.trim() === ''}
              onChange={(e) => onChange({ name_raw: e.target.value })}
            />
          </Field>
          <div className="grid grid-cols-2 gap-3">
            <MinorField
              id={`${id}-amount`}
              label={t('receipt.item.amount')}
              value={line.amount_minor}
              currency={currency}
              onChange={(amount_minor) => onChange({ amount_minor })}
              suspect={suspect || line.amount_minor === null}
              testId="item-amount"
            />
            <MinorField
              id={`${id}-discount`}
              label={t('receipt.item.discount')}
              value={line.discount_minor}
              currency={currency}
              onChange={(discount_minor) => onChange({ discount_minor })}
              testId="item-discount"
            />
            <Field label={t('receipt.item.quantity')} htmlFor={`${id}-quantity`}>
              <Input
                id={`${id}-quantity`}
                inputMode="decimal"
                autoComplete="off"
                value={line.quantity ?? ''}
                aria-invalid={quantityBad}
                className="text-right tabular-nums"
                onChange={(e) =>
                  onChange({ quantity: e.target.value.normalize('NFKC').trim() || null })
                }
              />
            </Field>
            <MinorField
              id={`${id}-price`}
              label={t('receipt.item.unitPrice')}
              value={line.unit_price_minor}
              currency={currency}
              onChange={(unit_price_minor) => onChange({ unit_price_minor })}
            />
          </div>
          <div className="flex items-center justify-between gap-3">
            <span className="text-body">{t('receipt.item.ours')}</span>
            <Toggle
              checked={line.ours}
              onChange={(ours) => onChange({ ours })}
              label={t('receipt.item.ours')}
            />
          </div>
          <div className="flex flex-wrap gap-2">
            <Button
              onClick={onSplit}
              disabled={line.amount_minor === null || Math.abs(line.amount_minor) < 2}
              data-testid="item-split"
            >
              <Icon name="scissors" size={20} />
              {t('receipt.item.split')}
            </Button>
            <Button variant="ghost" onClick={onRemove} data-testid="item-remove">
              <Icon name="trash-2" size={20} />
              {t('receipt.item.remove')}
            </Button>
          </div>
        </div>
      ) : null}
    </li>
  )
}
