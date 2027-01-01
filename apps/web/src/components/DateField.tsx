import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { formatLongDate } from '@/lib/format'
import { Field, Input } from './ui'

/** 달력에 있는 `YYYY-MM-DD`인지. 2월 30일처럼 없는 날은 거른다 */
export function isLocalDate(value: string): boolean {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(value)) return false
  const date = new Date(`${value}T00:00:00Z`)
  return !Number.isNaN(date.getTime()) && date.toISOString().slice(0, 10) === value
}

interface DateFieldProps {
  label: string
  /** 현지 날짜 `YYYY-MM-DD`. 시간대로 바꾸지 않는다 */
  value: string | null
  onChange: (value: string | null) => void
  min?: string
  max?: string
  /** 비울 수 있는 칸. 끄면 비운 채 벗어날 때 이전 날짜로 돌아간다 */
  clearable?: boolean
  disabled?: boolean
  id?: string
  testId?: string
}

/** 현지 날짜 입력. 아래에 `12월 29일 화요일`처럼 읽는 날짜를 함께 보인다 */
export function DateField({
  label,
  value,
  onChange,
  min,
  max,
  clearable = false,
  disabled,
  id,
  testId,
}: DateFieldProps) {
  const { i18n } = useTranslation()
  const autoId = useId()
  const inputId = id ?? autoId
  /** 연도를 치는 중처럼 아직 날짜가 아닌 입력. 부모에게는 알리지 않는다 */
  const [draft, setDraft] = useState<string | null>(null)
  const inRange = (d: string) => (!min || d >= min) && (!max || d <= max)

  return (
    <Field
      label={label}
      htmlFor={inputId}
      hint={value && isLocalDate(value) ? formatLongDate(value, i18n.language) : undefined}
    >
      <Input
        id={inputId}
        type="date"
        data-testid={testId}
        disabled={disabled}
        min={min}
        max={max}
        value={draft ?? value ?? ''}
        aria-invalid={draft !== null && draft !== ''}
        onChange={(e) => {
          const next = e.target.value
          if (next === '' && clearable) {
            setDraft(null)
            onChange(null)
          } else if (isLocalDate(next) && inRange(next)) {
            setDraft(null)
            onChange(next)
          } else setDraft(next)
        }}
        onBlur={() => setDraft(null)}
      />
    </Field>
  )
}
