import { useId, useRef } from 'react'
import { createPortal } from 'react-dom'
import { useModalLayer } from './modalLayer'
import { Button } from './ui'

interface ConfirmDialogProps {
  open: boolean
  title: string
  message?: string
  confirmLabel: string
  cancelLabel: string
  onConfirm: () => void
  onCancel: () => void
  tone?: 'danger'
}

/** 되돌릴 수 없는 일을 하기 전에 묻는 창. 처음 초점은 취소 버튼에 둔다 */
export function ConfirmDialog({
  open,
  title,
  message,
  confirmLabel,
  cancelLabel,
  onConfirm,
  onCancel,
  tone,
}: ConfirmDialogProps) {
  const ref = useRef<HTMLDivElement>(null)
  const id = useId()
  useModalLayer(open, ref, onCancel, '[data-confirm-cancel]')
  if (!open) return null
  return createPortal(
    <div className="fixed inset-0 z-[10001] flex items-center justify-center p-4">
      <div className="absolute inset-0 bg-scrim/40" onClick={onCancel} aria-hidden />
      <div
        ref={ref}
        role="alertdialog"
        aria-modal="true"
        aria-labelledby={`${id}-title`}
        aria-describedby={message ? `${id}-message` : undefined}
        data-testid="confirm-dialog"
        className="elevation-float relative flex max-h-full w-full max-w-[400px] animate-rise flex-col gap-6 overflow-auto rounded-card bg-bg-raised p-6"
      >
        <div className="flex flex-col gap-2">
          <h2 id={`${id}-title`} className="text-title">
            {title}
          </h2>
          {message ? (
            <p id={`${id}-message`} className="text-body text-muted">
              {message}
            </p>
          ) : null}
        </div>
        <div className="flex flex-wrap justify-end gap-2">
          <Button data-confirm-cancel onClick={onCancel} data-testid="confirm-cancel">
            {cancelLabel}
          </Button>
          <Button
            variant={tone === 'danger' ? 'danger' : 'primary'}
            onClick={onConfirm}
            data-testid="confirm-ok"
          >
            {confirmLabel}
          </Button>
        </div>
      </div>
    </div>,
    document.body,
  )
}
