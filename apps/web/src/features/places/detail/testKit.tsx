import type { ReactNode } from 'react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render } from '@testing-library/react'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router'
import { vi } from 'vitest'
import { api } from '@/api/client'
import type { PlaceDetail, SavedPlace, Visit } from '@/api/types'
import { ToastProvider } from '@/components/Toast'

/** 장소 화면의 단위 시험이 함께 쓰는 자료와 도우미. 이름과 좌표는 지어낸 값이다 */

export const place = (id: string, over: Partial<SavedPlace> = {}): SavedPlace => ({
  id,
  source: 'overture',
  name: { original: `${id}食堂`, ko: `${id} 식당`, ja: `${id}食堂` },
  alias: null,
  category: 'restaurant',
  country_code: 'JP',
  area_code: '13104',
  area_name: '新宿区',
  geom: { lat: 35.69, lng: 139.7 },
  tags: [],
  hidden: false,
  visit_count: 1,
  average_stars: 4.5,
  again_by: [],
  wished: false,
  attribution: '© Overture Maps Foundation',
  version: 1,
  profile_version: null,
  ...over,
})

export const visit = (id: string, over: Partial<Visit> = {}): Visit => ({
  id,
  place_id: 'p1',
  place_name: 'p1食堂',
  state: 'confirmed',
  source: 'manual',
  arrived_at: '2027-01-10T03:00:30.000Z',
  left_at: '2027-01-10T04:00:30.000Z',
  timezone: 'Asia/Tokyo',
  visited_on: '2027-01-10',
  visitors: ['S', 'K'],
  candidates: [],
  note: null,
  ratings: [],
  dishes: [],
  media_count: 0,
  spent_minor_jpy: 4260,
  version: 4,
  ...over,
})

export const detailOf = (over: Partial<PlaceDetail> = {}): PlaceDetail => ({
  place: place('p1'),
  stats: {
    visit_count: 1,
    last_visited_on: '2027-01-10',
    days_since: 5,
    spent_minor_jpy: 4260,
    average_minor_jpy: 4260,
    per_person_minor_jpy: 2130,
    last_total: { minor: 4260, currency: 'JPY' },
    stars: [
      { user_sub: 'S', average: 4.5, again: 1 },
      { user_sub: 'K', average: 4, again: 0 },
    ],
  },
  visits: [visit('v1')],
  dishes: [],
  media: [],
  transactions: [],
  wish: null,
  ...over,
})

export const reply = (data: unknown) =>
  ({ data, response: new Response(null, { status: 200 }) }) as never
export const failed = (status: number, code: string) =>
  ({
    error: { error: { code, message: 'raw', currentVersion: 9 } },
    response: new Response(null, { status }),
  }) as never

/** 조회의 응답. 시험은 돌려받은 객체를 고쳐 다음 응답을 바꾼다 */
export function mockGet(over: Record<string, unknown> = {}): Record<string, unknown> {
  const replies: Record<string, unknown> = {
    '/api/v1/me': {
      sub: 'S',
      username: 'seon',
      home_tz: 'Asia/Tokyo',
      partner: { username: 'kkogu', online: false },
    },
    '/api/v1/me/settings': { hide_amounts: false, version: 1 },
    '/api/v1/household/settings': { share_bps: { S: 5000, K: 5000 }, version: 1 },
    '/api/v1/places/{id}': detailOf(),
    '/api/v1/places': { items: [], nextCursor: null },
    ...over,
  }
  vi.spyOn(api, 'GET').mockImplementation(((path: string) =>
    Promise.resolve(path in replies ? reply(replies[path]) : failed(404, 'NOT_FOUND'))) as never)
  return replies
}

/** 요청의 주소, ID, 본문 */
export const sent = (spy: { mock: { calls: unknown[][] } }, at = 0) => {
  const [path, init] = spy.mock.calls[at] as [
    string,
    { params?: { path: { id: string } }; body?: Record<string, unknown> },
  ]
  return { path, id: init.params?.path.id, body: init.body }
}

function Where() {
  const { pathname, search } = useLocation()
  return <output data-testid="where">{pathname + search}</output>
}

export function open(path: string, page: ReactNode, route = '*') {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const view = render(
    <QueryClientProvider client={qc}>
      <ToastProvider>
        <MemoryRouter initialEntries={[path]}>
          <Where />
          <Routes>
            <Route path={route} element={page} />
            <Route path="*" element={null} />
          </Routes>
        </MemoryRouter>
      </ToastProvider>
    </QueryClientProvider>,
  )
  return { ...view, qc }
}
