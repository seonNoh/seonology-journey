import { useId, useRef, type FormEvent, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Icon } from '@/components/Icon'
import { Button } from '@/components/ui'

/** 이름과 값 한 줄. 고칠 수 있으면 누른 자리에서 입력으로 바뀐다 */
export function EditRow({
  label,
  value,
  field,
  open,
  onOpen,
  editor,
}: {
  label: string
  value: ReactNode
  field: string
  open: boolean
  /** 없으면 고칠 수 없는 칸 */
  onOpen?: () => void
  /** 열었을 때 값 아래에 그릴 입력 */
  editor?: ReactNode
}) {
  const { t } = useTranslation()
  return (
    <div className="flex flex-col gap-3 py-2" data-testid={`field-${field}`}>
      <div className="flex min-h-12 items-center gap-3">
        <span className="w-20 shrink-0 text-sub text-muted">{label}</span>
        <div className="min-w-0 flex-1 text-body text-text" data-testid={`value-${field}`}>
          {value}
        </div>
        {onOpen && !open ? (
          <button
            type="button"
            onClick={onOpen}
            aria-label={t('book.detail.edit', { field: label })}
            data-testid={`edit-${field}`}
            className="motion-press flex h-12 w-12 shrink-0 items-center justify-center rounded-pill text-text-sub hover:bg-bg-weak active:bg-bg-soft"
          >
            <Icon name="pencil" size={20} />
          </button>
        ) : null}
      </div>
      {open ? editor : null}
    </div>
  )
}

export interface EditorShell {
  busy: boolean
  /** 상대가 같은 칸을 먼저 고쳤다. 위의 값은 이미 최신 값이다 */
  conflict: boolean
  onCancel: () => void
}

export function EditorForm({
  busy,
  conflict,
  onCancel,
  ready,
  onSave,
  children,
}: EditorShell & { ready: boolean; onSave: () => void; children: ReactNode }) {
  const { t } = useTranslation()
  const id = useId()
  const form = useRef<HTMLFormElement>(null)
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (ready && !busy) onSave()
  }
  return (
    <form
      ref={form}
      noValidate
      onSubmit={submit}
      onKeyDown={(e) => {
        if (e.key === 'Escape') onCancel()
      }}
      aria-describedby={conflict ? id : undefined}
      className="flex flex-col gap-4 rounded-button bg-bg-weak p-4"
      data-testid="field-editor"
    >
      {children}
      {conflict ? (
        <p id={id} role="alert" className="flex items-start gap-2 text-sub text-error">
          <Icon name="triangle-alert" size={16} className="mt-0.5" />
          {t('book.detail.conflict')}
        </p>
      ) : null}
      <div className="flex justify-end gap-2">
        <Button size="sm" variant="ghost" onClick={onCancel} data-testid="field-cancel">
          {conflict ? t('book.detail.keepTheirs') : t('common.cancel')}
        </Button>
        <Button
          size="sm"
          variant="primary"
          type="submit"
          disabled={busy || !ready}
          data-testid="field-save"
        >
          {conflict ? t('book.detail.saveMine') : t('common.save')}
        </Button>
      </div>
    </form>
  )
}
