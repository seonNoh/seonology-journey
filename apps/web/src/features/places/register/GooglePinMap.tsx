import { useEffect, useRef } from 'react'
import { APIProvider, ColorScheme, Map, useMap } from '@vis.gl/react-google-maps'
import { useTranslation } from 'react-i18next'
import type { Coordinates } from '@/api/types'
import { useColorScheme } from '@/app/theme'
import { env } from '@/lib/env'
import type { PinMapProps } from './pinTypes'

function PanTo({ target }: { target: Coordinates | null }) {
  const map = useMap()
  useEffect(() => {
    if (map && target) map.panTo(target)
  }, [map, target])
  return null
}

const near = (a: number, b: number) => Math.abs(a - b) < 1e-6

/** 가운데에 고정한 핀 아래로 지도를 움직인다. 끌기, 누르기, 화살표 키를 모두 쓸 수 있다 */
export default function GooglePinMap({ start, target, onMove, ariaLabel }: PinMapProps) {
  const { i18n } = useTranslation()
  const scheme = useColorScheme()
  // 지도가 처음 그려질 때에도 카메라 이벤트가 온다. 움직인 것으로 보지 않는다
  const last = useRef(start)
  return (
    <div role="region" aria-label={ariaLabel} className="h-full w-full" data-testid="pin-map">
      <APIProvider apiKey={env.googleMapsApiKey} language={i18n.language}>
        <Map
          mapId={env.googleMapsMapId}
          colorScheme={scheme === 'dark' ? ColorScheme.DARK : ColorScheme.LIGHT}
          defaultCenter={start}
          defaultZoom={16}
          gestureHandling="greedy"
          disableDefaultUI
          zoomControl
          clickableIcons={false}
          onClick={(e) => {
            if (e.detail.latLng) e.map.panTo(e.detail.latLng)
          }}
          onCameraChanged={(e) => {
            const { lat, lng } = e.detail.center
            if (near(lat, last.current.lat) && near(lng, last.current.lng)) return
            last.current = { lat, lng }
            onMove({ lat, lng })
          }}
          style={{ width: '100%', height: '100%' }}
        >
          <PanTo target={target} />
        </Map>
      </APIProvider>
    </div>
  )
}
