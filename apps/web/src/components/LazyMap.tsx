import { lazy, Suspense } from 'react'
import { env } from '@/lib/env'
import type { MapProps } from './mapTypes'

export type { MapLine, MapMarker, MapTarget, MapView } from './mapTypes'

const GoogleMapView = lazy(() => import('./GoogleMapView'))
const MockMap = lazy(() => import('./MockMap'))

/**
 * 지도는 Google Maps JavaScript API만 쓴다(Places·Routes 약관 15.2·20.2: Google 콘텐츠는 Google 지도와 함께 쓴다).
 * 키(`VITE_GOOGLE_MAPS_API_KEY`)가 없으면 안내 문구만 보이고 나머지 화면은 그대로 동작한다.
 */
export function LazyMap(props: MapProps) {
  const className = props.className ?? ''
  if (env.mapProvider === 'mock')
    return (
      <Suspense fallback={<div className={`bg-bg-weak ${className}`} aria-hidden />}>
        <MockMap {...props} />
      </Suspense>
    )
  if (!env.googleMapsApiKey)
    return (
      <div
        className={`flex items-center justify-center bg-bg-weak p-6 text-center text-sub text-muted ${className}`}
        role="img"
        aria-label={props.ariaLabel}
        data-testid="map-unavailable"
      >
        {props.fallbackText}
      </div>
    )
  return (
    <Suspense fallback={<div className={`bg-bg-weak ${className}`} aria-hidden />}>
      <GoogleMapView {...props} />
    </Suspense>
  )
}
