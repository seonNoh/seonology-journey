import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { QueryClientProvider, type QueryClient } from '@tanstack/react-query'
import { act, configure, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, useLocation } from 'react-router'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/api/client'
import type { VisitedArea } from '@/api/types'
import { HIDDEN_AMOUNT, setLocalHideAmounts } from '@/app/amounts'
import i18n from '@/app/i18n'
import { createQueryClient } from '@/app/queryClient'
import { areas as jaAreas } from '@/app/locales/ja/areas'
import { LEVEL_OPACITY, levelOf, nationwideOrder, visitsByPrefecture } from './areaModel'
import { VisitedMap } from './index'

// 실제 경계 파일을 해석하므로 부하가 큰 기기에서는 기본 대기 시간(1초)을 넘긴다
configure({ asyncUtilTimeout: 10_000 })
vi.setConfig({ testTimeout: 30_000 })

const PUBLIC = resolve(import.meta.dirname, '../../../../public')

const area = (code: string, visit_count: number, over: Partial<VisitedArea> = {}): VisitedArea => ({
  code,
  name: { original: `原${code}`, ko: `지역${code}`, ja: `地域${code}` },
  prefecture: '東京都',
  visit_count,
  first_on: '2026-04-01',
  last_on: '2026-12-03',
  spent_minor_jpy: 12_345,
  ...over,
})

let areas: VisitedArea[]
let requested: string[]
let failing: Set<string>
let client: QueryClient

function Address() {
  const { search } = useLocation()
  return <output data-testid="address">{search}</output>
}

const open = (search = '') =>
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[`/places/map${search}`]}>
        <VisitedMap />
        <Address />
      </MemoryRouter>
    </QueryClientProvider>,
  )

const path = (code: string) => document.querySelector(`[data-code="${code}"]`)!

beforeEach(async () => {
  await i18n.changeLanguage('ko')
  setLocalHideAmounts(false)
  client = createQueryClient()
  client.setDefaultOptions({ queries: { ...client.getDefaultOptions().queries, retryDelay: 1 } })
  areas = [area('13104', 5), area('13101', 1), area('01101', 2, { prefecture: '北海道' })]
  requested = []
  failing = new Set()
  vi.spyOn(api, 'GET').mockImplementation((async (url: string, init: never) => {
    const response = new Response(null, { status: 200 })
    if (url === '/api/v1/areas/visited') {
      const { country } = (init as { params: { query: { country: string } } }).params.query
      const own = areas.filter((a) => a.code.startsWith('KR-') === (country === 'KR'))
      return {
        response,
        data: {
          country_code: country,
          visited: own.length,
          total: country === 'KR' ? 256 : 1892,
          areas: own,
          boundaries_url: 'https://example.invalid/areas/',
        },
      }
    }
    if (url === '/api/v1/places') return { response, data: { items: [], nextCursor: null } }
    return { response, data: { hide_amounts: false } }
  }) as never)
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string) => {
      requested.push(url)
      if (failing.has(url)) return new Response('', { status: 404 })
      return new Response(readFileSync(PUBLIC + url, 'utf8'))
    }),
  )
})

describe('받는 파일', () => {
  it('처음에는 방문이 가장 많은 도도부현 하나만 받는다', async () => {
    open()
    await screen.findByTestId('area-map')
    expect(requested).toEqual(['/areas/jp-13.topojson'])
    expect(screen.getByTestId('area-pref')).toHaveValue('13')
  })

  it('방문이 없으면 홋카이도를 받고 빈 목록을 알린다', async () => {
    areas = []
    open()
    await screen.findByTestId('area-map')
    expect(requested).toEqual(['/areas/jp-01.topojson'])
    expect(screen.getByTestId('area-list-empty')).toBeInTheDocument()
  })

  it('한국은 kr 하나만 받고 도도부현을 묻지 않는다', async () => {
    open('?country=KR')
    await screen.findByTestId('area-map')
    expect(requested).toEqual(['/areas/kr.topojson'])
    expect(screen.queryByTestId('area-pref')).toBeNull()
  })

  it('전국은 방문한 도도부현부터 하나씩 받고, 모든 조회를 다시 읽어도 경계 파일은 다시 받지 않는다', async () => {
    open('?pref=all')
    await waitFor(() => expect(requested).toHaveLength(47), { timeout: 20_000 })
    expect(requested.slice(0, 4).map((u) => u.slice(10, 12))).toEqual(['13', '01', '02', '03'])
    expect(new Set(requested).size).toBe(47)
    await waitFor(() => expect(screen.queryByTestId('area-loading')).toBeNull(), {
      timeout: 20_000,
    })
    await act(() => client.invalidateQueries())
    expect(requested).toHaveLength(47)
  }, 60_000)

  it('받지 못하면 알리고, 다시 시도하면 지도를 그린다', async () => {
    failing.add('/areas/jp-13.topojson')
    open()
    const alert = await screen.findByRole('alert')
    expect(screen.queryByTestId('area-map')).toBeNull()
    failing.clear()
    await userEvent.click(within(alert).getByRole('button'))
    await screen.findByTestId('area-map')
    expect(screen.queryByRole('alert')).toBeNull()
  })
})

