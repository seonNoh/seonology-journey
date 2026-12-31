import type { KeyboardEvent } from 'react'

export interface TabItem<K extends string> {
  key: K
  label: string
  testId?: string
  /** 이 탭이 보여 주는 영역의 id */
  panelId?: string
}

/** 밑줄 탭. 좌우 화살표, Home, End로 옮긴다 */
export function Tabs<K extends string>({
  items,
  value,
  onChange,
  label,
  className = '',
}: {
  items: readonly TabItem<K>[]
  value: K
  onChange: (key: K) => void
  label: string
  className?: string
}) {
  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    const at = items.findIndex((i) => i.key === value)
    const next = { ArrowRight: at + 1, ArrowLeft: at - 1, Home: 0, End: items.length - 1 }[e.key]
    if (next === undefined) return
    e.preventDefault()
    const i = (next + items.length) % items.length
    onChange(items[i].key)
    e.currentTarget.querySelectorAll<HTMLElement>('[role=tab]')[i]?.focus()
  }
  return (
    <div
      role="tablist"
      aria-label={label}
      onKeyDown={onKeyDown}
      className={`scroll-x flex border-b border-line ${className}`}
    >
      {items.map((i) => {
        const on = i.key === value
        return (
          <button
            key={i.key}
            type="button"
            role="tab"
            aria-selected={on}
            aria-controls={i.panelId}
            tabIndex={on ? 0 : -1}
            data-testid={i.testId}
            onClick={() => onChange(i.key)}
            className={`motion-press min-h-12 min-w-12 flex-1 whitespace-nowrap border-b-2 px-3 text-body ${
              on
                ? 'border-brand-text font-semibold text-brand-text'
                : 'border-transparent text-text-sub hover:text-text'
            }`}
          >
            {i.label}
          </button>
        )
      })}
    </div>
  )
}
