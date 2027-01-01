import { useId, useRef, useState, type ChangeEvent, type PointerEvent } from 'react'
import { useTranslation } from 'react-i18next'
import type { Money } from '@/api/types'
import {
  currencyDigits,
  formatLedgerMoney,
  minorToGrouped,
  minorToInput,
  normalizeMoneyText,
  parseMinorSum,
} from '@/lib/money'
import { Icon } from './Icon'
import { Select } from './ui'

interface MoneyInputProps {
  /** 무엇의 금액인지 */
  label: string
  /** 비었거나 읽을 수 없는 입력은 null이다 */
  value: Money | null
  /** 값이 null이어도 통화는 남아야 하므로 따로 받는다 */
  currency: string
  onChange: (value: Money | null) => void
  /** 바꿀 수 있는 통화. 두 개 이상이고 `onCurrencyChange`가 있으면 고르는 칸이 나온다 */
  currencies?: readonly string[]
  onCurrencyChange?: (currency: string) => void
  /** 잔액 조정처럼 0보다 작은 금액을 받는다 */
  allowNegative?: boolean
  autoFocus?: boolean
  disabled?: boolean
  id?: string
  testId?: string
}

const ALLOWED = /^[\d,.+-]*$/
const hasOperator = (text: string) => /.[+-]/.test(text)

/** 통화의 소수 자리를 넘은 숫자가 있는지 */
const hasExtraDigits = (text: string, currency: string) =>
  text.split(/[+-]/).some((term) => {
    const at = term.indexOf('.')
    if (at < 0) return false
    const digits = currencyDigits(currency)
    return digits === 0 || term.length - at - 1 > digits
  })

/**
 * 큰 숫자로 보이는 금액 입력. 값은 최소 단위 정수(`Money`)로 주고받는다.
 * 통화의 소수 자리를 넘는 글자는 받지 않으며, 1200+300처럼 더하고 뺄 수 있다.
 */
