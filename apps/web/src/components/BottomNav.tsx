import { NavLink, useLocation } from 'react-router'
import { useTranslation } from 'react-i18next'
import {
  calendarOutline,
  cameraOutline,
  imagesOutline,
  mapOutline,
  settingsOutline,
} from 'ionicons/icons'
import { Icon } from './Icon'
import { useUpload } from '@/features/media/UploadProvider'

/** 모바일 하단 내비게이션: 5슬롯, 가운데 50px 원형 즉시 촬영 버튼(mobilekit .appBottomMenu) */
export function BottomNav({ tripId }: { tripId: string | undefined }) {
  const { t } = useTranslation()
  const { pathname } = useLocation()
  const { openCamera } = useUpload()
  const plan = tripId ? `/trips/${tripId}` : '/'
  const items = [
    {
      key: 'plan',
      to: plan,
      icon: calendarOutline,
      label: t('nav.plan'),
      active: pathname === '/' || pathname === plan,
    },
    {
      key: 'guide',
      to: tripId ? `/trips/${tripId}/guide` : '/',
      icon: mapOutline,
      label: t('nav.guide'),
      active: pathname.endsWith('/guide'),
    },
    null,
    {
      key: 'gallery',
      to: tripId ? `/trips/${tripId}/gallery` : '/gallery',
      icon: imagesOutline,
      label: t('nav.gallery'),
      active: pathname.endsWith('/gallery'),
    },
    {
      key: 'settings',
      to: tripId ? `/settings?trip=${tripId}` : '/settings',
      icon: settingsOutline,
      label: t('nav.settings'),
      active: pathname.startsWith('/settings'),
    },
  ] as const

  return (
    <nav
      aria-label={t('nav.main')}
      className="fixed inset-x-0 bottom-0 z-[999] flex items-center justify-center border-t border-line bg-white px-1 pb-[env(safe-area-inset-bottom)] lg:hidden"
    >
      {items.map((it) =>
        it === null ? (
          <div key="camera" className="relative flex h-14 w-full items-center justify-center">
            <button
              type="button"
              data-testid="camera-button"
              onClick={openCamera}
              aria-label={t('nav.camera')}
              className="-mx-1 inline-flex h-[50px] w-[50px] items-center justify-center rounded-full bg-primary text-[26px] text-on-primary active:opacity-80"
            >
              <Icon src={cameraOutline} />
            </button>
          </div>
        ) : (
          <NavLink
            key={it.key}
            to={it.to}
            end
            aria-current={it.active ? 'page' : undefined}
            className={`flex h-14 w-full flex-col items-center justify-center text-caption leading-[1.2] active:opacity-80 ${
              it.active ? 'font-medium text-primary' : 'text-gray-100'
            }`}
          >
            <Icon src={it.icon} className="text-[26px]" />
            <span className="mt-1">{it.label}</span>
          </NavLink>
        ),
      )}
    </nav>
  )
}
