import type { ReactNode } from 'react'
import { Link } from 'react-router'
import { Icon, type IconName } from './Icon'

interface ListRowProps {
  title: ReactNode
  /** 있으면 두 줄(76), 없으면 한 줄(48) */
  subtitle?: ReactNode
  /** 앞 타일의 아이콘 */
  icon?: IconName
  /** 아이콘 대신 앞에 둘 내용(사진 등) */
  leading?: ReactNode
  /** 오른쪽 끝. 금액은 같은 폭 숫자로 오른쪽을 맞춘다 */
  trailing?: ReactNode
  to?: string
  onClick?: () => void
  selected?: boolean
  testId?: string
  className?: string
}

export function ListRow({
  title,
  subtitle,
  icon,
  leading,
  trailing,
  to,
  onClick,
  selected,
  testId,
  className = '',
}: ListRowProps) {
  const cls = `flex w-full items-center gap-3 px-4 text-left ${subtitle ? 'min-h-[76px] py-3' : 'min-h-12 py-1'} ${
    to || onClick ? 'motion-press hover:bg-bg-weak active:bg-bg-soft' : ''
  } ${selected ? 'bg-bg-soft' : ''} ${className}`
  const body = (
    <>
      {leading ??
        (icon ? (
          <span className="flex h-10 w-10 shrink-0 items-center justify-center rounded-input bg-bg-weak text-text-sub">
            <Icon name={icon} size={20} />
          </span>
        ) : null)}
      <span className="flex min-w-0 flex-1 flex-col">
        <span className="truncate text-body font-semibold text-text">{title}</span>
        {subtitle ? <span className="truncate text-sub text-muted">{subtitle}</span> : null}
      </span>
      {trailing ? (
        <span className="shrink-0 text-right text-body tabular-nums">{trailing}</span>
      ) : null}
    </>
  )
  if (to)
    return (
      <Link
        to={to}
        aria-current={selected ? 'true' : undefined}
        data-testid={testId}
        className={cls}
      >
        {body}
      </Link>
    )
  if (onClick)
    return (
      <button
        type="button"
        onClick={onClick}
        aria-current={selected ? 'true' : undefined}
        data-testid={testId}
        className={cls}
      >
        {body}
      </button>
    )
  return (
    <div data-testid={testId} className={cls}>
      {body}
    </div>
  )
}
