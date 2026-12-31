import type { ButtonHTMLAttributes } from 'react'
import { Icon, type IconName } from './Icon'

interface ChipProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  selected?: boolean
  icon?: IconName
}

/** 보이는 높이 32, 누르는 높이 44. 고르면 글자색 바탕으로 바뀐다 */
export function Chip({
  selected = false,
  icon,
  className = '',
  type = 'button',
  children,
  ...rest
}: ChipProps) {
  return (
    <button
      type={type}
      aria-pressed={selected}
      className={`group inline-flex min-h-11 shrink-0 items-center ${className}`}
      {...rest}
    >
      <span
        className={`motion-press inline-flex min-h-8 items-center gap-1.5 whitespace-nowrap rounded-pill border px-3 text-sub font-medium ${
          selected
            ? 'border-text bg-text text-bg'
            : 'border-line bg-bg text-text group-hover:bg-bg-weak group-active:bg-bg-soft'
        }`}
      >
        {icon ? <Icon name={icon} size={16} /> : null}
        {children}
      </span>
    </button>
  )
}
