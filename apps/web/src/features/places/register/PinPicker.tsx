import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import type { Coordinates } from '@/api/types'
import { Icon } from '@/components/Icon'
import { DEFAULT_MAP_CENTER } from '@/components/mapTypes'
import { Button } from '@/components/ui'
import { env } from '@/lib/env'

const GooglePinMap = lazy(() => import('./GooglePinMap'))
const MockPinMap = lazy(() => import('./MockPinMap'))

/** 장소의 핀을 놓는다. 공용 지도(`LazyMap`)는 보기 전용이라 따로 둔다 */
export function PinPicker({
  start,
  onChange,
}: {
  /** 후보의 좌표. 없으면 기본 위치를 보이고 핀은 놓지 않은 상태이다 */
  start: Coordinates | null
  onChange: (at: Coordinates) => void
}) {
  const { t } = useTranslation()
  const [target, setTarget] = useState<Coordinates | null>(null)
  const [failed, setFailed] = useState(false)
  const [busy, setBusy] = useState(false)

  const here = () => {
    setFailed(false)
    if (!navigator.geolocation) return setFailed(true)
    setBusy(true)
    navigator.geolocation.getCurrentPosition(
      ({ coords }) => {
        const at = { lat: coords.latitude, lng: coords.longitude }
        setBusy(false)
        setTarget(at)
        onChange(at)
      },
      () => {
        setBusy(false)
        setFailed(true)
      },
      { enableHighAccuracy: true, timeout: 10_000 },
    )
  }

  const Pin = env.mapProvider === 'mock' ? MockPinMap : GooglePinMap
  const usable = env.mapProvider === 'mock' || !!env.googleMapsApiKey
  return (
    <div className="flex flex-col gap-2">
      <div className="flex min-h-12 items-center justify-between gap-3">
        <p className="text-sub font-medium text-text-sub">{t('places.register.pin')}</p>
        <Button size="sm" onClick={here} disabled={busy} data-testid="pin-here">
          <Icon name="locate-fixed" size={16} />
          {t('places.register.here')}
        </Button>
      </div>
      <div className="relative h-64 overflow-hidden rounded-button border border-line">
        {usable ? (
          <>
            <Suspense fallback={<div className="h-full bg-bg-weak" aria-hidden />}>
              <Pin
                start={start ?? DEFAULT_MAP_CENTER}
                target={target}
                onMove={onChange}
                ariaLabel={t('places.register.pin')}
              />
            </Suspense>
            {/* 핀의 끝이 지도의 가운데에 온다 */}
            <span className="pointer-events-none absolute left-1/2 top-1/2 -translate-x-1/2 -translate-y-full text-error">
              <Icon name="map-pin" size={24} />
            </span>
          </>
        ) : (
          <p className="flex h-full items-center justify-center bg-bg-weak p-6 text-center text-sub text-muted">
            {t('map.unavailable')}
          </p>
        )}
      </div>
      <p className="text-caption text-muted">{t('places.register.pinHint')}</p>
      {failed ? (
        <p role="alert" className="text-sub text-error">
          {t('places.register.noLocation')}
        </p>
      ) : null}
    </div>
  )
}
