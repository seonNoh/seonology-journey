import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useCategoryRuleMutations, useCategoryRules } from '@/api/ledger'
import type { CategoryRule, LedgerScope } from '@/api/types'
import { uuid7 } from '@/api/uuid7'
import { Card } from '@/components/Card'
import { ConfirmDialog } from '@/components/ConfirmDialog'
import { Icon } from '@/components/Icon'
import { ListRow } from '@/components/ListRow'
import { Sheet } from '@/components/Sheet'
import { useToast } from '@/components/Toast'
import {
  Button,
  EmptyState,
  ErrorNotice,
  Field,
  Input,
  Select,
  Skeleton,
  Toggle,
} from '@/components/ui'
import { errorText, useErrorReporter } from '@/hooks/useErrorReporter'
import { CategorySelect } from '../fields'
import { Section } from '../LedgerFrame'
import type { LedgerNames } from '../names'

const FIELDS = ['merchant', 'item', 'reg_no'] as const
const OPERATORS = ['equals', 'prefix', 'contains'] as const

export function RulesTab({ names }: { names: LedgerNames }) {
  const { t } = useTranslation()
  const rules = useCategoryRules()
  const [editing, setEditing] = useState<CategoryRule | 'new' | null>(null)
  return (
    <Section
      id="rules"
      title={t('bookSettings.tabs.rules')}
      action={
        <Button size="sm" onClick={() => setEditing('new')} data-testid="rule-add">
          {t('bookSettings.rule.add')}
        </Button>
      }
    >
      <p className="text-sub text-muted">{t('bookSettings.rule.hint')}</p>
      {rules.isLoading ? (
        <Skeleton className="h-40" />
      ) : rules.error && !rules.data ? (
        <ErrorNotice
          text={errorText(t, rules.error)}
          onRetry={() => void rules.refetch()}
          retryLabel={t('common.retry')}
        />
      ) : rules.data?.length ? (
        <Card padded={false} className="divide-y divide-line">
          {rules.data.map((r) => (
            <ListRow
              key={r.id}
              onClick={() => setEditing(r)}
              icon={names.iconOf(r.category_id)}
              title={r.value}
              subtitle={[
                `${t(`bookSettings.rule.fields.${r.field}`)} ${t(`bookSettings.rule.operators.${r.operator}`)}`,
                names.categoryName(r.category_id),
                r.source === 'learned' ? t('bookSettings.rule.learned') : null,
                r.enabled ? null : t('bookSettings.rule.off'),
              ]
                .filter(Boolean)
                .join(' · ')}
              trailing={
                <span className="inline-flex items-center gap-1 align-middle text-sub text-muted">
                  {t('bookSettings.rule.hits', { n: r.hits })}
                  <Icon name="chevron-right" size={20} className="text-icon-soft" />
                </span>
              }
              testId="rule-row"
            />
          ))}
        </Card>
      ) : (
        <EmptyState title={t('bookSettings.rule.empty')} />
      )}
      {editing ? (
        <RuleSheet
          key={editing === 'new' ? 'new' : editing.id}
          rule={editing === 'new' ? null : editing}
          names={names}
          onClose={() => setEditing(null)}
        />
      ) : null}
    </Section>
  )
}

