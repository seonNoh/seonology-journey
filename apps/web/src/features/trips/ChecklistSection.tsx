import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useChecklistMutations, useChecklists } from '@/api/hooks'
import type { ChecklistGroup } from '@/api/types'
import { Icon } from '@/components/Icon'
import { Button, EmptyState, Input, Pill, Spinner } from '@/components/ui'
import { useErrorReporter } from '@/hooks/useErrorReporter'
import { useDeferredDelete, useDeletedIds } from './deferredDelete'

const GROUPS: ChecklistGroup[] = ['packing', 'booking', 'todo', 'shopping']

/** 준비물, 예약, 할 일, 쇼핑 목록. 삭제는 5초 안에 되돌릴 수 있다 */
export function ChecklistSection({ tripId }: { tripId: string }) {
  const { t } = useTranslation()
  const report = useErrorReporter()
  const q = useChecklists(tripId)
  const { create, patch, remove } = useChecklistMutations(tripId)
  const [group, setGroup] = useState<ChecklistGroup>('packing')
  const [title, setTitle] = useState('')
  const deleteLater = useDeferredDelete()
  const deleted = useDeletedIds()
  const all = (q.data ?? []).filter((c) => !deleted.has(c.id))
  const items = all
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
      className="flex flex-col gap-4"
      data-testid="checklist-section"
    >
      <h2 id="sec-check" className="text-title font-medium">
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
            <span className="text-caption tabular-nums">
              {all.filter((c) => c.group_name === g).length}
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
                  className={`flex h-5 w-5 shrink-0 items-center justify-center rounded-cell border ${c.is_checked ? 'border-brand-text bg-brand-text text-brand-on' : 'border-line-strong bg-bg'}`}
                >
                  {c.is_checked ? <Icon name="check" size={16} /> : null}
                </span>
                <span className={c.is_checked ? 'text-muted line-through' : ''}>{c.title}</span>
              </button>
              <Button
                size="sm"
                onClick={() =>
                  deleteLater({
                    kind: 'checklist',
                    id: c.id,
                    message: t('checklist.deleted'),
                    commit: remove.mutateAsync,
                  })
                }
                aria-label={`${t('common.delete')} ${c.title}`}
                data-testid="check-delete"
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
