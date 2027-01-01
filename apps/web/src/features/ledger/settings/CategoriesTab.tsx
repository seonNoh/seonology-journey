import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useLedgerCategoryMutations } from '@/api/ledger'
import type { CategoryFlow, LedgerCategory } from '@/api/types'
import { uuid7 } from '@/api/uuid7'
import { Card } from '@/components/Card'
import { Chip } from '@/components/Chip'
import { Icon } from '@/components/Icon'
import { ListRow } from '@/components/ListRow'
import { categoryIcon } from '@/components/moreIcons'
import { Sheet } from '@/components/Sheet'
import { useToast } from '@/components/Toast'
import { Button, Field, Input, Select, Toggle } from '@/components/ui'
import { useErrorReporter } from '@/hooks/useErrorReporter'
import { FLOWS } from '../fields'
import { Section } from '../LedgerFrame'
import type { LedgerNames } from '../names'
import { Segmented } from '../Segmented'

/** 고를 수 있는 아이콘. 기본 분류가 쓰는 이름과 같다 */
const ICONS = [
  'tag',
  'utensils',
  'shopping-basket',
  'wine',
  'house',
  'wrench',
  'lightbulb',
  'sofa',
  'shirt',
  'heart-pulse',
  'train-front',
  'car',
  'smartphone',
  'graduation-cap',
  'clapperboard',
  'repeat',
  'plane',
  'bed-double',
  'ticket',
  'gift',
  'scissors',
  'users',
  'wallet',
  'shield',
  'percent',
  'landmark',
  'banknote',
  'briefcase-business',
  'coins',
  'circle-ellipsis',
] as const

export function CategoriesTab({ names }: { names: LedgerNames }) {
  const { t } = useTranslation()
  const [archived, setArchived] = useState(false)
  const [editing, setEditing] = useState<LedgerCategory | 'new' | null>(null)
  const rows = names.categories.filter((c) => archived || !c.archived_at)
  return (
    <Section
      id="categories"
      title={t('bookSettings.tabs.categories')}
      action={
        <Button size="sm" onClick={() => setEditing('new')} data-testid="category-add">
          {t('bookSettings.category.add')}
        </Button>
      }
    >
      <Chip className="self-start" selected={archived} onClick={() => setArchived((v) => !v)}>
        {t('bookSettings.category.showArchived')}
      </Chip>
      {FLOWS.map((flow) => {
        const all = rows.filter((c) => c.flow === flow)
        const roots = all.filter((c) => !all.some((p) => p.id === c.parent_id))
        if (all.length === 0) return null
        return (
          <div key={flow} className="flex flex-col gap-2">
            <h3 className="text-sub font-semibold text-text-sub">{t(`book.flow.${flow}`)}</h3>
            <Card padded={false} className="divide-y divide-line">
              {roots
                .flatMap((r) => [r, ...all.filter((c) => c.parent_id === r.id)])
                .map((c) => (
                  <ListRow
                    key={c.id}
                    onClick={() => setEditing(c)}
                    leading={
                      <span
                        className={`flex h-10 w-10 shrink-0 items-center justify-center rounded-input bg-bg-weak text-text-sub ${
                          roots.includes(c) ? '' : 'ml-6'
                        }`}
                      >
                        <Icon name={categoryIcon(c.icon)} size={20} />
                      </span>
                    }
                    title={names.categoryName(c.id)}
                    trailing={
                      <span className="inline-flex items-center gap-1 align-middle text-sub text-muted">
                        {c.archived_at
                          ? t('bookSettings.category.archived')
                          : c.cost_type === 'fixed'
                            ? t('bookSettings.category.fixed')
                            : null}
                        <Icon name="chevron-right" size={20} className="text-icon-soft" />
                      </span>
                    }
                    testId="category-row"
                  />
                ))}
            </Card>
          </div>
        )
      })}
      {editing ? (
        <CategorySheet
          key={editing === 'new' ? 'new' : editing.id}
          category={editing === 'new' ? null : editing}
          names={names}
          onClose={() => setEditing(null)}
        />
      ) : null}
    </Section>
  )
}

