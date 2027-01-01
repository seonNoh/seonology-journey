import { QueryClientProvider, type QueryClient } from '@tanstack/react-query'
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/api/client'
import type { ReviewItem, Visit } from '@/api/types'
import i18n from '@/app/i18n'
import { createQueryClient } from '@/app/queryClient'
import { ToastProvider, UNDO_MS } from '@/components/Toast'
import { COMMON_REPLIES } from '@/features/receipts/fixtures'
import { ReviewPage } from '@/pages/ReviewPage'

const HANGUL = /[\u3131-\u318e\uac00-\ud7a3]/

const entry = (
  kind: 'visit' | 'card_place',
  id: string,
  over: Partial<ReviewItem> = {},
): ReviewItem => ({
  kind,
  id,
  title: id,
  subtitle: null,
  amount: null,
  occurred_at: '2026-12-29T09:20:00Z',
  image_url: null,
  category_ids: [],
  reviewer_sub: null,
  version: 3,
  created_at: '2026-12-29T09:21:00Z',
  ...over,
})
const candidateOf = (n: number) => ({
  name: { original: `店${n}`, ko: `가게${n}`, ja: `店${n}` },
  catalog_id: `p${n}`,
  confidence: 0.8 - n / 10,
})
const visitOf = (id: string, over: Partial<Visit> = {}): Visit => ({
  id,
  place_id: null,
  place_name: '',
  state: 'suggested',
  source: 'photo',
  arrived_at: '2026-12-29T09:20:00Z',
  left_at: '2026-12-29T10:00:00Z',
  timezone: 'Asia/Tokyo',
  visited_on: '2026-12-29',
  visitors: [],
  candidates: [candidateOf(1), candidateOf(2), candidateOf(3)],
  ratings: [],
  dishes: [],
  media_count: 0,
  version: 3,
  ...over,
})

let qc: QueryClient
let items: ReviewItem[]
let visits: Visit[]
let failNext: boolean
let calls: { method: string; path: string; id?: string; body?: unknown }[]
const reply = (data: unknown, status = 200) => ({ data, response: new Response(null, { status }) })

interface Options {
  params?: { path?: { id?: string; cardId?: string }; query?: { kind?: string; cursor?: string } }
  body?: unknown
}

function get(path: string, o: Options = {}) {
  const query = o.params?.query
  if (path === '/api/v1/review') {
    const counts: Record<string, number> = {}
    for (const i of items) counts[i.kind] = (counts[i.kind] ?? 0) + 1
    return reply({
      items: items.filter((i) => !query?.kind || i.kind === query.kind),
      nextCursor: null,
      counts,
    })
  }
  if (path === '/api/v1/visits') {
    // 두 쪽으로 나눠 보내 다음 쪽까지 찾는지 본다
    const second = query?.cursor === '2'
    return reply({
      items: second ? visits.slice(1) : visits.slice(0, 1),
      nextCursor: !second && visits.length > 1 ? '2' : null,
    })
  }
  if (path === '/api/v1/integrations/places:search') {
    const base = { provider: 'google', country_code: 'JP' }
    return reply({
      items: [
        {
          ...base,
          id: 'g1',
          name: '喫茶つばめ',
          address: '東京都',
          geom: { lat: 35.1, lng: 139.1 },
        },
        { ...base, id: 'g2', name: '위치 없음' },
      ],
      nextCursor: null,
    })
  }
  return reply(COMMON_REPLIES[path] ?? { items: [], nextCursor: null })
}

beforeEach(async () => {
  await i18n.changeLanguage('ko')
  sessionStorage.clear()
  vi.useFakeTimers({ shouldAdvanceTime: true })
  qc = createQueryClient()
  items = []
  visits = []
  calls = []
  failNext = false
  vi.spyOn(api, 'GET').mockImplementation((async (path: string, o?: Options) =>
    get(path, o)) as never)
  for (const method of ['POST', 'PATCH', 'DELETE'] as const)
    vi.spyOn(api, method).mockImplementation((async (path: string, o: Options = {}) => {
      const id = o.params?.path?.id ?? o.params?.path?.cardId
      calls.push({ method, path, id, body: o.body })
      if (failNext) {
        failNext = false
        return {
          error: { error: { code: 'VERSION_CONFLICT', message: '' } },
          response: new Response(null, { status: 409 }),
        }
      }
      items = items.filter((i) => i.id !== id)
      return reply(visitOf(id ?? '', { version: 4 }))
    }) as never)
})
afterEach(() => {
  qc.clear()
  vi.useRealTimers()
  vi.restoreAllMocks()
})

