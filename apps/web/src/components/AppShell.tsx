import { Link, Outlet, useLocation, useNavigate } from 'react-router'
import { useTranslation } from 'react-i18next'
import { useActiveTripId } from '@/hooks/useActiveTrip'
import { useMediaQuery } from '@/hooks/useMediaQuery'
import { UploadProvider, useUpload } from '@/features/media/UploadProvider'
import { BottomNav } from './BottomNav'
import { CaptureFab } from './CaptureFab'
import { HeaderSlotsProvider, SlotOutlet } from './HeaderSlots'
import { Icon } from './Icon'
import { useLabel } from './labels'
import type { NavFeature } from './nav'
import { NavRail } from './NavRail'
import { Button } from './ui'

type ShellWidth = 'narrow' | 'medium' | 'wide'

/** 좁음 640px 미만, 중간 640~1023px, 넓음 1024px 이상 */
function useShellWidth(): ShellWidth {
  const wide = useMediaQuery('(min-width: 1024px)')
  const medium = useMediaQuery('(min-width: 640px)')
  if (wide) return 'wide'
  return medium ? 'medium' : 'narrow'
}

/** 메뉴의 첫 화면에는 뒤로 버튼을 두지 않는다 */
const ROOTS = ['/', '/trips', '/gallery', '/settings']

function Header({ width }: { width: ShellWidth }) {
  const { t } = useTranslation()
  const { pathname } = useLocation()
  const nav = useNavigate()
  const { openPicker } = useUpload()
  const isHome = pathname === '/'
  return (
    <header className="fixed left-[var(--rail-w)] right-0 top-0 z-[998] border-b border-line bg-bg pt-[var(--safe-top)]">
      <div className="mx-auto grid h-[var(--bar-h)] max-w-page grid-cols-[auto_minmax(0,1fr)_auto] items-center px-2 lg:grid-cols-[1fr_auto_1fr] lg:px-8">
        <div className="flex min-w-2 items-center">
          {width !== 'wide' && !ROOTS.includes(pathname) ? (
            <button
              type="button"
              onClick={() => nav(-1)}
              aria-label={t('common.back')}
              className="motion-press flex h-12 w-12 items-center justify-center rounded-pill active:bg-bg-weak"
            >
              <Icon name="chevron-left" size={24} />
            </button>
          ) : null}
          {width === 'narrow' && isHome ? (
            <Link
              to="/"
              className="flex items-center gap-2.5 px-2 text-title"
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
          ) : null}
        </div>
        <div className="flex min-w-0 items-center justify-center">
          <SlotOutlet
            slot="title"
            className="min-w-0 max-w-full truncate text-body font-semibold lg:hidden"
          />
          <SlotOutlet slot="center" className="hidden lg:block" />
        </div>
        <div className="flex items-center justify-end gap-3 pr-2 lg:pr-0">
          <SlotOutlet slot="right" className="flex items-center gap-3" />
          {width === 'wide' && !isHome ? (
            <Button variant="outline" onClick={openPicker} data-testid="header-upload">
              <Icon name="cloud-upload" size={20} />
              {t('upload.button')}
            </Button>
          ) : null}
        </div>
      </div>
    </header>
  )
}

function Capture() {
  const label = useLabel()
  const { openCamera, openPicker } = useUpload()
  return (
    <CaptureFab
      actions={[
        {
          key: 'camera',
          label: label('capture.camera'),
          icon: 'camera',
          onSelect: openCamera,
          testId: 'camera-button',
        },
        {
          key: 'photos',
          label: label('capture.photos'),
          icon: 'images',
          onSelect: openPicker,
          testId: 'capture-photos',
        },
      ]}
    />
  )
}

export function AppShell({
  features,
  skipLabel,
}: {
  /** 뒤 단계에서 켜는 메뉴. 기본은 오늘, 여행, 사진, 설정만 보인다 */
  features?: readonly NavFeature[]
  skipLabel?: string
}) {
  const tripId = useActiveTripId()
  const label = useLabel()
  const width = useShellWidth()
  return (
    <UploadProvider tripId={tripId}>
      <HeaderSlotsProvider>
        <a
          href="#main-content"
          data-testid="skip-link"
          className="sr-only focus:not-sr-only focus:fixed focus:left-2 focus:top-2 focus:z-[10002] focus:rounded-input focus:bg-bg-raised focus:px-4 focus:py-3 focus:text-body focus:text-brand-text"
        >
          {skipLabel ?? label('nav.skip')}
        </a>
        {width === 'narrow' ? null : <NavRail wide={width === 'wide'} features={features} />}
        <Header width={width} />
        <main
          id="main-content"
          tabIndex={-1}
          className="pb-[calc(var(--float-bottom)+72px)] pl-[var(--rail-w)] pt-[calc(var(--bar-h)+var(--safe-top))] outline-none lg:pb-8"
        >
          <Outlet />
        </main>
        {width === 'wide' ? null : <Capture />}
        {width === 'narrow' ? <BottomNav features={features} /> : null}
      </HeaderSlotsProvider>
    </UploadProvider>
  )
}
