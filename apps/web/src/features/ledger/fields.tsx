import type { SelectHTMLAttributes } from 'react'
import { useTranslation } from 'react-i18next'
import type { CategoryFlow, LedgerAccount, Trip } from '@/api/types'
import { Field, Select } from '@/components/ui'
import type { LedgerNames } from './names'

type SelectProps = Omit<SelectHTMLAttributes<HTMLSelectElement>, 'value' | 'onChange' | 'id'> & {
  id: string
  label: string
  value: string
  onChange: (value: string) => void
  hint?: string
}

function LabeledSelect({ id, label, value, onChange, hint, children, ...rest }: SelectProps) {
  return (
    <Field label={label} htmlFor={id} hint={hint}>
      <Select id={id} value={value} onChange={(e) => onChange(e.target.value)} {...rest}>
        {children}
      </Select>
    </Field>
  )
}

export const FLOWS: readonly CategoryFlow[] = ['expense', 'non_consumption', 'income']

/** 상위 분류 아래에 하위 분류를 둔다. 보관한 분류는 지금 값일 때만 보인다 */
export function CategorySelect({
  names,
  flows = FLOWS,
  empty,
  ...rest
}: SelectProps & {
  names: LedgerNames
  flows?: readonly CategoryFlow[]
  /** 비어 있는 값의 이름 */
  empty?: string
}) {
  const { t } = useTranslation()
  const usable = names.categories.filter((c) => !c.archived_at || c.id === rest.value)
  return (
    <LabeledSelect {...rest}>
      {empty !== undefined ? <option value="">{empty}</option> : null}
      {flows.map((flow) => {
        const all = usable.filter((c) => c.flow === flow)
        const roots = all.filter((c) => !all.some((p) => p.id === c.parent_id))
        return all.length === 0 ? null : (
          <optgroup key={flow} label={t(`book.flow.${flow}`)}>
            {roots.flatMap((root) => [
              <option key={root.id} value={root.id}>
                {names.categoryName(root.id)}
              </option>,
              ...all
                .filter((c) => c.parent_id === root.id)
                .map((c) => (
                  <option key={c.id} value={c.id}>
                    {`${names.categoryName(root.id)} › ${names.categoryName(c.id)}`}
                  </option>
                )),
            ])}
          </optgroup>
        )
      })}
    </LabeledSelect>
  )
}

const accountLabel = (a: LedgerAccount) =>
  [a.name, a.mask, a.currency === 'JPY' ? null : a.currency].filter(Boolean).join(' · ')

export function AccountSelect({
  accounts,
  empty,
  ...rest
}: SelectProps & { accounts: readonly LedgerAccount[]; empty?: string }) {
  return (
    <LabeledSelect {...rest}>
      {empty !== undefined ? <option value="">{empty}</option> : null}
      {accounts.map((a) => (
        <option key={a.id} value={a.id}>
          {accountLabel(a)}
        </option>
      ))}
    </LabeledSelect>
  )
}

export function TripSelect({
  trips,
  empty,
  ...rest
}: SelectProps & { trips: readonly Trip[]; empty: string }) {
  const sorted = [...trips].sort((a, b) => b.start_date.localeCompare(a.start_date))
  return (
    <LabeledSelect {...rest}>
      <option value="">{empty}</option>
      {sorted.map((x) => (
        <option key={x.id} value={x.id}>
          {x.title}
        </option>
      ))}
    </LabeledSelect>
  )
}

/** 고를 수 있는 계정: 닫지 않은 계정과 지금 쓰는 계정 */
export const openAccounts = (accounts: readonly LedgerAccount[], current?: string) =>
  accounts.filter((a) => !a.closed_at || a.id === current)
