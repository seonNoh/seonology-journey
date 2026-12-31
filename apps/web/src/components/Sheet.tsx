import { useRef, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { ConfirmDialog } from './ConfirmDialog'
import { Icon, type IconName } from './Icon'
import { useLabel } from './labels'
import { useModalLayer } from './modalLayer'

interface SheetProps {
  open: boolean
  title: string
  onClose: () => void
  children: ReactNode
  footer?: ReactNode
  /** 폭이 넓은 내용(경로 검색 결과 등)용 */
  wide?: boolean
  /** 저장하지 않은 내용이 있으면 바깥 누르기, Escape, 닫기 버튼, 뒤로 가기 때 먼저 묻는다 */
  dirty?: boolean
  confirmDiscardMessage?: string
}

/** 좁은 화면은 아래 시트, 640px 이상은 가운데 창. 둥글기 32 */
export function Sheet({
  open,
  title,
  onClose,
  children,
  footer,
  wide,
  dirty = false,
  confirmDiscardMessage,
}: SheetProps) {
  const { t } = useTranslation()
  const label = useLabel()
  const ref = useRef<HTMLDivElement>(null)
  const [asking, setAsking] = useState(false)
  if (!open && asking) setAsking(false)

  const requestClose = () => (dirty ? setAsking(true) : onClose())
  useModalLayer(open, ref, requestClose, 'input,select,textarea,button:not([data-sheet-close])')

  if (!open) return null
  return (
    <div className="fixed inset-0 z-[9999]">
      <div
        className="absolute inset-0 bg-scrim/40"
        onClick={requestClose}
        aria-hidden
        data-testid="sheet-backdrop"
      />
      <div
        ref={ref}
        role="dialog"
        aria-modal="true"
        aria-label={title}
        className={`elevation-float absolute inset-x-4 bottom-[calc(16px+var(--safe-bottom))] flex max-h-[calc(100dvh-72px)] flex-col overflow-hidden rounded-sheet bg-bg-raised sm:inset-x-auto sm:bottom-auto sm:left-1/2 sm:top-1/2 sm:max-h-[calc(100dvh-96px)] sm:max-w-[calc(100vw-32px)] sm:-translate-x-1/2 sm:-translate-y-1/2 ${
          wide ? 'sm:w-[760px]' : 'sm:w-[560px]'
        }`}
      >
        <header className="flex min-h-14 shrink-0 items-center justify-between gap-2 border-b border-line py-1 pl-4 pr-2">
          <h2 className="min-w-0 text-title">{title}</h2>
          <button
            type="button"
            data-sheet-close
            onClick={requestClose}
            aria-label={t('common.close')}
            className="motion-press flex h-12 w-12 shrink-0 items-center justify-center rounded-pill text-muted hover:bg-bg-weak active:bg-bg-soft"
          >
            <Icon name="x" size={24} />
          </button>
        </header>
        <div className="min-h-0 flex-1 overflow-auto px-4 py-5">{children}</div>
        {footer ? (
          <footer className="flex shrink-0 gap-2 border-t border-line px-4 py-3">{footer}</footer>
        ) : null}
      </div>
      <ConfirmDialog
        open={asking}
        tone="danger"
        title={label('discard.title')}
        message={confirmDiscardMessage ?? label('discard.message')}
        confirmLabel={label('discard.confirm')}
        cancelLabel={label('discard.cancel')}
        onCancel={() => setAsking(false)}
        onConfirm={() => {
          setAsking(false)
          onClose()
        }}
      />
    </div>
  )
}

/** 액션 시트의 목록 항목 */
export function ActionItem({
  icon,
  label,
  onClick,
  tone,
  testId,
}: {
  icon?: IconName
  label: string
  onClick: () => void
  tone?: 'danger'
  testId?: string
}) {
  return (
    <button
      type="button"
      data-testid={testId}
      onClick={onClick}
      className={`motion-press flex min-h-14 w-full items-center gap-3 px-4 py-2 text-left text-body hover:bg-bg-weak active:bg-bg-soft ${tone === 'danger' ? 'text-error' : 'text-text'}`}
    >
      {icon ? <Icon name={icon} size={24} /> : null}
      {label}
    </button>
  )
}
