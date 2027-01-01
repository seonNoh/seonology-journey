import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/api/client'
import { qk } from '@/api/keys'
import type { PlaceDetail as Detail, VisitDish, WishPlace } from '@/api/types'
import i18n from '@/app/i18n'
import { PlaceDetail } from './PlaceDetail'
import { detailOf, failed, mockGet, open, place, reply, sent, visit } from './testKit'
import { directionsUrl, movedLeftAt, otherNames, readable, webUrl } from './text'

let replies: Record<string, unknown>
beforeEach(async () => {
  await i18n.changeLanguage('ko')
  replies = mockGet()
})
afterEach(() => vi.restoreAllMocks())

const show = (over: Partial<Detail> = {}, query = '') => {
  replies['/api/v1/places/{id}'] = detailOf(over)
  return open(`/places/p1${query}`, <PlaceDetail id="p1" heading="h1" />)
}
const dish = (over: Partial<VisitDish> = {}): VisitDish => ({
  id: 'd1',
  visit_id: 'v1',
  name: 'アジフライ',
  name_ko: '전갱이튀김',
  price: { minor: 1180, currency: 'JPY' },
  liked_by: [],
  disliked_by: [],
  comment: null,
  version: 2,
  ...over,
})
const wish = (over: Partial<WishPlace> = {}): WishPlace => ({
  id: 'w1',
  place_id: 'p1',
  added_by: 'K',
  liked_by: ['K'],
  tags: [],
  notify_nearby: true,
  version: 7,
  created_at: '2027-01-01T00:00:00Z',
  ...over,
})

describe('글 고르기', () => {
  it('일본어 화면에서는 한글이 든 외부 자료를 뺀다', () => {
    expect(readable('해운대구', 'ja')).toBeNull()
    expect(readable('해운대구', 'ko')).toBe('해운대구')
    expect(readable('新宿区', 'ja')).toBe('新宿区')
    expect(readable(null, 'ko')).toBeNull()
  })

  it('이름 아래에는 겹치지 않는 이름만 적는다', () => {
    expect(otherNames(place('p1', { alias: '생선집' }), 'ko')).toEqual(['p1 식당', 'p1食堂'])
    expect(otherNames(place('p1'), 'ja')).toEqual([])
    const korean = place('p1', { name: { original: '바다식당', ko: '바다식당', ja: '海の食堂' } })
    expect(otherNames(korean, 'ja')).toEqual([])
  })

  it('http와 https가 아닌 주소는 열지 않는다', () => {
    expect(webUrl('javascript:alert(1)')).toBeNull()
    expect(webUrl('not a url')).toBeNull()
    expect(webUrl('https://a.invalid/x')?.hostname).toBe('a.invalid')
  })

  it('길찾기에는 좌표와 Google 장소 번호를 보낸다', () => {
    const q = (p: Parameters<typeof directionsUrl>[0]) => new URL(directionsUrl(p)).searchParams
    const geom = { lat: 35.1, lng: 139.2 }
    expect(q({ geom }).get('destination')).toBe('35.1,139.2')
    expect(q({ geom }).has('destination_place_id')).toBe(false)
    expect(q({ geom, google_place_id: 'G' }).get('destination_place_id')).toBe('G')
  })

  it('도착 시각을 옮기면 머문 시간을 유지한다', () => {
    expect(movedLeftAt(visit('v'), '2027-01-11T00:00:00.000Z')).toBe('2027-01-11T01:00:00.000Z')
    expect(movedLeftAt(visit('v', { left_at: null }), '2027-01-11T00:00:00.000Z')).toBeNull()
  })
})