function CategorySheet({
  category,
  names,
  onClose,
}: {
  category: LedgerCategory | null
  names: LedgerNames
  onClose: () => void
}) {
  const { t } = useTranslation()
  const { notify } = useToast()
  const report = useErrorReporter()
  const { create, patch } = useLedgerCategoryMutations()
  const [id] = useState(() => category?.id ?? uuid7())
  const [touched, setTouched] = useState(false)
  const [f, setF] = useState({
    name_ko: category?.name_ko ?? '',
    name_ja: category?.name_ja ?? '',
    flow: category?.flow ?? ('expense' as CategoryFlow),
    parent: category?.parent_id ?? '',
    cost: category?.cost_type ?? ('variable' as LedgerCategory['cost_type']),
    icon: category?.icon ?? 'tag',
    archived: !!category?.archived_at,
  })
  const set = (next: Partial<typeof f>) => {
    setTouched(true)
    setF((old) => ({ ...old, ...next }))
  }
  // 분류는 두 단계까지이다
  const parents = names.categories.filter(
    (c) => !c.parent_id && !c.archived_at && c.flow === f.flow,
  )
  const [ko, ja] = [f.name_ko.trim(), f.name_ja.trim()]
  const submit = async () => {
    // 한 언어만 넣으면 다른 언어에도 같은 이름을 쓴다
    const shared = {
      name_ko: ko || ja,
      name_ja: ja || ko,
      cost_type: f.cost,
      icon: f.icon,
    }
    try {
      if (category)
        await patch.mutateAsync({
          id,
          body: {
            version: category.version,
            ...shared,
            ...(f.archived === !!category.archived_at ? {} : { archived: f.archived }),
          },
        })
      else
        await create.mutateAsync({
          id,
          // 코드는 화면에 보이지 않고 겹치지만 않으면 된다
          code: `custom.${id.slice(-12)}`,
          flow: f.flow,
          parent_id: f.parent || null,
          ...shared,
        })
      notify(t('bookSettings.saved'), 'ok')
      onClose()
    } catch (e) {
      if (report(e, 'category') === 'conflict') onClose()
    }
  }
  return (
    <Sheet
      open
      title={category ? names.categoryName(category.id) : t('bookSettings.category.add')}
      onClose={onClose}
      dirty={touched}
      footer={
        <Button
          variant="primary"
          block
          disabled={(!ko && !ja) || create.isPending || patch.isPending}
          onClick={() => void submit()}
          data-testid="category-save"
        >
          {t('common.save')}
        </Button>
      }
    >
      <div className="flex flex-col gap-4">
        <Field label={t('bookSettings.category.nameKo')} htmlFor="category-ko">
          <Input
            id="category-ko"
            data-testid="category-ko"
            lang="ko"
            value={f.name_ko}
            onChange={(e) => set({ name_ko: e.target.value })}
          />
        </Field>
        <Field label={t('bookSettings.category.nameJa')} htmlFor="category-ja">
          <Input
            id="category-ja"
            data-testid="category-ja"
            lang="ja"
            value={f.name_ja}
            onChange={(e) => set({ name_ja: e.target.value })}
          />
        </Field>
        {category ? null : (
          <>
            <Field label={t('book.field.type')} htmlFor="category-flow">
              <Select
                id="category-flow"
                value={f.flow}
                onChange={(e) => set({ flow: e.target.value as CategoryFlow, parent: '' })}
              >
                {FLOWS.map((x) => (
                  <option key={x} value={x}>
                    {t(`book.flow.${x}`)}
                  </option>
                ))}
              </Select>
            </Field>
            <Field label={t('bookSettings.category.parent')} htmlFor="category-parent">
              <Select
                id="category-parent"
                data-testid="category-parent"
                value={f.parent}
                onChange={(e) => set({ parent: e.target.value })}
              >
                <option value="">{t('bookSettings.category.noParent')}</option>
                {parents.map((c) => (
                  <option key={c.id} value={c.id}>
                    {names.categoryName(c.id)}
                  </option>
                ))}
              </Select>
            </Field>
          </>
        )}
        <Segmented
          label={t('bookSettings.category.cost')}
          value={f.cost}
          options={[
            { key: 'variable', label: t('bookSettings.category.variable') },
            { key: 'fixed', label: t('bookSettings.category.fixed') },
          ]}
          onChange={(cost) => set({ cost })}
        />
        <fieldset className="m-0 border-0 p-0">
          <legend className="pb-1 text-sub font-medium text-text-sub">
            {t('bookSettings.category.icon')}
          </legend>
          <div className="grid grid-cols-6 gap-2 sm:grid-cols-10">
            {ICONS.map((name, i) => (
              <button
                key={name}
                type="button"
                aria-pressed={f.icon === name}
                aria-label={t('bookSettings.category.iconNo', { n: i + 1 })}
                onClick={() => set({ icon: name })}
                className={`motion-press flex h-12 items-center justify-center rounded-input border ${
                  f.icon === name
                    ? 'border-brand-text bg-brand-weak text-brand-text'
                    : 'border-line text-text-sub hover:bg-bg-weak'
                }`}
              >
                <Icon name={categoryIcon(name)} size={20} />
              </button>
            ))}
          </div>
        </fieldset>
        {category ? (
          <div className="flex items-center justify-between gap-3">
            <div className="min-w-0">
              <p className="text-body">{t('bookSettings.category.archived')}</p>
              <p className="text-sub text-muted">{t('bookSettings.category.archiveHint')}</p>
            </div>
            <Toggle
              checked={f.archived}
              onChange={(v) => set({ archived: v })}
              label={t('bookSettings.category.archived')}
            />
          </div>
        ) : null}
      </div>
    </Sheet>
  )
}
