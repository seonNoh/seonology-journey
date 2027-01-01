import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/api/client'
import type { SavedPlace } from '@/api/types'
import i18n from '@/app/i18n'
import type { MapProps } from '@/components/mapTypes'
import { PlacesPage } from '@/pages/PlacesPage'
import { mockGet, open, place } from '../detail/testKit'
import { placeMarkers } from './markers'

/** 지도가 받은 값. 배열이 바뀌면 실제 지도는 전체 범위로 돌아간다 */
const maps: MapProps[] = []
vi.mock('@/components/LazyMap', () => ({
  LazyMap: (props: MapProps) => {
    maps.push(props)
    return (
      <div data-testid="map">
        {props.markers.map((m) => (
          <button key={m.id} type="button" onClick={() => props.onMarkerClick?.(m.id)}>
            {`pin ${m.id}`}
          </button>
        ))}
      </div>
    )
  },
}))

const width = (px: number) => {
  window.matchMedia = ((query: string) => ({
    matches: px >= Number(/min-width: (\d+)px/.exec(query)?.[1] ?? Infinity),
    addEventListener: () => {},
    removeEventListener: () => {},
  })) as never
}
const original = window.matchMedia
const scrolled: string[] = []
let items: SavedPlace[]

beforeEach(async () => {
  await i18n.changeLanguage('ko')
  maps.length = 0
  scrolled.length = 0
  width(1440)
  items = [place('p1'), place('p2', { average_stars: null, wished: true }), place('p3')]
  mockGet({ '/api/v1/places': { items, nextCursor: null } })
  Element.prototype.scrollIntoView = function (this: HTMLElement, o) {
    scrolled.push(`${this.dataset.rowId} ${(o as ScrollIntoViewOptions).block}`)
  }
})
afterEach(() => {
  window.matchMedia = original
  vi.restoreAllMocks()
})

const show = (query = '') => open(`/places${query}`, <PlacesPage />, '/places')
const rows = () => within(screen.getByTestId('place-list')).getAllByTestId('place-row')
const last = () => maps[maps.length - 1]

describe('핀', () => {
  it('평점, 찜, 분류 색의 점 순서로 그린다', () => {
    const [a, b, c] = placeMarkers(
      [items[0], items[1], place('p4', { average_stars: null })],
      'ko',
      i18n.t,
    )
    expect(a).toMatchObject({ text: '4.5', label: 'p1 식당, 5점 중 4.5점' })
    expect(b).toMatchObject({ text: '찜', label: 'p2 식당' })
    expect(c).toMatchObject({ text: undefined, color: 'var(--color-cat-dining)' })
  })
})

describe('목록과 지도', () => {
  it('행을 가리키거나 초점을 옮기면 hoverId만 바뀌고 markers는 같은 배열이다', async () => {
    show()
    await screen.findByTestId('place-list')
    const [first, second] = rows()
    const { markers } = last()
    expect(markers).toHaveLength(3)
    // React는 pointerenter를 pointerover로 만든다
    fireEvent.pointerOver(first)
    expect(last().hoverId).toBe('p1')
    fireEvent.pointerOut(first)
    expect(last().hoverId).toBeNull()
    fireEvent.focusIn(second)
    expect(last().hoverId).toBe('p2')
    expect(last().markers).toBe(markers)
  })

  it('넓은 화면: 핀을 누르면 행을 고르고 보이게 하며 상세를 지도 아래에 연다', async () => {
    show()
    await screen.findByTestId('place-list')
    await userEvent.click(screen.getByText('pin p3'))
    expect(scrolled).toEqual(['p3 nearest'])
    expect(screen.getByTestId('where')).toHaveTextContent('/places?place=p3')
    expect(rows()[2]).toHaveAttribute('aria-current', 'true')
    expect(last()).toMatchObject({ selectedId: 'p3', focusId: 'p3' })
    expect(await screen.findByTestId('place-detail')).toBeInTheDocument()
    await userEvent.click(screen.getByTestId('place-close'))
    expect(screen.getByTestId('where')).toHaveTextContent(/^\/places$/)
  })

  it('좁은 화면: 행은 상세 화면의 링크이고, 지도는 눌러야 받으며, 핀만 눌러서는 상세를 읽지 않는다', async () => {
    width(390)
    show()
    await screen.findByTestId('place-list')
    expect(rows()[0]).toHaveAttribute('href', '/places/p1')
    expect(maps).toHaveLength(0)
    await userEvent.click(screen.getByTestId('place-show-map'))
    await userEvent.click(screen.getByText('pin p2'))
    const card = screen.getByTestId('place-map-card')
    expect(within(card).getByTestId('place-row')).toHaveAttribute('href', '/places/p2')
    // 상세는 Google 하루 한도를 쓴다
    expect(vi.mocked(api.GET).mock.calls.map((c) => c[0] as string)).not.toContain(
      '/api/v1/places/{id}',
    )
    await userEvent.click(screen.getByTestId('place-show-list'))
    expect(scrolled).toEqual(['p2 nearest'])
  })

  it('칩은 주소를 바꾸고 바로가기는 추천, 내 지도, 지난 기록으로 간다', async () => {
    show('?area=13104')
    await screen.findByTestId('place-list')
    expect(screen.getByTestId('place-area')).toHaveTextContent('新宿区')
    await userEvent.click(screen.getByTestId('status-wished'))
    await userEvent.selectOptions(screen.getByTestId('place-category'), 'cafe')
    expect(screen.getByTestId('where')).toHaveTextContent(
      '/places?area=13104&status=wished&category=cafe',
    )
    await waitFor(() =>
      expect(vi.mocked(api.GET).mock.lastCall?.[1]).toMatchObject({
        params: { query: { area: '13104', status: 'wished', category: 'cafe' } },
      }),
    )
    const links = within(screen.getByTestId('place-shortcuts')).getAllByRole('link')
    expect(links.map((a) => a.getAttribute('href'))).toEqual([
      '/discover?kind=nearby',
      '/discover?kind=revisit',
      '/discover?kind=weekend',
      '/places/map',
      '/places/import',
    ])
  })

  it('add=1은 등록을 열고 주소에서 지운다. 화면 캡처를 올리는 칸은 없다', async () => {
    show('?add=1')
    expect(await screen.findByTestId('register-place')).toBeInTheDocument()
    expect(screen.getByTestId('where')).toHaveTextContent(/^\/places$/)
    expect(document.querySelector('input[type=file]')).toBeNull()
  })
})