describe('지도와 목록', () => {
  it('방문 횟수를 세 단계의 불투명도와 글자로 나타낸다', async () => {
    open()
    await screen.findByTestId('area-map')
    expect(path('13104')).toHaveAttribute('fill-opacity', String(LEVEL_OPACITY[3]))
    expect(path('13101')).toHaveAttribute('fill-opacity', String(LEVEL_OPACITY[1]))
    expect(path('13102')).toHaveAttribute('data-level', '0')
    expect(path('13104').querySelector('title')).toHaveTextContent('지역13104 · 5회')
    expect(screen.getAllByTestId('area-count').map((e) => e.textContent)).toContain('5')
    expect(screen.getAllByTestId('area-row')).toHaveLength(2)
  })

  it('미정 지역은 누를 수 없고 목록과 상세에도 나오지 않는다', async () => {
    areas.push(area('13000', 9))
    open('?pref=13&area=13000')
    await screen.findByTestId('area-map')
    const el = document.querySelector('[data-unassigned="13000"]')!
    expect(el).toHaveClass('pointer-events-none')
    expect(el).not.toHaveAttribute('data-code')
    await userEvent.setup({ pointerEventsCheck: 0 }).click(el)
    expect(screen.queryByTestId('area-detail')).toBeNull()
    expect(screen.getAllByTestId('area-row')).toHaveLength(2)
    await userEvent.click(screen.getByTestId('area-unvisited-toggle'))
    expect(screen.queryByText('所属未定地')).toBeNull()
    // 도쿄도 63개에서 미정 지역 1개와 다녀온 2개를 뺀다
    expect(screen.getAllByTestId('area-unvisited-row')).toHaveLength(60)
  })

  it('지역을 누르면 방문과 지출, 장소 링크를 보인다', async () => {
    open()
    await screen.findByTestId('area-map')
    await userEvent.click(path('13104'))
    const detail = await screen.findByTestId('area-detail')
    expect(within(detail).getByRole('heading', { level: 2 })).toHaveTextContent('지역13104')
    expect(screen.getByTestId('area-visits')).toHaveTextContent('5회')
    expect(screen.getByTestId('area-spent')).toHaveTextContent('12,345엔')
    expect(screen.getByTestId('area-places-link')).toHaveAttribute('href', '/places?area=13104')
    expect(screen.getByTestId('address')).toHaveTextContent('area=13104')
  })

  it('다녀오지 않은 지역은 방문이 없다고 알린다', async () => {
    open()
    await screen.findByTestId('area-map')
    await userEvent.click(path('13102'))
    expect(await screen.findByTestId('area-unvisited')).toBeInTheDocument()
    expect(screen.queryByTestId('area-spent')).toBeNull()
  })

  it('자판으로 목록에서 고르면 상세로, 닫으면 그 행으로 초점이 돌아온다', async () => {
    open()
    await screen.findByTestId('area-map')
    const row = screen.getAllByTestId('area-row')[0]
    row.focus()
    await userEvent.keyboard('{Enter}')
    const detail = await screen.findByTestId('area-detail')
    await waitFor(() => expect(within(detail).getByRole('heading', { level: 2 })).toHaveFocus())
    await userEvent.click(screen.getByTestId('area-close'))
    expect(screen.queryByTestId('area-detail')).toBeNull()
    expect(screen.getAllByTestId('area-row')[0]).toHaveFocus()
  })

  it('금액 숨김을 켜면 목록과 상세의 지출을 가린다', async () => {
    vi.mocked(api.GET).mockImplementation(
      ((original) => async (url: string, init: never) =>
        url.includes('settings')
          ? { response: new Response(), data: { hide_amounts: true } }
          : original(url as never, init))(
        vi.mocked(api.GET).getMockImplementation()! as never as (u: never, i: never) => unknown,
      ) as never,
    )
    setLocalHideAmounts(true)
    open('?area=13104')
    await screen.findByTestId('area-detail')
    await waitFor(() => expect(screen.getByTestId('area-spent')).toHaveTextContent(HIDDEN_AMOUNT))
    expect(document.body.textContent).not.toContain('12,345')
  })

  it('나라를 바꾸면 도도부현과 고른 지역을 지운다', async () => {
    open('?pref=13&area=13104')
    await screen.findByTestId('area-detail')
    await userEvent.click(screen.getByTestId('area-country-KR'))
    expect(screen.getByTestId('address')).toHaveTextContent(/^\?country=KR$/)
    expect(screen.queryByTestId('area-detail')).toBeNull()
  })
})

