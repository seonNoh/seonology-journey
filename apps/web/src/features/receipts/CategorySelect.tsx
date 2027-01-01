import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { useLedgerCategories } from '@/api/ledger'
import type { LedgerCategory } from '@/api/types'
import { Field, Select } from '@/components/ui'

/** 분류 이름과 지출 분류의 목록. 보관한 분류는 고를 수 없지만 이름은 보인다 */
export function useCategoryNames() {
  const { i18n } = useTranslation()
  const { data } = useLedgerCategories()
  const ja = i18n.language.startsWith('ja')
  return useMemo(() => {
    const byId = new Map((data ?? []).map((c) => [c.id, c]))
    const name = (c: LedgerCategory) => (ja ? c.name_ja : c.name_ko)
    const spending = (data ?? [])
      .filter((c) => c.flow === 'expense' && !c.archived_at)
      .sort((a, b) => a.sort_order - b.sort_order)
    return {
      byId,
      spending,
      nameOf: (id: string | null | undefined) => {
        const c = id ? byId.get(id) : undefined
        return c ? name(c) : null
      },
      livingId: (data ?? []).find((c) => c.code === 'living')?.id,
    }
  }, [data, ja])
}

export function CategorySelect({
  id,
  label,
  value,
  onChange,
  emptyLabel,
  testId,
}: {
  id: string
  label: string
  value: string | null
  onChange: (id: string | null) => void
  /** 고르지 않았을 때의 이름 */
  emptyLabel: string
  testId?: string
}) {
  const { spending, nameOf } = useCategoryNames()
  const known = value === null || spending.some((c) => c.id === value)
  return (
    <Field label={label} htmlFor={id}>
      <Select
        id={id}
        data-testid={testId}
        value={value ?? ''}
        onChange={(e) => onChange(e.target.value || null)}
      >
        <option value="">{emptyLabel}</option>
        {known ? null : <option value={value}>{nameOf(value) ?? '-'}</option>}
        {spending.map((c) => (
          <option key={c.id} value={c.id}>
            {nameOf(c.id)}
          </option>
        ))}
      </Select>
    </Field>
  )
}