describe('상세', () => {
  it('두 사람의 평점, 방문 횟수, 1인 금액을 보이고 금액 숨김을 따른다', async () => {
    const first = show()
    // 이름을 알기 전에는 「상대」로 그리지 않는다
    expect(await screen.findByTestId('place-stars')).toHaveTextContent('나4.5또 가고 싶음')
    expect(screen.getByTestId('place-stars')).toHaveTextContent('kkogu4.0보통')
    expect(screen.getByTestId('place-facts')).toHaveTextContent('1회 방문 · 한 사람 2,130엔')
    first.unmount()
    replies['/api/v1/me/settings'] = { hide_amounts: true, version: 1 }
    show({ visits: [visit('v1', { dishes: [dish()] })] })
    await waitFor(() =>
      expect(screen.getByTestId('place-facts')).toHaveTextContent('한 사람 •••••'),
    )
    expect(screen.getByTestId('place-detail').textContent).not.toMatch(/\d엔/)
  })

  it('Hot Pepper와 Google 구역은 값이 있을 때만 출처와 함께 보인다', async () => {
    const first = show()
    await screen.findByTestId('place-detail')
    expect(screen.queryByTestId('place-hotpepper')).toBeNull()
    expect(screen.queryByTestId('place-google')).toBeNull()
    first.unmount()
    show({
      hotpepper: {
        budget: '2001～3000円',
        closed_days: '日曜日',
        url: 'https://www.hotpepper.jp/x/',
        attribution: 'x',
      },
      google: {
        rating: 4.2,
        user_rating_count: 318,
        opening_hours: ['월요일: 11:00~21:00'],
        open_now: true,
        google_maps_uri: 'https://www.google.com/maps/x',
        photos: [{ url: 'https://p.invalid/1', authors: [{ name: 'Mock Author' }] }],
      },
    })
    const hp = await screen.findByTestId('place-hotpepper')
    expect(hp).toHaveTextContent('日曜日')
    expect(within(hp).getByTestId('attribution-hotpepper')).toBeInTheDocument()
    const google = screen.getByTestId('place-google')
    expect(within(google).getByTestId('attribution-google')).toHaveAttribute('translate', 'no')
    expect(within(google).getByTestId('attribution-photo')).toHaveTextContent('Mock Author')
    expect(google).toHaveTextContent('월요일')
  })

  it('일본어 화면에는 한글 지역과 Google의 한국어 영업시간을 보이지 않는다', async () => {
    await i18n.changeLanguage('ja')
    show({
      place: place('p1', { area_name: '해운대구', source: 'tourapi', attribution: '한국관광공사' }),
      google: {
        opening_hours: ['월요일: 11:00~21:00'],
        google_maps_uri: 'https://www.google.com/maps/x',
        photos: [],
      },
    })
    const el = await screen.findByTestId('place-detail')
    expect(el).toHaveTextContent('韓国観光公社')
    // 숨은 탭과 속성까지 본다. 여행 통계의 이름도 자료에 한글이 없다
    expect(el.innerHTML).not.toMatch(/[\uac00-\ud7af]/)
  })
})

describe('찜', () => {
  it('찜이 없으면 추가하고, 내 찜은 해제한다', async () => {
    const post = vi.spyOn(api, 'POST').mockResolvedValue(reply(wish()))
    const first = show()
    await waitFor(() => expect(screen.getByTestId('place-wish')).toBeEnabled())
    await userEvent.click(screen.getByTestId('place-wish'))
    expect(sent(post)).toMatchObject({ path: '/api/v1/wishes', body: { place_id: 'p1' } })
    first.unmount()

    const del = vi.spyOn(api, 'DELETE').mockResolvedValue(reply(undefined))
    show({ wish: wish({ added_by: 'S', liked_by: ['S'] }) })
    await waitFor(() => expect(screen.getByTestId('place-wish')).toBeEnabled())
    expect(screen.getByTestId('place-wish')).toHaveTextContent('찜 해제')
    await userEvent.click(screen.getByTestId('place-wish'))
    expect(sent(del)).toMatchObject({ path: '/api/v1/wishes/{id}', id: 'w1' })
  })

  it('상대의 찜에는 liked로 표시한다', async () => {
    const patch = vi.spyOn(api, 'PATCH').mockResolvedValue(reply(wish()))
    show({ wish: wish() })
    await waitFor(() => expect(screen.getByTestId('place-wish')).toBeEnabled())
    expect(screen.getByTestId('wish-note')).toHaveTextContent('kkogu 찜')
    await userEvent.click(screen.getByTestId('place-wish'))
    expect(sent(patch)).toMatchObject({ id: 'w1', body: { version: 7, liked: true } })
  })
})

