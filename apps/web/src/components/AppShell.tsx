import { Link, NavLink, Outlet, useLocation, useNavigate } from 'react-router'
import { useTranslation } from 'react-i18next'
import { chevronBack, cloudUploadOutline } from 'ionicons/icons'
import { HeaderSlotsProvider, SlotOutlet } from './HeaderSlots'
import { BottomNav } from './BottomNav'
import { Icon } from './Icon'
import { Button } from './ui'
import { useActiveTripId } from '@/hooks/useActiveTrip'
import { UploadProvider, useUpload } from '@/features/media/UploadProvider'

function DesktopNav({ tripId }: { tripId: string | undefined }) {
  const { t } = useTranslation()
  const items = [
    { to: tripId ? `/trips/${tripId}` : '/', label: t('nav.plan'), end: true },
    { to: tripId ? `/trips/${tripId}/gallery` : '/gallery', label: t('nav.gallery'), end: true },
    { to: tripId ? `/settings?trip=${tripId}` : '/settings', label: t('nav.settings'), end: false },
  ]
  return (
    <nav aria-label={t('nav.main')} className="flex items-center gap-8">
      {items.map((i) => (
        <NavLink
          key={i.label}
          to={i.to}
          end={i.end}
          className={({ isActive }) =>
            `text-base16 ${isActive ? 'font-bold text-gray-100' : 'text-gray-80 hover:text-gray-100'}`
          }
        >
          {i.label}
        </NavLink>
      ))}
    </nav>
  )
}

function UploadButton() {
  const { t } = useTranslation()
  const { openPicker } = useUpload()
  return (
    <Button variant="outline" size="md" onClick={openPicker} data-testid="header-upload">
      <Icon src={cloudUploadOutline} className="text-[20px]" />
      {t('upload.button')}
    </Button>
  )
}

function Header({ tripId }: { tripId: string | undefined }) {
  const { t } = useTranslation()
  const { pathname } = useLocation()
  const nav = useNavigate()
  const isHome = pathname === '/'
  return (
    <header className="fixed inset-x-0 top-0 z-[999] border-b border-line bg-white pt-[env(safe-area-inset-top)]">
      <div className="mx-auto grid h-14 max-w-page grid-cols-[auto_minmax(0,1fr)_auto] lg:grid-cols-[1fr_auto_1fr] items-center px-2 lg:h-20 lg:px-8">
        <div className="flex items-center">
          {isHome ? null : (
            <button
              type="button"
              onClick={() => nav(-1)}
              aria-label={t('common.back')}
              className="flex h-14 min-w-9 items-center justify-center px-2.5 text-[26px] active:opacity-60 lg:hidden"
            >
              <Icon src={chevronBack} strokeWidth={36} />
            </button>
          )}
          <Link
            to="/"
            className={`items-center gap-2.5 px-2 text-h2 lg:px-0 ${isHome ? 'flex' : 'hidden lg:flex'}`}
            data-testid="wordmark"
          >
            <img
              src="/mark.svg?v=20261222v3"
              alt=""
              width={32}
              height={32}
              className="h-8 w-8 flex-none"
            />
            Journey
          </Link>
        </div>
        <div className="flex min-w-0 items-center justify-center">
          <SlotOutlet
            slot="title"
            className="min-w-0 max-w-full truncate text-head font-medium lg:hidden"
          />
          <div className="hidden lg:block">
            <SlotOutlet slot="center" />
            {!isHome ? <DesktopNav tripId={tripId} /> : null}
          </div>
        </div>
        <div className="flex items-center justify-end gap-3 pr-2 lg:pr-0">
          <SlotOutlet slot="right" className="flex items-center gap-3" />
          {!isHome ? (
            <div className="hidden lg:block">
              <UploadButton />
            </div>
          ) : null}
        </div>
      </div>
    </header>
  )
}

export function AppShell() {
  const tripId = useActiveTripId()
  return (
    <UploadProvider tripId={tripId}>
      <HeaderSlotsProvider>
        <Header tripId={tripId} />
        <main
          id="main-content"
          className="pt-[calc(56px+env(safe-area-inset-top))] pb-[calc(56px+env(safe-area-inset-bottom))] lg:pt-[calc(80px+env(safe-area-inset-top))] lg:pb-0"
        >
          <Outlet />
        </main>
        <BottomNav tripId={tripId} />
      </HeaderSlotsProvider>
    </UploadProvider>
  )
}