export function MoneyInput({
  label,
  value,
  currency,
  onChange,
  currencies = [],
  onCurrencyChange,
  allowNegative = false,
  autoFocus,
  disabled,
  id,
  testId,
}: MoneyInputProps) {
  const { t, i18n } = useTranslation()
  const autoId = useId()
  const inputId = id ?? autoId
  const input = useRef<HTMLInputElement>(null)
  const [focused, setFocused] = useState(false)
  const [text, setText] = useState(() => (value ? minorToInput(value.minor, value.currency) : ''))

  const read = (draft: string, unit: string): number | null => {
    const minor = parseMinorSum(draft, unit)
    return minor !== null && minor < 0 && !allowNegative ? null : minor
  }
  const minor = read(text, currency)

  // 밖에서 값을 바꾼 때에만 입력을 바꾼다. 직접 입력한 값이 되돌아온 때에는 쓰던 글자를 남긴다
  const outer = value ? `${value.minor} ${value.currency}` : ''
  const [seen, setSeen] = useState(outer)
  if (outer !== seen) {
    setSeen(outer)
    if ((value?.minor ?? null) !== minor)
      setText(value ? minorToInput(value.minor, value.currency) : '')
  }

  const emit = (draft: string, unit: string) => {
    const next = read(draft, unit)
    onChange(next === null ? null : { minor: next, currency: unit })
  }
  const edit = (next: string) => {
    setText(next)
    emit(next, currency)
  }

  const onType = (e: ChangeEvent<HTMLInputElement>) => {
    const raw = e.target.value
    const next = normalizeMoneyText(raw)
    // 전각 숫자를 조합하는 동안 글자를 바꾸면 입력이 끊긴다
    if ((e.nativeEvent as InputEvent).isComposing) return edit(raw)
    if (!ALLOWED.test(next)) return
    // 통화를 바꿔 자리를 넘은 입력은 지우면서 고칠 수 있어야 한다
    if (hasExtraDigits(next, currency) && next.length >= text.length) return
    edit(next)
  }

  const addOperator = (op: '+' | '-') => {
    const base = normalizeMoneyText(text).replace(/[+-]$/, '')
    if (base || (op === '-' && allowNegative)) edit(base + op)
    input.current?.focus()
  }
  // 버튼을 눌러도 입력 칸의 초점과 화면 숫자판을 유지한다
  const keepFocus = (e: PointerEvent) => e.preventDefault()

  const changeCurrency = (next: string) => {
    // 12.00은 12로 바꾼다. 12.50처럼 값이 달라지면 그대로 두고 알린다
    const draft = currencyDigits(next) === 0 ? text.replace(/\.0*(?=$|[+-])/g, '') : text
    setText(draft)
    onCurrencyChange?.(next)
    emit(draft, next)
  }

  const invalid = text !== '' && minor === null && !(focused && /[+-]$/.test(text))
  const shown = !focused && minor !== null ? minorToGrouped(minor, currency) : text
  const messageId = `${inputId}-message`
  const operators = [
    { op: '+', icon: 'plus', name: t('parts.plus') },
    { op: '-', icon: 'minus', name: t('parts.minus') },
  ] as const

  return (
    <div className="flex flex-col gap-1">
      <label htmlFor={inputId} className="text-sub font-medium text-text-sub">
        {label}
      </label>
      <div
        className={`flex items-center gap-2 rounded-input border bg-bg px-4 py-2 focus-within:border-brand-text ${
          invalid ? 'border-error' : 'border-line-strong'
        }`}
      >
        <input
          ref={input}
          id={inputId}
          data-testid={testId}
          type="text"
          inputMode="decimal"
          autoComplete="off"
          autoFocus={autoFocus}
          disabled={disabled}
          placeholder="0"
          value={shown}
          onChange={onType}
          onFocus={() => setFocused(true)}
          onBlur={() => {
            setFocused(false)
            if (minor !== null) setText(minorToInput(minor, currency))
          }}
          aria-invalid={invalid}
          aria-describedby={messageId}
          className={`w-full min-w-0 flex-1 bg-bg text-right tabular-nums text-text outline-none placeholder:text-muted ${
            shown.length > 10 ? 'text-title' : shown.length > 7 ? 'text-title-lg' : 'text-display'
          }`}
        />
        {onCurrencyChange && currencies.length > 1 ? (
          <span className="w-24 shrink-0">
            <Select
              aria-label={t('parts.currency')}
              disabled={disabled}
              value={currency}
              onChange={(e) => changeCurrency(e.target.value)}
              data-testid={testId && `${testId}-currency`}
              className="px-2"
            >
              {(currencies.includes(currency) ? currencies : [currency, ...currencies]).map((c) => (
                <option key={c} value={c}>
                  {c}
                </option>
              ))}
            </Select>
          </span>
        ) : (
          <span className="shrink-0 text-body text-text-sub">{currency}</span>
        )}
      </div>
      <div className="flex items-center gap-2">
        {operators.map(({ op, icon, name }) => (
          <button
            key={op}
            type="button"
            aria-label={name}
            disabled={disabled}
            onPointerDown={keepFocus}
            onMouseDown={(e) => e.preventDefault()}
            onClick={() => addOperator(op)}
            className="motion-press flex h-12 w-12 shrink-0 items-center justify-center rounded-pill bg-bg-weak text-text hover:bg-bg-soft"
          >
            <Icon name={icon} size={20} />
          </button>
        ))}
        <p
          id={messageId}
          aria-live="polite"
          className={`min-w-0 flex-1 text-right text-sub tabular-nums ${invalid ? 'text-error' : 'text-muted'}`}
        >
          {invalid
            ? hasExtraDigits(normalizeMoneyText(text), currency) && currencyDigits(currency) === 0
              ? t('parts.moneyDigits', { currency })
              : t('parts.moneyInvalid')
            : minor !== null && hasOperator(text)
              ? `= ${formatLedgerMoney({ minor, currency }, i18n.language)}`
              : null}
        </p>
      </div>
    </div>
  )
}