describe('방문', () => {
  const openVisits = async () => userEvent.click(await screen.findByTestId('place-tab-visits'))

  it('수정에는 버전을 보내고, 고치지 않은 시각은 초까지 그대로이다', async () => {
    const patch = vi.spyOn(api, 'PATCH').mockResolvedValue(reply(visit('v1')))
    show()
    await openVisits()
    await userEvent.click(screen.getByTestId('visit-edit'))
    expect(screen.getByTestId('visit-at')).toHaveValue('2027-01-10T12:00')
    await userEvent.type(screen.getByTestId('visit-note'), '창가 자리')
    await userEvent.click(screen.getByTestId('visit-save'))
    expect(sent(patch)).toEqual({
      path: '/api/v1/visits/{id}',
      id: 'v1',
      body: {
        version: 4,
        arrived_at: '2027-01-10T03:00:30.000Z',
        left_at: '2027-01-10T04:00:30.000Z',
        visitors: ['K', 'S'],
        note: '창가 자리',
      },
    })
  })

  it('평가는 버전 없이 세 칸을 함께 보내고, 고른 것을 다시 누르면 지운다', async () => {
    const put = vi.spyOn(api, 'PUT').mockResolvedValue(reply(visit('v1')))
    show({
      visits: [
        visit('v1', { ratings: [{ user_sub: 'S', stars: 4, again: 0, comment: '자리가 넓다' }] }),
      ],
    })
    await openVisits()
    await screen.findByText('평가 수정')
    await userEvent.click(screen.getByTestId('visit-rate'))
    expect(screen.getByTestId('rating-save')).toBeDisabled()
    await userEvent.click(screen.getByRole('radio', { name: '5점 중 5점' }))
    await userEvent.click(screen.getByTestId('again-0'))
    await userEvent.click(screen.getByTestId('rating-save'))
    expect(sent(put)).toEqual({
      path: '/api/v1/visits/{id}/rating',
      id: 'v1',
      body: { stars: 5, again: null, comment: '자리가 넓다' },
    })
  })

  it('메뉴 평가는 1과 -1을 보내고, 고른 것을 다시 누르면 0을 보낸다', async () => {
    const patch = vi.spyOn(api, 'PATCH').mockResolvedValue(reply(dish()))
    show({ visits: [visit('v1', { dishes: [dish({ liked_by: ['S'], disliked_by: ['K'] })] })] })
    await openVisits()
    await screen.findByText('kkogu 아쉬움')
    expect(screen.getByTestId('dish-good')).toHaveAttribute('aria-pressed', 'true')
    await userEvent.click(screen.getByTestId('dish-good'))
    await waitFor(() =>
      expect(screen.getByTestId('dish-bad')).toHaveAttribute('aria-disabled', 'false'),
    )
    await userEvent.click(screen.getByTestId('dish-bad'))
    expect(sent(patch, 0).body).toEqual({ version: 2, verdict: 0 })
    expect(sent(patch, 1).body).toEqual({ version: 2, verdict: -1 })
  })

  it('등록에서 이어지면 방문 기록을 한 번만 열고 주소에서 지운다', async () => {
    const post = vi
      .spyOn(api, 'POST')
      .mockImplementation(((_path: string, init: { body: { id: string } }) =>
        Promise.resolve(reply(visit(init.body.id)))) as never)
    show({ visits: [] }, '?visit=1')
    await userEvent.click(await screen.findByTestId('visit-save'))
    await waitFor(() => expect(screen.getByTestId('where')).toHaveTextContent(/^\/places\/p1$/))
    expect(sent(post).body).toMatchObject({
      place_id: 'p1',
      source: 'manual',
      state: 'confirmed',
      timezone: 'Asia/Tokyo',
      visitors: ['K', 'S'],
    })
    // 이어서 그 방문을 평가한다
    expect(await screen.findByTestId('stars-input')).toBeInTheDocument()
    expect(screen.queryByTestId('visit-save')).toBeNull()
  })
})

describe('메모', () => {
  const edit = async (text: string) => {
    await userEvent.click(await screen.findByTestId('place-tab-memo'))
    await userEvent.click(screen.getByTestId('memo-edit'))
    await userEvent.clear(screen.getByTestId('memo-input'))
    await userEvent.type(screen.getByTestId('memo-input'), text)
  }

  it('profile_version을 보내고, 메모가 없던 장소에는 보내지 않는다', async () => {
    const patch = vi.spyOn(api, 'PATCH').mockResolvedValue(reply(place('p1')))
    const first = show({ place: place('p1', { memo: '옛 메모', profile_version: 3 }) })
    await edit('새 메모')
    await userEvent.click(screen.getByTestId('memo-save'))
    expect(sent(patch).body).toEqual({ profile_version: 3, memo: '새 메모' })
    first.unmount()
    show()
    await edit('첫 메모')
    await userEvent.click(screen.getByTestId('memo-save'))
    expect(sent(patch, 1).body).toEqual({ memo: '첫 메모' })
  })

  it('충돌하면 두 글을 보이고, 고르기 전에는 저장하지 않는다', async () => {
    const patch = vi
      .spyOn(api, 'PATCH')
      .mockResolvedValueOnce(failed(409, 'VERSION_CONFLICT'))
      .mockResolvedValue(reply(place('p1')))
    show({ place: place('p1', { memo: '옛 메모', profile_version: 3 }) })
    await edit('내 메모')
    replies['/api/v1/places/{id}'] = detailOf({
      place: place('p1', { memo: '상대 메모', profile_version: 4 }),
    })
    await userEvent.click(screen.getByTestId('memo-save'))
    const clash = await screen.findByTestId('memo-clash')
    expect(clash).toHaveTextContent('상대 메모')
    expect(clash).toHaveTextContent('내 메모')
    expect(screen.getByTestId('memo-save')).toBeDisabled()
    await userEvent.click(screen.getByTestId('memo-use-mine'))
    await userEvent.click(screen.getByTestId('memo-save'))
    expect(sent(patch, 1).body).toEqual({ profile_version: 4, memo: '내 메모' })
  })

  it('동기화로 저장된 메모가 바뀌어도 덮어쓰지 않는다', async () => {
    const { qc } = show({ place: place('p1', { memo: '옛 메모', profile_version: 3 }) })
    await edit('내 메모')
    replies['/api/v1/places/{id}'] = detailOf({
      place: place('p1', { memo: '상대 메모', profile_version: 4 }),
    })
    await qc.invalidateQueries({ queryKey: qk.place('p1') })
    expect(await screen.findByTestId('memo-clash')).toBeInTheDocument()
    await userEvent.click(screen.getByTestId('memo-use-theirs'))
    expect(screen.getByTestId('memo-input')).toHaveValue('상대 메모')
  })
})