const show = () =>
  render(
    <QueryClientProvider client={qc}>
      <ToastProvider>
        <MemoryRouter initialEntries={['/review']}>
          <Routes>
            <Route path="/review" element={<ReviewPage />} />
            <Route path="*" element={<div data-testid="where" />} />
          </Routes>
        </MemoryRouter>
      </ToastProvider>
    </QueryClientProvider>,
  )
const press = (code: string) =>
  act(() => void fireEvent.keyDown(document.activeElement ?? document.body, { code }))
const wait = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms))
const title = () => screen.getByTestId('review-card').getAttribute('aria-label')
/** 접근성 이름으로 찾으면 부하가 큰 기기에서 느려 글자로 찾는다 */
const pressed = (name: string) =>
  screen.getByText(name).closest('button')!.getAttribute('aria-pressed') === 'true'

describe('확인함: 방문', () => {
  it('후보를 자판으로 고른다. 분류와 수정은 쓰지 않는다', async () => {
    items = [entry('visit', 'V1')]
    visits = [visitOf('V1')]
    show()
    expect(await screen.findAllByTestId('review-place')).toHaveLength(3)
    expect(screen.getByTestId('review-visit-time')).toHaveTextContent(
      '2026.12.29 18:20 – 19:00 · 사진',
    )
    // 가장 비슷한 후보가 먼저 골라져 있다
    expect(pressed('가게1')).toBe(true)
    press('Digit2')
    expect([pressed('가게1'), pressed('가게2')]).toEqual([false, true])
    // 분류와 수정은 방문에 쓰지 않는다
    for (const id of ['review-categories', 'review-edit', 'review-total'])
      expect(screen.queryByTestId(id)).toBeNull()
    press('KeyS')
    press('KeyE')
    expect(title()).toBe('V1')
    press('Enter')
    await wait(UNDO_MS)
    await waitFor(() => expect(calls).toHaveLength(1))
    expect(calls[0].body).toEqual({ version: 3, state: 'confirmed', place_id: 'p2' })
  })

  it('장소 없이, 정해진 장소로, 방문이 아닌 것으로 처리한다', async () => {
    items = ['V2', 'V3', 'V4'].map((id) => entry('visit', id))
    visits = [
      visitOf('V2'),
      visitOf('V3', { place_id: 'p9', place_name: '정한 곳', candidates: [] }),
      visitOf('V4'),
    ]
    show()
    fireEvent.click(await screen.findByTestId('review-place-none'))
    press('KeyC')
    expect(title()).toBe('V3')
    await screen.findByText('정한 곳')
    expect(pressed('정한 곳')).toBe(true)
    press('KeyC')
    expect(title()).toBe('V4')
    expect(screen.getByTestId('review-exclude')).toHaveTextContent('방문 아님')
    fireEvent.click(screen.getByTestId('review-exclude'))
    expect(calls).toEqual([])

    await wait(UNDO_MS)
    await waitFor(() => expect(calls).toHaveLength(3))
    expect(calls.every((c) => c.method === 'PATCH' && c.path === '/api/v1/visits/{id}')).toBe(true)
    expect(Object.fromEntries(calls.map((c) => [c.id, c.body]))).toEqual({
      // 정해진 장소가 없었으므로 지울 것도 없다
      V2: { version: 3, state: 'confirmed' },
      V3: { version: 3, state: 'confirmed' },
      V4: { version: 3, state: 'rejected' },
    })
  })

  it('이미 정해진 장소를 빼면 null을 보낸다', async () => {
    items = [entry('visit', 'V1')]
    visits = [visitOf('V1', { place_id: 'p1', place_name: '店1' })]
    show()
    // 정해진 장소가 후보에 있으면 한 번만 보인다
    expect(await screen.findAllByTestId('review-place')).toHaveLength(3)
    expect(screen.queryByText('店1')).toBeNull()
    fireEvent.click(screen.getByTestId('review-place-none'))
    press('KeyC')
    await wait(UNDO_MS)
    await waitFor(() => expect(calls).toHaveLength(1))
    expect(calls[0].body).toEqual({ version: 3, state: 'confirmed', place_id: null })
  })

  it('방문 정보를 받기 전에는 확정하지 않고, 찾지 못하면 알린다', async () => {
    items = [entry('visit', 'V1', { title: '' })]
    visits = [visitOf('다른 방문')]
    show()
    await screen.findByText('방문 정보를 불러오지 못했습니다.')
    expect(title()).toBe('장소를 모르는 방문')
    expect(screen.queryByTestId('review-confirm')).toBeNull()
    press('KeyC')
    await wait(UNDO_MS)
    expect(calls).toEqual([])
  })

  it('충돌하면 카드가 돌아오고 영수증 문구를 쓰지 않는다', async () => {
    items = [entry('visit', 'V1')]
    visits = [visitOf('V1')]
    show()
    await screen.findByTestId('review-confirm')
    failNext = true
    press('KeyC')
    await wait(UNDO_MS)
    expect(await screen.findByTestId('review-card')).toHaveAttribute('aria-label', 'V1')
    expect(screen.getByRole('alert')).toHaveTextContent('다른 기기에서 먼저 수정되었습니다.')
  })

  it('되돌리면 요청을 보내지 않는다', async () => {
    items = [entry('visit', 'V1')]
    visits = [visitOf('V1')]
    show()
    await screen.findByTestId('review-confirm')
    press('KeyX')
    expect(screen.queryByTestId('review-card')).toBeNull()
    press('KeyZ')
    expect(title()).toBe('V1')
    await wait(UNDO_MS * 2)
    expect(calls).toEqual([])
  })
})

