import { Icon, type IconName } from './Icon'
import { useLabel, type LabelKey } from './labels'

export type SyncState = 'pending' | 'sending' | 'attention'

const LOOK: Record<SyncState, { icon: IconName; label: LabelKey; iconClass: string }> = {
  pending: { icon: 'clock', label: 'sync.pending', iconClass: 'text-icon-soft' },
  sending: { icon: 'refresh-cw', label: 'sync.sending', iconClass: 'text-brand-text animate-spin' },
  attention: { icon: 'triangle-alert', label: 'sync.attention', iconClass: 'text-warning' },
}

/** 전송 대기, 전송 중, 확인 필요. 아이콘과 글자를 함께 보인다 */
export function SyncBadge({
  state,
  count,
  className = '',
}: {
  state: SyncState
  count?: number
  className?: string
}) {
  const label = useLabel()
  const look = LOOK[state]
  return (
    <span
      role="status"
      data-testid={`sync-${state}`}
      className={`inline-flex min-h-6 items-center gap-1 rounded-pill bg-bg-weak px-2 text-caption text-text-sub ${className}`}
    >
      <Icon name={look.icon} size={16} className={look.iconClass} />
      {label(look.label)}
      {count ? <span className="tabular-nums">{count}</span> : null}
    </span>
  )
}
