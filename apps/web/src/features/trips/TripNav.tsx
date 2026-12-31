import { NavLink } from 'react-router'
import { useTranslation } from 'react-i18next'

const ITEMS = [
  { key: 'plan', path: '', label: 'trip.tabs.plan' },
  { key: 'ledger', path: '/ledger', label: 'trip.tabs.ledger' },
  { key: 'checklist', path: '/checklist', label: 'trip.tabs.checklist' },
  { key: 'gallery', path: '/gallery', label: 'trip.tabs.photos' },
  { key: 'guide', path: '/guide', label: 'nav.guide' },
] as const

/** 여행 안의 화면 이동: 일정, 지출, 준비물, 사진, 주변 지도 */
export function TripNav({ tripId, className = '' }: { tripId: string; className?: string }) {
  const { t } = useTranslation()
  return (
    <nav
      aria-label={t('trip.tabs.label')}
      className={`scroll-x flex border-b border-line ${className}`}
      data-testid="trip-nav"
    >
      {ITEMS.map((i) => (
        <NavLink
          key={i.key}
          to={`/trips/${tripId}${i.path}`}
          end
          data-testid={`trip-nav-${i.key}`}
          className={({ isActive }) =>
            `motion-press flex min-h-12 min-w-12 flex-1 items-center justify-center whitespace-nowrap border-b-2 px-2 text-body sm:flex-none sm:px-4 ${
              isActive
                ? 'border-brand-text font-semibold text-brand-text'
                : 'border-transparent text-text-sub hover:text-text'
            }`
          }
        >
          {t(i.label)}
        </NavLink>
      ))}
    </nav>
  )
}