describe('값', () => {
  it('횟수의 단계와 도도부현의 순서', () => {
    expect([1, 2, 4, 5, 30].map(levelOf)).toEqual([1, 2, 2, 3, 3])
    const sums = visitsByPrefecture([area('27100', 2), area('13104', 1), area('13101', 1)])
    expect([...sums]).toEqual([
      ['13', 2],
      ['27', 2],
    ])
    const order = nationwideOrder(['27', '13'])
    expect(order.slice(0, 3)).toEqual(['27', '13', '01'])
    expect(new Set(order).size).toBe(47)
  })

  it('일본어 문구에 한글이 없다', () => {
    expect(JSON.stringify(jaAreas)).not.toMatch(/[\uac00-\ud7af]/)
  })
})

describe('경계선의 대비', () => {
  const css = readFileSync(resolve(PUBLIC, '../src/theme/tokens.css'), 'utf8')
  const tokens = (block: string) =>
    Object.fromEntries(
      [...block.matchAll(/--color-([\w-]+):\s*([^;]+);/g)].map((m) => [m[1], m[2].trim()]),
    ) as Record<string, string>
  const light = tokens(/@theme static \{([\s\S]*?)\n\}/.exec(css)![1])
  const dark = {
    ...light,
    ...tokens(/:root\[data-theme='dark'\] \{([\s\S]*?)\n\}/.exec(css)![1]),
  }
  const rgb = (map: Record<string, string>, name: string): number[] => {
    const ref = /^var\(--color-([\w-]+)\)$/.exec(map[name])
    return ref
      ? rgb(map, ref[1])
      : [1, 3, 5].map((i) => parseInt(map[name].slice(i, i + 2), 16) / 255)
  }
  const luminance = (c: number[]) => {
    const [r, g, b] = c.map((s) => (s <= 0.04045 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4))
    return 0.2126 * r + 0.7152 * g + 0.0722 * b
  }
  const contrast = (a: number[], b: number[]) => {
    const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x)
    return (hi + 0.05) / (lo + 0.05)
  }

  it.each([
    ['밝은', light],
    ['어두운', dark],
  ])('%s 화면: 경계선은 안쪽 색과 3:1 이상', (_, map) => {
    expect(contrast(rgb(map, 'line-strong'), rgb(map, 'bg'))).toBeGreaterThanOrEqual(3)
    for (const opacity of Object.values(LEVEL_OPACITY)) {
      // 반투명한 색은 지도의 바탕(bg-weak) 위에 겹친 색으로 계산한다
      const base = rgb(map, 'bg-weak')
      const fill = rgb(map, 'brand').map((c, i) => c * opacity + base[i] * (1 - opacity))
      expect(contrast(rgb(map, 'text'), fill), `불투명도 ${opacity}`).toBeGreaterThanOrEqual(3)
    }
  })
})
