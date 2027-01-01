import { render } from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import GoogleMapView from './GoogleMapView'
import type { MapMarker } from './mapTypes'

const map = {
  panTo: vi.fn(),
  fitBounds: vi.fn(),
  setCenter: vi.fn(),
  setZoom: vi.fn(),
  getZoom: () => 12,
}

vi.mock('@vis.gl/react-google-maps', () => {
  const Pass = ({ children }: { children?: ReactNode }) => <>{children}</>
  return {
    APIProvider: Pass,
    Map: Pass,
    AdvancedMarker: Pass,
    ColorScheme: { DARK: 'DARK', LIGHT: 'LIGHT' },
    useMap: () => map,
  }
})

beforeEach(() => {
  vi.clearAllMocks()
  vi.stubGlobal('google', {
    maps: {
      LatLngBounds: class {
        private empty = true
        extend() {
          this.empty = false
        }
        isEmpty() {
          return this.empty
        }
      },
      event: { addListenerOnce: vi.fn() },
    },
  })
})
afterEach(() => vi.unstubAllGlobals())

const a: MapMarker = { id: 'a', lat: 35, lng: 139, color: '#000000' }
const b: MapMarker = { id: 'b', lat: 36, lng: 140, color: '#000000' }
const NO_LINES: never[] = []
const view = (markers: MapMarker[], focusId?: string) => (
  <GoogleMapView
    markers={markers}
    lines={NO_LINES}
    focusId={focusId}
    ariaLabel="지도"
    fallbackText=""
  />
)

it('focusId가 바뀌면 그 마커로 옮긴다', () => {
  const markers = [a, b]
  const { rerender } = render(view(markers))
  expect(map.fitBounds).toHaveBeenCalledTimes(1)
  expect(map.panTo).not.toHaveBeenCalled()
  rerender(view(markers, 'b'))
  expect(map.panTo).toHaveBeenLastCalledWith({ lat: 36, lng: 140 })
  rerender(view(markers, 'a'))
  expect(map.panTo).toHaveBeenLastCalledWith({ lat: 35, lng: 139 })
  expect(map.fitBounds).toHaveBeenCalledTimes(1)
})

it('가리킨 마커가 바뀌면 그 핀만 키우고 지도는 움직이지 않는다', () => {
  const markers = [a, b]
  // 경로를 넘기지 않아도 기본값이 그릴 때마다 바뀌지 않아야 한다
  const hover = (hoverId?: string) => (
    <GoogleMapView markers={markers} hoverId={hoverId} ariaLabel="지도" fallbackText="" />
  )
  const { rerender, getByRole } = render(hover())
  const scale = (name: string) => getByRole('button', { name }).style.scale
  expect(map.fitBounds).toHaveBeenCalledTimes(1)
  rerender(hover('b'))
  expect([scale('a'), scale('b')]).toEqual(['', '1.25'])
  rerender(hover())
  expect([scale('a'), scale('b')]).toEqual(['', ''])
  expect(map.fitBounds).toHaveBeenCalledTimes(1)
  expect(map.panTo).not.toHaveBeenCalled()
})

it('고른 카드를 보는 동안 다른 마커가 바뀌어도 지도를 다시 움직이지 않는다', () => {
  const { rerender } = render(view([a, b], 'a'))
  rerender(view([a, { ...b, lat: 37 }], 'a'))
  expect(map.panTo).toHaveBeenCalledTimes(1)
  expect(map.fitBounds).not.toHaveBeenCalled()
})

it('마커가 늦게 와도 옮기고, 좌표가 없는 카드이면 전체를 보인다', () => {
  const { rerender } = render(view([], 'a'))
  expect(map.panTo).not.toHaveBeenCalled()
  rerender(view([a], 'a'))
  expect(map.panTo).toHaveBeenCalledWith({ lat: 35, lng: 139 })
  rerender(view([a, b], 'none'))
  expect(map.fitBounds).toHaveBeenCalledTimes(1)
})
