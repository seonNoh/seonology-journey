import { render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'

afterEach(() => {
  vi.unstubAllEnvs()
  vi.resetModules()
})

const props = {
  markers: [],
  ariaLabel: '지도',
  fallbackText: '지도를 표시하려면 Google Maps API 키가 필요합니다.',
}

describe('LazyMap', () => {
  it('Google Maps 키가 없으면 안내 문구만 보인다', async () => {
    vi.stubEnv('VITE_GOOGLE_MAPS_API_KEY', '')
    vi.stubEnv('VITE_MAP_PROVIDER', '')
    const { LazyMap } = await import('./LazyMap')
    render(<LazyMap {...props} />)
    expect(screen.getByTestId('map-unavailable')).toHaveTextContent('Google Maps API 키')
  })

  it('시험용 제공자(mock)는 키 없이 마커를 그린다', async () => {
    vi.stubEnv('VITE_MAP_PROVIDER', 'mock')
    const { LazyMap } = await import('./LazyMap')
    render(
      <LazyMap
        {...props}
        markers={[{ id: 'a', lat: 35, lng: 139, color: '#0e4799', label: '센소지' }]}
      />,
    )
    // 시험용 지도는 지연 로딩되며, CI 실행기에서는 첫 로딩이 기본 대기 시간(1초)을 넘을 수 있다.
    expect(
      await screen.findByRole('button', { name: '센소지' }, { timeout: 5000 }),
    ).toBeInTheDocument()
    expect(screen.getByTestId('map')).toHaveAttribute('data-provider', 'mock')
  })
})