function RuleSheet({
  rule,
  names,
  onClose,
}: {
  rule: CategoryRule | null
  names: LedgerNames
  onClose: () => void
}) {
  const { t } = useTranslation()
  const { notify } = useToast()
  const report = useErrorReporter()
  const { create, patch, remove } = useCategoryRuleMutations()
  const [id] = useState(() => rule?.id ?? uuid7())
  const [touched, setTouched] = useState(false)
  const [asking, setAsking] = useState(false)
  const [f, setF] = useState({
    field: rule?.field ?? ('merchant' as CategoryRule['field']),
    operator: rule?.operator ?? ('equals' as CategoryRule['operator']),
    value: rule?.value ?? '',
    category: rule?.category_id ?? '',
    scope: rule?.scope ?? ('' as LedgerScope | ''),
    enabled: rule?.enabled ?? true,
    past: false,
  })
  const set = (next: Partial<typeof f>) => {
    setTouched(true)
    setF((old) => ({ ...old, ...next }))
  }
  const busy = create.isPending || patch.isPending || remove.isPending
  const fail = (e: unknown) => {
    if (report(e, 'rule') === 'conflict') onClose()
  }
  const submit = async () => {
    const shared = {
      operator: f.operator,
      value: f.value.trim(),
      category_id: f.category,
      scope: f.scope || null,
    }
    try {
      if (rule)
        await patch.mutateAsync({
          id,
          body: { version: rule.version, ...shared, enabled: f.enabled },
        })
      else await create.mutateAsync({ id, field: f.field, ...shared, apply_to_past: f.past })
      notify(t('bookSettings.saved'), 'ok')
      onClose()
    } catch (e) {
      fail(e)
    }
  }
  const drop = async () => {
    setAsking(false)
    try {
      await remove.mutateAsync(id)
      notify(t('bookSettings.rule.deleted'), 'ok')
      onClose()
    } catch (e) {
      fail(e)
    }
  }
  return (
    <Sheet
      open
      title={t(rule ? 'bookSettings.rule.edit' : 'bookSettings.rule.add')}
      onClose={onClose}
      dirty={touched}
      footer={
        <>
          {rule ? (
            <Button
              variant="danger"
              disabled={busy}
              onClick={() => setAsking(true)}
              data-testid="rule-delete"
            >
              {t('common.delete')}
            </Button>
          ) : null}
          <Button
            variant="primary"
            block
            disabled={busy || !f.value.trim() || !f.category}
            onClick={() => void submit()}
            data-testid="rule-save"
          >
            {t('common.save')}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-4">
        <div className="grid grid-cols-2 gap-3">
          <Field label={t('bookSettings.rule.field')} htmlFor="rule-field">
            <Select
              id="rule-field"
              disabled={!!rule}
              value={f.field}
              onChange={(e) => set({ field: e.target.value as CategoryRule['field'] })}
            >
              {FIELDS.map((x) => (
                <option key={x} value={x}>
                  {t(`bookSettings.rule.fields.${x}`)}
                </option>
              ))}
            </Select>
          </Field>
          <Field label={t('bookSettings.rule.operator')} htmlFor="rule-operator">
            <Select
              id="rule-operator"
              value={f.operator}
              onChange={(e) => set({ operator: e.target.value as CategoryRule['operator'] })}
            >
              {OPERATORS.map((x) => (
                <option key={x} value={x}>
                  {t(`bookSettings.rule.operators.${x}`)}
                </option>
              ))}
            </Select>
          </Field>
        </div>
        <Field label={t('bookSettings.rule.value')} htmlFor="rule-value">
          <Input
            id="rule-value"
            data-testid="rule-value"
            value={f.value}
            onChange={(e) => set({ value: e.target.value })}
          />
        </Field>
        <CategorySelect
          id="rule-category"
          data-testid="rule-category"
          label={t('book.field.category')}
          names={names}
          empty={f.category ? undefined : t('book.choose')}
          value={f.category}
          onChange={(v) => set({ category: v })}
        />
        <Field label={t('book.field.shares')} htmlFor="rule-scope">
          <Select
            id="rule-scope"
            value={f.scope}
            onChange={(e) => set({ scope: e.target.value as LedgerScope | '' })}
          >
            <option value="">{t('bookSettings.rule.anyScope')}</option>
            <option value="shared">{t('book.ours')}</option>
            <option value="personal">{t('bookSettings.rule.personal')}</option>
          </Select>
        </Field>
        {rule ? (
          <div className="flex items-center justify-between gap-3">
            <span className="text-body">{t('bookSettings.rule.enabled')}</span>
            <Toggle
              checked={f.enabled}
              onChange={(v) => set({ enabled: v })}
              label={t('bookSettings.rule.enabled')}
            />
          </div>
        ) : f.field === 'merchant' ? (
          <label className="flex min-h-12 items-center gap-3 text-sub">
            <input
              type="checkbox"
              checked={f.past}
              onChange={(e) => set({ past: e.target.checked })}
              className="h-5 w-5 shrink-0 accent-brand"
              data-testid="rule-past"
            />
            {t('bookSettings.rule.past')}
          </label>
        ) : null}
      </div>
      <ConfirmDialog
        open={asking}
        tone="danger"
        title={t('bookSettings.rule.askDelete')}
        message={t('bookSettings.rule.askDeleteBody')}
        confirmLabel={t('common.delete')}
        cancelLabel={t('common.cancel')}
        onConfirm={() => void drop()}
        onCancel={() => setAsking(false)}
      />
    </Sheet>
  )
}