describe('확인함: 일정 위치', () => {
  it('장소를 검색해 정하고, 확정과 제외와 수정은 하지 않는다', async () => {
    items = [entry('card_place', 'C1', { title: '찻집', subtitle: '골목 안' })]
    show()
    await screen.findByTestId('review-card-place')
    expect(title()).toBe('찻집')
    for (const id of ['review-confirm', 'review-exclude', 'review-edit'])
      expect(screen.queryByTestId(id)).toBeNull()
    for (const code of ['KeyC', 'KeyX', 'KeyE', 'KeyS', 'Digit1']) press(code)
    expect(title()).toBe('찻집')

    const search = async (index: number) => {
      fireEvent.change(screen.getByTestId('place-query'), { target: { value: 'つばめ' } })
      fireEvent.click(screen.getByTestId('place-run'))
      fireEvent.click((await screen.findAllByTestId('place-result'))[index])
    }
    await search(1)
    expect(screen.getByRole('alert')).toHaveTextContent('위치가 없는 장소입니다')
    await search(0)
    expect(screen.queryByTestId('review-card')).toBeNull()
    expect(calls).toEqual([])
    await wait(UNDO_MS)
    await waitFor(() => expect(calls).toHaveLength(1))
    expect(calls[0]).toEqual({
      method: 'PATCH',
      path: '/api/v1/cards/{cardId}',
      id: 'C1',
      body: {
        version: 3,
        geom: { lat: 35.1, lng: 139.1 },
        external_provider: 'google',
        external_place_id: 'g1',
        place_name: '喫茶つばめ',
        address: '東京都',
      },
    })
  })

  it('종류로 거르고 건수를 보인다', async () => {
    items = [entry('visit', 'V1'), entry('card_place', 'C1')]
    visits = [visitOf('V1')]
    show()
    await screen.findByTestId('review-card')
    expect(screen.getByTestId('review-filter-visit')).toHaveTextContent('방문 1')
    fireEvent.click(screen.getByTestId('review-filter-card_place'))
    await waitFor(() => expect(title()).toBe('C1'))
  })

  it('일본어 화면에는 한글이 없다', async () => {
    await i18n.changeLanguage('ja')
    items = [entry('visit', 'V1', { title: '' }), entry('card_place', 'C1', { title: '喫茶' })]
    visits = [visitOf('V1')]
    show()
    await screen.findAllByTestId('review-place')
    expect(document.body.innerHTML).not.toMatch(HANGUL)
    press('KeyJ')
    await screen.findByTestId('review-card-place')
    expect(document.body.innerHTML).not.toMatch(HANGUL)
  })
})
