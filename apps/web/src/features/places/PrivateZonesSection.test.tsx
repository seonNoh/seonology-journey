import { QueryClientProvider, type QueryClient } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/api/client'
import type { PrivateZone } from '@/api/types'
import i18n from '@/app/i18n'
import { createQueryClient } from '@/app/queryClient'
import { ToastProvider } from '@/components/Toast'
import { PrivateZonesSection } from './PrivateZonesSection'

let qc: QueryClient
let zones: PrivateZone[]
const reply = (data: unknown, status = 200) => ({ data, response: new Response(null, { status }) })
const geo = (run: Geolocation['getCurrentPosition']) =>
  Object.defineProperty(navigator, 'geolocation', {
    configurable: true,
    value: { getCurrentPosition: run },
  })

beforeEach(async () => {
  await i18n.changeLanguage('ko')
  qc = createQueryClient()
  // 바다 위의 지어낸 좌표이다
  const geom = { lat: 34.5551, lng: 140.6662 }
  zones = [{ id: 'z1', label: '집', geom, radius_m: 300, version: 1 }]
  vi.spyOn(api, 'GET').mockImplementation((async () =>
    reply({ items: [...zones], nextCursor: null })) as never)
  vi.spyOn(api, 'POST').mockImplementation((async (_p: string, o: { body: PrivateZone }) => {
    zones.push({ ...o.body, version: 1 })
    return reply(zones.at(-1), 201)
  }) as never)
  vi.spyOn(api, 'DELETE').mockImplementation((async (
    _p: string,
    o: { params: { path: { id: string } } },
  ) => {
    zones = zones.filter((z) => z.id !== o.params.path.id)
    return reply(undefined, 204)
  }) as never)
})
afterEach(() => {
  qc.clear()
  Reflect.deleteProperty(navigator, 'geolocation')
  vi.restoreAllMocks()
})

const show = () =>
  render(
    <QueryClientProvider client={qc}>
      <ToastProvider>
        <PrivateZonesSection />
      </ToastProvider>
    </QueryClientProvider>,
  )
const type = (id: string, value: string) =>
  fireEvent.change(screen.getByTestId(id), { target: { value } })

describe('기록 제외 구역', () => {
  it('이름과 반경만 보이고 좌표는 보이지 않는다', async () => {
    show()
    expect(await screen.findByTestId('zone-row')).toHaveTextContent('집반경 300m')
    expect(screen.getByTestId('zones-section')).toHaveAttribute('id', 'sec-zones')
    expect(document.body.innerHTML).not.toMatch(/34\.555|140\.666/)
  })

  it('현재 위치로 추가한다. 읽은 좌표는 화면에 적지 않는다', async () => {
    geo((ok) => ok({ coords: { latitude: 34.1239, longitude: 140.9878, accuracy: 350 } } as never))
    show()
    fireEvent.click(await screen.findByTestId('zone-add'))
    expect(screen.getByTestId('zone-save')).toBeDisabled()
    type('zone-label', ' 회사 ')
    fireEvent.click(screen.getByTestId('zone-here'))
    await waitFor(() => expect(screen.getByTestId('zone-located')).toHaveTextContent('350m'))
    expect(document.body.innerHTML).not.toMatch(/34\.123|140\.987/)
    // 오차가 반경보다 크면 알린다
    expect(screen.getByTestId('zone-inaccurate')).toBeInTheDocument()
    type('zone-radius', '500')
    expect(screen.queryByTestId('zone-inaccurate')).toBeNull()
    fireEvent.click(screen.getByTestId('zone-save'))
    await waitFor(() => expect(screen.getAllByTestId('zone-row')).toHaveLength(2))
    expect(zones[1]).toMatchObject({ label: '회사', radius_m: 500 })
    expect(zones[1].geom).toEqual({ lat: 34.1239, lng: 140.9878 })
    await waitFor(() => expect(screen.queryByTestId('zone-form')).toBeNull())
  })

  it('권한이 없으면 좌표를 입력해 추가하고, 잘못된 좌표는 저장하지 않는다', async () => {
    geo((_ok, fail) => fail?.({ code: 1, PERMISSION_DENIED: 1 } as never))
    show()
    fireEvent.click(await screen.findByTestId('zone-add'))
    fireEvent.click(screen.getByTestId('zone-here'))
    expect(await screen.findByRole('alert')).toHaveTextContent('위치 권한이 없습니다')
    type('zone-label', '회사')
    type('zone-point', '999, 1')
    expect(screen.getByTestId('zone-save')).toBeDisabled()
    type('zone-point', '34.1, 140.9')
    fireEvent.click(screen.getByTestId('zone-save'))
    await waitFor(() => expect(zones).toHaveLength(2))
    expect(zones[1]).toMatchObject({ geom: { lat: 34.1, lng: 140.9 }, radius_m: 200 })
  })

  it('물어본 뒤 삭제한다', async () => {
    show()
    fireEvent.click(await screen.findByTestId('zone-remove'))
    fireEvent.click(screen.getByTestId('confirm-cancel'))
    expect(api.DELETE).not.toHaveBeenCalled()
    fireEvent.click(screen.getByTestId('zone-remove'))
    fireEvent.click(screen.getByTestId('confirm-ok'))
    expect(await screen.findByTestId('zones-empty')).toBeInTheDocument()
  })

  it('일본어 화면에는 한글 문구가 없다', async () => {
    await i18n.changeLanguage('ja')
    zones = []
    show()
    fireEvent.click(await screen.findByTestId('zone-add'))
    expect(document.body.innerHTML).not.toMatch(/[\u3131-\u318e\uac00-\ud7a3]/)
  })
})
