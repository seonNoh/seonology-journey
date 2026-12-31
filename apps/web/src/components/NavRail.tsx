import { Link, useLocation } from 'react-router'
import { useTranslation } from 'react-i18next'
import { useMe } from '@/api/hooks'
import { Icon } from './Icon'
import { useLabel } from './labels'
import { navItems, type NavFeature } from './nav'

/** 640px 이상의 왼쪽 메뉴. 중간 폭은 아이콘만, 넓은 폭은 아이콘 아래에 이름을 둔다. 맨 아래는 프로필 */
export function NavRail({ wide, features }: { wide: boolean; features?: readonly NavFeature[] }) {
  const { t } = useTranslation()
  const label = useLabel()
  const { pathname } = useLocation()
  const me = useMe()
  return (
    <aside className="fixed inset-y-0 left-0 z-[999] flex w-[var(--rail-w)] flex-col items-center gap-4 overflow-y-auto border-r border-line bg-bg pb-[calc(16px+var(--safe-bottom))] pt-[calc(12px+var(--safe-top))]">
      <Link
        to="/"
        aria-label="Journey"
        data-testid="wordmark"
        className="flex h-12 w-12 shrink-0 items-center justify-center"
      >
        <img src="/mark.svg?v=20261222v3" alt="" width={36} height={36} className="h-9 w-9" />
      </Link>
      <nav
        aria-label={t('nav.main')}
        data-testid="nav-rail"
        className="flex w-full flex-1 flex-col items-center gap-2 px-2"
      >
        {navItems('rail', features).map((it) => {
          const active = it.isActive(pathname)
          return (
            <Link
              key={it.key}
              to={it.to}
              aria-current={active ? 'page' : undefined}
              aria-label={label(it.label)}
              title={wide ? undefined : label(it.label)}
              className={`motion-press flex shrink-0 flex-col items-center justify-center gap-1 rounded-button active:bg-bg-soft ${
                wide ? 'min-h-14 w-full py-1.5' : 'h-12 w-12'
              } ${active ? 'bg-brand-weak text-brand-text' : 'text-text-sub hover:bg-bg-weak'}`}
            >
              <Icon name={it.icon} size={24} />
              {wide ? <span className="text-center text-caption">{label(it.label)}</span> : null}
            </Link>
          )
        })}
      </nav>
      <Link
        to="/settings"
        aria-label={[label('nav.profile'), me.data?.username].filter(Boolean).join(' ')}
        data-testid="nav-profile"
        className="motion-press flex h-12 w-12 shrink-0 items-center justify-center rounded-pill border border-line bg-bg-weak text-text-sub hover:bg-bg-soft"
      >
        <Icon name="user" size={24} />
      </Link>
    </aside>
  )
}
