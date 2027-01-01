import { useCallback, useRef, useState, type PointerEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import type { Money, Transaction } from '@/api/types'
import { HIDDEN_AMOUNT, useHideAmounts } from '@/app/amounts'
import { formatLongDate } from '@/lib/format'
import { formatLedgerMoney, jpy } from '@/lib/money'
import { Icon, type IconName } from './Icon'

/**
 * 화면에 쓰는 `Money` 문자열. 숨김을 켜면 `•••••`를 돌려준다.
 * `useAmountText`는 주 단위 금액을 받으므로 최소 단위인 가계부 금액에는 이 함수를 쓴다.
 */
export function useMoneyText(): (money: Money) => string {
  const { i18n } = useTranslation()
  const hidden = useHideAmounts()
  return useCallback(
    (money) => (hidden ? HIDDEN_AMOUNT : formatLedgerMoney(money, i18n.language)),
    [hidden, i18n.language],
  )
}

export type TransactionRowData = Pick<
  Transaction,
  | 'id'
  | 'type'
  | 'status'
  | 'booked_on'
  | 'total'
  | 'base_minor_jpy'
  | 'merchant_name'
  | 'merchant_name_ko'
  | 'note'
  | 'entries'
>

interface TransactionRowProps {
  transaction: TransactionRowData
  /** 언어에 맞춘 분류 이름 */
  category?: string
  icon?: IconName
  /** 둘째 줄. 없으면 분류와 메모를 쓴다 */
  description?: string
  /** 없으면 `/ledger/:id`로 간다. 두 칸 화면에서는 고른 거래를 주소에 넣는다 */
  to?: string
  /** 두 칸 화면에서 열어 둔 거래 */
  current?: boolean
  /** 넘기면 여러 건 선택 상태가 되어 앞에 체크 칸이 나온다 */
  onSelectChange?: (selected: boolean) => void
  selected?: boolean
  onCategorize?: () => void
  onDelete?: () => void
}

/** 이만큼 옆으로 밀면 작업 버튼을 연다 */
const SWIPE_PX = 40

const abs = (n: number) => (n < 0 ? -n : n)

/**
 * 거래 한 줄. 왼쪽에 가게와 설명, 오른쪽에 금액을 둔다.
 * 왼쪽으로 밀거나 더 보기 버튼을 누르면 분류와 삭제가 나온다.
 */
export function TransactionRow({
  transaction: tx,
  category,
  icon = 'receipt',
  description,
  to = `/ledger/${tx.id}`,
  current,
  onSelectChange,
  selected = false,
  onCategorize,
  onDelete,
}: TransactionRowProps) {
  const { t, i18n } = useTranslation()
  const money = useMoneyText()
  const [open, setOpen] = useState(false)
  const start = useRef<{ x: number; y: number } | null>(null)
  const more = useRef<HTMLButtonElement>(null)

  const ja = i18n.language.startsWith('ja')
  const name = (ja ? null : tx.merchant_name_ko) || tx.merchant_name || t('parts.noMerchant')
  const incoming = tx.type === 'income' || tx.type === 'refund'
  // 수입과 환불은 +를 붙인다. 지출은 부호 없이 쓰고, 조정과 시작 잔액은 늘고 준 방향을 그대로 쓴다
  const signed = tx.type === 'adjustment' || tx.type === 'opening'
  const show = (m: Money) =>
    `${incoming ? '+' : ''}${money(signed ? m : { ...m, minor: abs(m.minor) })}`
  const amount = show(tx.total)
  const estimated = tx.entries.some((e) => e.amount_state === 'estimated')
  const base =
    tx.total.currency === 'JPY'
      ? null
      : estimated
        ? t('parts.about', { amount: show(jpy(tx.base_minor_jpy)) })
        : show(jpy(tx.base_minor_jpy))
  const kind =
    tx.type === 'refund' ? t('parts.refund') : tx.type === 'transfer' ? t('parts.transfer') : null
  const second = description ?? [kind, category, tx.note].filter(Boolean).join(' · ')
  const sentence = [name, amount, base, formatLongDate(tx.booked_on, i18n.language), kind, category]
    .filter(Boolean)
    .join(', ')

  const hasActions = !!(onCategorize || onDelete)
  const close = () => {
    setOpen(false)
    more.current?.focus()
  }
  const onPointerUp = (e: PointerEvent) => {
    const from = start.current
    start.current = null
    if (!from || !hasActions) return
    const dx = e.clientX - from.x
    if (Math.abs(dx) < SWIPE_PX || Math.abs(dx) < Math.abs(e.clientY - from.y)) return
    setOpen(dx < 0)
  }

  return (
    <div
      data-testid="transaction-row"
      className={`relative flex min-h-[76px] touch-pan-y items-center ${selected || current ? 'bg-bg-soft' : ''}`}
      onPointerDown={(e) => {
        // 마우스로는 글자를 고를 수 있어야 하므로 손가락과 펜만 본다
        start.current = e.pointerType === 'mouse' ? null : { x: e.clientX, y: e.clientY }
      }}
      onPointerUp={onPointerUp}
      onPointerCancel={() => (start.current = null)}
      onKeyDown={(e) => {
        if (open && e.key === 'Escape') {
          e.stopPropagation()
          close()
        }
      }}
    >
      {onSelectChange ? (
        <label className="flex h-12 w-12 shrink-0 cursor-pointer items-center justify-center">
          <input
            type="checkbox"
            checked={selected}
            onChange={(e) => onSelectChange(e.target.checked)}
            aria-label={t('parts.selectRow', { name })}
            className="h-5 w-5 accent-brand"
          />
        </label>
      ) : null}
      <Link
        to={to}
        aria-label={sentence}
        aria-current={current ? 'true' : undefined}
        className={`motion-press flex min-h-[76px] min-w-0 flex-1 items-center gap-3 py-3 hover:bg-bg-weak active:bg-bg-soft ${
          onSelectChange ? 'pl-1' : 'pl-4'
        } ${hasActions ? 'pr-1' : 'pr-4'}`}
      >
        <span className="flex h-10 w-10 shrink-0 items-center justify-center rounded-input bg-bg-weak text-text-sub">
          <Icon name={icon} size={20} />
        </span>
        <span className="flex min-w-0 flex-1 flex-col">
          <span className="truncate text-body font-semibold text-text">{name}</span>
          {second ? <span className="truncate text-sub text-muted">{second}</span> : null}
        </span>
        <span className="flex shrink-0 flex-col text-right tabular-nums">
          <span
            className={`text-body font-semibold ${tx.type === 'income' ? 'text-success-text' : 'text-text'} ${
              tx.status === 'voided' ? 'line-through' : ''
            }`}
          >
            {amount}
          </span>
          {base ? <span className="text-sub text-muted">{base}</span> : null}
        </span>
      </Link>
      {hasActions ? (
        <button
          ref={more}
          type="button"
          aria-label={t('parts.rowActions', { name })}
          aria-expanded={open}
          onClick={() => setOpen((v) => !v)}
          className="motion-press flex h-12 w-12 shrink-0 items-center justify-center rounded-pill text-text-sub hover:bg-bg-weak active:bg-bg-soft"
        >
          <Icon name={open ? 'x' : 'ellipsis-vertical'} size={20} />
        </button>
      ) : null}
      {hasActions && open ? (
        <div
          data-testid="transaction-actions"
          className="absolute inset-y-0 right-12 flex items-center gap-2 bg-bg-raised pl-3"
        >
          {onCategorize ? (
            <RowAction
              icon="tag"
              label={t('parts.categorize')}
              onClick={() => {
                close()
                onCategorize()
              }}
            />
          ) : null}
          {onDelete ? (
            <RowAction
              icon="trash-2"
              label={t('common.delete')}
              danger
              onClick={() => {
                close()
                onDelete()
              }}
            />
          ) : null}
        </div>
      ) : null}
    </div>
  )
}

function RowAction({
  icon,
  label,
  danger,
  onClick,
}: {
  icon: IconName
  label: string
  danger?: boolean
  onClick: () => void
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      className={`motion-press inline-flex min-h-12 items-center gap-2 whitespace-nowrap rounded-button bg-bg-weak px-3 text-sub font-semibold hover:bg-bg-soft ${
        danger ? 'text-error' : 'text-text'
      }`}
    >
      <Icon name={icon} size={20} />
      {label}
    </button>
  )
}
