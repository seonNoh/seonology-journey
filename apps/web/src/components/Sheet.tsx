import { useEffect, useRef, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Icon } from './Icon'
import { close as closeIcon } from 'ionicons/icons'

interface SheetProps {
  open: boolean
  title: string
  onClose: () => void
  children: ReactNode
  footer?: ReactNode
  /** 폭이 넓은 내용(경로 검색 결과 등)용 */
  wide?: boolean
}

/**
 * 모바일: 좌·우·하단 16px 여백의 인셋 바텀시트(반경 16px, mobilekit _actionsheet.scss `.offcanvas.action-sheet.inset`).
 * 데스크톱: 가운데 모달(반경 24px).
 */
export function Sheet({ open, title, onClose, children, footer, wide }: SheetProps) {
  const { t } = useTranslation()
  const ref = useRef<HTMLDivElement>(null)
  const lastFocus = useRef<Element | null>(null)

  useEffect(() => {
    if (!open) return
    lastFocus.current = document.activeElement
    const el = ref.current
    el?.querySelector<HTMLElement>('input,select,textarea,button:not([data-sheet-close])')?.focus()
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose()
      if (e.key === 'Tab' && el) {
        const f = Array.from(
          el.querySelectorAll<HTMLElement>(
            'a[href],button:not(:disabled),input:not(:disabled),select:not(:disabled),textarea:not(:disabled),[tabindex]:not([tabindex="-1"])',
          ),
        )
        if (f.length === 0) return
        const first = f[0]
        const last = f[f.length - 1]
        if (e.shiftKey && document.activeElement === first) {
          e.preventDefault()
          last.focus()
        } else if (!e.shiftKey && document.activeElement === last) {
          e.preventDefault()
          first.focus()
        }
      }
    }
    document.addEventListener('keydown', onKey)
    const prevOverflow = document.body.style.overflow
    document.body.style.overflow = 'hidden'
    return () => {
      document.removeEventListener('keydown', onKey)
      document.body.style.overflow = prevOverflow
      if (lastFocus.current instanceof HTMLElement) lastFocus.current.focus()
    }
  }, [open, onClose])

  if (!open) return null
  return (
    <div className="fixed inset-0 z-[9999]">
      <div className="absolute inset-0 bg-gray-100/40" onClick={onClose} aria-hidden />
      <div
        ref={ref}
        role="dialog"
        aria-modal="true"
        aria-label={title}
        className={`absolute inset-x-4 bottom-[calc(16px+env(safe-area-inset-bottom))] flex max-h-[calc(100dvh-72px)] flex-col overflow-hidden rounded-sheet border border-line bg-white lg:inset-x-auto lg:bottom-auto lg:left-1/2 lg:top-1/2 lg:max-h-[calc(100dvh-96px)] lg:-translate-x-1/2 lg:-translate-y-1/2 lg:rounded-modal ${
          wide ? 'lg:w-[760px]' : 'lg:w-[560px]'
        }`}
      >
        <header className="relative flex min-h-[36px] shrink-0 items-center justify-center border-b border-line px-5 py-0.5 lg:min-h-14">
          <h2 className="py-1.5 text-sub font-medium text-gray-100 lg:text-h2">{title}</h2>
          <button
            type="button"
            data-sheet-close
            onClick={onClose}
            aria-label={t('common.close')}
            className="absolute right-0 top-0.5 flex h-8 w-12 items-center justify-center text-[20px] text-caption hover:opacity-70 lg:top-3"
          >
            <Icon src={closeIcon} />
          </button>
        </header>
        <div className="min-h-0 flex-1 overflow-auto px-4 py-5">{children}</div>
        {footer ? (
          <footer className="flex shrink-0 gap-2 border-t border-line px-4 py-3">{footer}</footer>
        ) : null}
      </div>
    </div>
  )
}

/** 액션 시트의 목록 항목(최소 높이 50px) */
export function ActionItem({
  icon,
  label,
  onClick,
  tone,
  testId,
}: {
  icon?: string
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
      className={`flex min-h-[50px] w-full items-center gap-2.5 px-4 py-2.5 text-left text-body font-normal hover:bg-line/30 ${tone === 'danger' ? 'text-danger' : 'text-gray-100'}`}
    >
      {icon ? <Icon src={icon} className="h-6 w-6 text-[24px]" /> : null}
      {label}
    </button>
  )
}
