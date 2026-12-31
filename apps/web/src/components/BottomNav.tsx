import { Link, useLocation } from 'react-router'
import { useTranslation } from 'react-i18next'
import { Icon } from './Icon'
import { useLabel } from './labels'
import { navItems, type NavFeature } from './nav'

/** 좁은 화면의 아래 막대: 340x62 알약, 아이콘 24와 글자 12 */
export function BottomNav({ features }: { features?: readonly NavFeature[] }) {
  const { t } = useTranslation()
  const label = useLabel()
  const { pathname } = useLocation()
  return (
    <nav
      aria-label={t('nav.main')}
      data-testid="bottom-nav"
      className="elevation-float fixed bottom-[calc(16px+var(--safe-bottom))] left-1/2 z-[999] flex min-h-[var(--nav-h)] w-[var(--nav-w)] max-w-[calc(100vw-24px)] -translate-x-1/2 items-stretch rounded-pill bg-bg-raised p-1"
    >
      {navItems('bar', features).map((it) => {
        const active = it.isActive(pathname)
        return (
          <Link
            key={it.key}
            to={it.to}
            aria-current={active ? 'page' : undefined}
            className={`motion-press flex min-w-0 flex-1 flex-col items-center justify-center gap-0.5 rounded-pill text-caption active:bg-bg-weak ${
              active ? 'bg-brand-weak text-brand-text' : 'text-text-sub'
            }`}
          >
            <Icon name={it.icon} size={24} />
            <span className="max-w-full truncate px-1">{label(it.label)}</span>
          </Link>
        )
      })}
    </nav>
  )
}
