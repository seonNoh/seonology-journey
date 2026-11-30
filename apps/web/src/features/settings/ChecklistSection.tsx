import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useChecklistMutations, useChecklists } from '@/api/hooks'
import type { ChecklistGroup } from '@/api/types'
import { checkmark } from 'ionicons/icons'
import { Icon } from '@/components/Icon'
import { Button, EmptyState, Input, Pill, Spinner } from '@/components/ui'
import { useErrorReporter } from '@/hooks/useErrorReporter'

const GROUPS: ChecklistGroup[] = ['packing', 'booking', 'todo', 'shopping']

/** 준비물·예약 체크리스트 */
export function ChecklistSection({ tripId }: { tripId: string }) {
  const { t } = useTranslation()
  const report = useErrorReporter()
  const q = useChecklists(tripId)
  const { create, patch, remove } = useChecklistMutations(tripId)
  const [group, setGroup] = useState<ChecklistGroup>('packing')
  const [title, setTitle] = useState('')
  const items = (q.data ?? [])
    .filter((c) => c.group_name === group)
    .sort((a, b) => a.sort_order - b.sort_order)

  const add = async () => {
    if (!title.trim()) return
    try {
      await create.mutateAsync({ group_name: group, title: title.trim() })
      setTitle('')
    } catch (e) {
      report(e, 'checklist')
    }
  }

  return (
    <section
      aria-labelledby="sec-check"
      className="flex flex-col gap-4 border-t border-line pt-6"
      data-testid="checklist-section"
    >
      <h2 id="sec-check" className="text-head font-medium lg:text-h2">
        {t('checklist.title')}
      </h2>
      <div className="scroll-x flex gap-1" role="tablist">
        {GROUPS.map((g) => (
          <Pill
            key={g}
            active={group === g}
            onClick={() => setGroup(g)}
            role="tab"
            aria-selected={group === g}
            data-testid={`check-group-${g}`}
          >
            {t(`checklist.group.${g}`)}
            <span className="font-mono text-caption text-gray-80">
              {(q.data ?? []).filter((c) => c.group_name === g).length}
            </span>
          </Pill>
        ))}
      </div>
      <form
        className="flex gap-2"
        onSubmit={(e) => {
          e.preventDefault()
          void add()
        }}
      >
        <Input
          value={title}
          onChange={(e) => setTitle(e.target.value)}
          placeholder={t('checklist.placeholder')}
          aria-label={t('checklist.placeholder')}
          data-testid="check-input"
        />
        <Button variant="outline" type="submit" data-testid="check-add">
          {t('checklist.add')}
        </Button>
      </form>
      {q.isLoading ? (
        <Spinner label={t('common.loading')} />
      ) : items.length === 0 ? (
        <EmptyState title={t('checklist.empty')} />
      ) : (
        <ul className="divide-y divide-line border-y border-line" data-testid="check-list">
          {items.map((c) => (
            <li key={c.id} className="flex min-h-[50px] items-center justify-between gap-2">
              <button
                type="button"
                role="checkbox"
                aria-checked={c.is_checked}
                onClick={() =>
                  patch.mutate(
                    { id: c.id, body: { version: c.version, is_checked: !c.is_checked } },
                    { onError: (e) => report(e, 'checklist') },
                  )
                }
                className="flex min-h-[50px] flex-1 items-center gap-3 text-left"
              >
                <span
                  aria-hidden
                  className={`flex h-5 w-5 shrink-0 items-center justify-center rounded border text-[12px] ${c.is_checked ? 'border-primary bg-primary text-on-primary' : 'border-caption bg-white'}`}
                >
                  {c.is_checked ? <Icon src={checkmark} strokeWidth={48} /> : null}
                </span>
                <span className={c.is_checked ? 'text-gray-80 line-through' : ''}>{c.title}</span>
              </button>
              <Button
                size="sm"
                onClick={() => remove.mutate(c.id, { onError: (e) => report(e, 'checklist') })}
                aria-label={`${t('common.delete')} ${c.title}`}
              >
                {t('common.delete')}
              </Button>
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}
