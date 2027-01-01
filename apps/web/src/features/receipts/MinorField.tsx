import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Field, Input } from '@/components/ui'
import { minorToInput, parseMinorInput } from '@/lib/money'

/** 품목 한 줄의 작은 금액 칸. 큰 숫자로 보이는 `MoneyInput`은 합계에만 쓴다 */
export function MinorField({
  id,
  label,
  value,
  currency,
  onChange,
  suspect = false,
  testId,
}: {
  id: string
  label: string
  value: number | null
  currency: string
  onChange: (minor: number | null) => void
  suspect?: boolean
  testId?: string
}) {
  const { t } = useTranslation()
  const show = (v: number | null) => (v === null ? '' : minorToInput(v, currency))
  const [text, setText] = useState(() => show(value))
  const outer = `${value} ${currency}`
  const [seen, setSeen] = useState(outer)
  if (outer !== seen) {
    setSeen(outer)
    // 직접 입력한 값이 되돌아온 때에는 쓰던 글자를 남긴다
    if (parseMinorInput(text, currency) !== value) setText(show(value))
  }
  const invalid = text !== '' && parseMinorInput(text, currency) === null
  return (
    <Field label={label} htmlFor={id} hint={invalid ? t('parts.moneyInvalid') : undefined}>
      <Input
        id={id}
        data-testid={testId}
        inputMode="decimal"
        autoComplete="off"
        value={text}
        aria-invalid={invalid}
        className={`text-right tabular-nums ${suspect ? 'border-2 border-warning' : ''}`}
        onChange={(e) => {
          setText(e.target.value)
          onChange(parseMinorInput(e.target.value, currency))
        }}
      />
    </Field>
  )
}
