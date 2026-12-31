import { useEffect, useRef, useState, type KeyboardEvent } from 'react'
import { Icon, type IconName } from './Icon'
import { useLabel } from './labels'

export interface CaptureAction {
  key: string
  label: string
  icon: IconName
  onSelect: () => void
  testId?: string
}

/** 오른쪽 아래의 둥근 기록 버튼(56). 누르면 넘겨받은 동작이 펼쳐진다 */
export function CaptureFab({ actions }: { actions: CaptureAction[] }) {
  const label = useLabel()
  const [open, setOpen] = useState(false)
  const root = useRef<HTMLDivElement>(null)
  const trigger = useRef<HTMLButtonElement>(null)

  useEffect(() => {
    if (!open) return
    root.current?.querySelector<HTMLElement>('[role=menuitem]')?.focus()
    const onDown = (e: PointerEvent) => {
      if (!root.current?.contains(e.target as Node)) setOpen(false)
    }
    document.addEventListener('pointerdown', onDown)
    return () => document.removeEventListener('pointerdown', onDown)
  }, [open])

  if (actions.length === 0) return null

  const close = () => {
    setOpen(false)
    trigger.current?.focus()
  }
  const onKeyDown = (e: KeyboardEvent) => {
    if (e.key === 'Escape') return close()
    if (e.key === 'Tab') return setOpen(false)
    const items = Array.from(root.current?.querySelectorAll<HTMLElement>('[role=menuitem]') ?? [])
    const at = items.indexOf(document.activeElement as HTMLElement)
    const next = { ArrowDown: at + 1, ArrowUp: at - 1, Home: 0, End: items.length - 1 }[e.key]
    if (next === undefined) return
    e.preventDefault()
    items[(next + items.length) % items.length]?.focus()
  }

  return (
    <div
      ref={root}
      className="fixed bottom-[var(--float-bottom)] right-4 z-[998] flex flex-col items-end gap-3 sm:right-6"
    >
      {open ? (
        <div
          role="menu"
          aria-label={label('capture.open')}
          onKeyDown={onKeyDown}
          className="elevation-float flex min-w-[200px] animate-rise flex-col rounded-card bg-bg-raised p-2"
        >
          {actions.map((a) => (
            <button
              key={a.key}
              type="button"
              role="menuitem"
              tabIndex={-1}
              data-testid={a.testId}
              onClick={() => {
                close()
                a.onSelect()
              }}
              className="motion-press flex min-h-12 items-center gap-3 rounded-button px-3 text-left text-body hover:bg-bg-weak active:bg-bg-soft"
            >
              <Icon name={a.icon} size={24} />
              {a.label}
            </button>
          ))}
        </div>
      ) : null}
      <button
        ref={trigger}
        type="button"
        aria-haspopup="menu"
        aria-expanded={open}
        aria-label={label('capture.open')}
        data-testid="capture-fab"
        onClick={() => setOpen((v) => !v)}
        className="elevation-float motion-press flex h-14 w-14 items-center justify-center rounded-pill bg-brand text-brand-on hover:bg-brand-text"
      >
        <Icon name={open ? 'x' : 'plus'} size={24} />
      </button>
    </div>
  )
}
