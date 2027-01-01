import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import type { BudgetInput, Money } from '@/api/types'
import { MoneyInput } from '@/components/MoneyInput'
import { Sheet } from '@/components/Sheet'
import { Button, Field, Select } from '@/components/ui'
import { CategorySelect } from '../fields'
import type { LedgerNames } from '../names'
import { Segmented } from '../Segmented'
import { keyOf, ROLLOVERS, type Rollover } from './model'

/** 예산 한 줄을 넣거나 고친다 */
export function BudgetSheet({
  budget,
  taken,
  names,
  busy,
  onClose,
  onSave,
  onDelete,
}: {
  /** 고칠 예산. 새로 넣으면 null이다 */
  budget: BudgetInput | null
  /** 이미 예산이 있는 분류와 사람 */
  taken: ReadonlySet<string>
  names: LedgerNames
  busy: boolean
  onClose: () => void
  onSave: (next: BudgetInput, following: boolean) => void
  onDelete?: () => void
}) {
  const { t } = useTranslation()
  const [category, setCategory] = useState(budget?.category_id ?? '')
  const [owner, setOwner] = useState<'shared' | 'me'>(budget?.owner_sub ? 'me' : 'shared')
  const [amount, setAmount] = useState<Money | null>(budget?.amount ?? null)
  const [rollover, setRollover] = useState<Rollover>(budget?.rollover ?? 'none')
  const [following, setFollowing] = useState(false)
  const [touched, setTouched] = useState(false)
  const next = {
    category_id: category || null,
    owner_sub: owner === 'me' ? (names.mySub ?? null) : null,
  }
  const duplicate = !budget && taken.has(keyOf(next))
  const touch =
    <V,>(set: (v: V) => void) =>
    (v: V) => {
      setTouched(true)
      set(v)
    }
  return (
    <Sheet
      open
      title={
        budget
          ? budget.category_id
            ? names.categoryName(budget.category_id)
            : t('bookSettings.budget.whole')
          : t('bookSettings.budget.add')
      }
      onClose={onClose}
      dirty={touched}
      footer={
        <>
          {onDelete ? (
            <Button variant="danger" disabled={busy} onClick={onDelete} data-testid="budget-delete">
              {t('common.delete')}
            </Button>
          ) : null}
          <Button
            variant="primary"
            block
            disabled={busy || duplicate || !amount || amount.minor <= 0}
            onClick={() => amount && onSave({ ...next, amount, rollover }, following)}
            data-testid="budget-save"
          >
            {t('common.save')}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-4">
        <MoneyInput
          label={t('bookSettings.budget.amount')}
          value={amount}
          currency={budget?.amount.currency ?? names.household?.base_currency ?? 'JPY'}
          onChange={touch(setAmount)}
          testId="budget-amount"
        />
        {budget ? null : (
          <>
            <CategorySelect
              id="budget-category"
              data-testid="budget-category"
              label={t('book.field.category')}
              names={names}
              flows={['expense', 'non_consumption']}
              empty={t('bookSettings.budget.whole')}
              value={category}
              onChange={touch(setCategory)}
              hint={duplicate ? t('bookSettings.budget.duplicate') : undefined}
            />
            <Segmented
              label={t('bookSettings.budget.owner')}
              value={owner}
              options={[
                { key: 'shared', label: t('book.ours') },
                { key: 'me', label: t('book.me') },
              ]}
              onChange={touch(setOwner)}
              testId="budget-owner"
            />
          </>
        )}
        <Field
          label={t('bookSettings.budget.rollover')}
          htmlFor="budget-rollover"
          hint={t(`bookSettings.budget.rolloverHint.${rollover}`)}
        >
          <Select
            id="budget-rollover"
            data-testid="budget-rollover"
            value={rollover}
            onChange={(e) => touch(setRollover)(e.target.value as Rollover)}
          >
            {ROLLOVERS.map((r) => (
              <option key={r} value={r}>
                {t(`bookSettings.budget.rollovers.${r}`)}
              </option>
            ))}
          </Select>
        </Field>
        <label className="flex min-h-12 items-center gap-3 text-sub">
          <input
            type="checkbox"
            checked={following}
            onChange={(e) => touch(setFollowing)(e.target.checked)}
            className="h-5 w-5 shrink-0 accent-brand"
            data-testid="budget-following"
          />
          {t('bookSettings.budget.following')}
        </label>
      </div>
    </Sheet>
  )
}
