import { fireEvent, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/api/client'
import type { PlaceCandidate } from '@/api/types'
import i18n from '@/app/i18n'
import { failed, mockGet, open, place, reply, sent } from '../detail/testKit'
import { countryAt, resolveBody, typedName } from './draft'
import { RegisterSheet } from './RegisterSheet'

vi.mock('@/lib/env', async (load) => {
  const { env } = await load<typeof import('@/lib/env')>()
  return { env: { ...env, mapProvider: 'mock' } }
})

const candidate = (over: Partial<PlaceCandidate> = {}): PlaceCandidate => ({
  name: { original: '灯台カフェ', ko: '등대 카페', ja: '灯台カフェ' },
  category: 'cafe',
  address: null,
  geom: { lat: 35.7, lng: 139.7 },
  catalog_id: 'c1',
  google_place_id: null,
  confidence: 0.9,
  ...over,
})
const google = candidate({ catalog_id: null, google_place_id: 'G1', geom: null, category: null })

let posts: Record<string, () => never>
const onDone = vi.fn()

beforeEach(async () => {
  await i18n.changeLanguage('ko')
  onDone.mockClear()
  mockGet()
  posts = {
    '/api/v1/places:resolve': () => reply({ items: [candidate()], nextCursor: null }),
    '/api/v1/places': () => reply(place('p9')),
    '/api/v1/wishes': () => reply({ id: 'w', place_id: 'p9' }),
  }
  vi.spyOn(api, 'POST').mockImplementation(((path: string) =>
    Promise.resolve(posts[path]())) as never)
})
afterEach(() => vi.restoreAllMocks())

const calls = (path: string) => {
  const spy = vi.mocked(api.POST) as unknown as { mock: { calls: unknown[][] } }
  return spy.mock.calls.map((_, i) => sent(spy, i)).filter((c) => c.path === path)
}
const find = async (text: string) => {
  open('/places', <RegisterSheet onClose={() => {}} onDone={onDone} />)
  await userEvent.type(screen.getByTestId('register-input'), text)
  await userEvent.click(screen.getByTestId('register-find'))
}

describe('입력 읽기', () => {
  it('주소만 있으면 url, 섞인 글은 text로 보낸다', () => {
    expect(resolveBody(' https://maps.app.goo.gl/x ')).toEqual({ url: 'https://maps.app.goo.gl/x' })
    expect(resolveBody('등대 https://naver.me/x')).toEqual({ text: '등대 https://naver.me/x' })
  })

  it('이름으로 적은 글만 이름으로 쓴다', () => {
    expect(typedName('등대 카페')).toBe('등대 카페')
    expect(typedName('등대 카페 https://naver.me/x')).toBe('등대 카페')
    for (const not of ['https://naver.me/x', '03-1234-5678', '가'.repeat(41), '첫 줄\n둘째 줄'])
      expect(typedName(not), not).toBe('')
  })

  it('국경 가까운 곳의 나라를 고른다', () => {
    for (const [name, lat, lng, country] of [
      ['도쿄', 35.68, 139.76, 'JP'],
      ['후쿠오카', 33.59, 130.4, 'JP'],
      ['대마도', 34.2, 129.29, 'JP'],
      ['서울', 37.56, 126.98, 'KR'],
      ['부산', 35.18, 129.07, 'KR'],
      ['제주', 33.5, 126.53, 'KR'],
      ['파리', 48.85, 2.35, 'OTHER'],
    ] as const)
      expect(countryAt({ lat, lng }), name).toBe(country)
  })
})

describe('등록', () => {
  it('우리 자료에 있는 곳은 누르면 바로 저장하고 찜한다', async () => {
    await find('등대')
    await userEvent.click(await screen.findByTestId('candidate'))
    await waitFor(() => expect(onDone).toHaveBeenCalledWith('p9', false))
    expect(calls('/api/v1/places')[0].body).toMatchObject({ catalog_id: 'c1' })
    expect(calls('/api/v1/wishes')[0].body).toMatchObject({ place_id: 'p9', source_url: null })
  })

  it('다녀온 곳을 고르면 찜하지 않고 방문 기록으로 잇는다', async () => {
    await find('등대')
    await userEvent.click(screen.getByTestId('register-target-visit'))
    await userEvent.click(await screen.findByTestId('candidate'))
    await waitFor(() => expect(onDone).toHaveBeenCalledWith('p9', true))
    expect(calls('/api/v1/wishes')).toHaveLength(0)
  })

  it('찜만 실패하면 다시 누를 때 장소를 또 만들지 않는다', async () => {
    posts['/api/v1/wishes'] = () => failed(500, 'INTERNAL')
    await find('등대')
    await userEvent.click(await screen.findByTestId('candidate'))
    await screen.findByText('서버에 문제가 생겼습니다.')
    expect(onDone).not.toHaveBeenCalled()
    posts['/api/v1/wishes'] = () => reply({ id: 'w', place_id: 'p9' })
    await userEvent.click(screen.getByTestId('candidate'))
    await waitFor(() => expect(onDone).toHaveBeenCalledTimes(1))
    expect(calls('/api/v1/places')).toHaveLength(1)
  })

  it('후보는 3곳까지 보인다', async () => {
    posts['/api/v1/places:resolve'] = () =>
      reply({ items: [1, 2, 3, 4].map((n) => candidate({ catalog_id: `c${n}` })) })
    await find('등대')
    expect(await screen.findAllByTestId('candidate')).toHaveLength(3)
  })

  it('Google에만 있는 곳은 이름, 분류, 핀을 모두 정하고 확인해야 저장한다', async () => {
    posts['/api/v1/places:resolve'] = () => reply({ items: [google] })
    await find('https://maps.app.goo.gl/x')
    expect(await screen.findByTestId('attribution-google')).toBeInTheDocument()
    await userEvent.click(screen.getByTestId('candidate'))
    // Google의 이름은 참고로만 보이고 칸에 채우지 않는다
    expect(screen.getByTestId('google-reference')).toHaveTextContent('등대 카페')
    expect(screen.getByTestId('confirm-name')).toHaveValue('')
    await userEvent.type(screen.getByTestId('confirm-name'), '바닷가 찻집')
    await userEvent.selectOptions(screen.getByTestId('confirm-category'), 'cafe')
    expect(screen.getByTestId('confirm-pin')).toBeDisabled()
    const map = await screen.findByTestId('pin-map')
    await userEvent.click(map)
    expect(screen.getByTestId('confirm-save')).toBeDisabled()
    await userEvent.click(screen.getByTestId('confirm-pin'))
    expect(screen.getByTestId('confirm-save')).toBeEnabled()
    // 핀을 다시 옮기면 다시 확인받는다
    fireEvent.click(map)
    expect(screen.getByTestId('confirm-save')).toBeDisabled()
    await userEvent.click(screen.getByTestId('confirm-pin'))
    await userEvent.click(screen.getByTestId('confirm-save'))
    await waitFor(() => expect(onDone).toHaveBeenCalled())
    const { body } = calls('/api/v1/places')[0]
    expect(body).toMatchObject({
      name: '바닷가 찻집',
      category: 'cafe',
      country_code: 'JP',
      google_place_id: 'G1',
    })
    expect(body).not.toHaveProperty('catalog_id')
    expect(body).not.toHaveProperty('address')
    expect(calls('/api/v1/wishes')[0].body).toMatchObject({
      source_url: 'https://maps.app.goo.gl/x',
    })
  })

  it('찾지 못해도 적은 이름으로 직접 등록할 수 있다', async () => {
    posts['/api/v1/places:resolve'] = () => failed(503, 'PROVIDER_UNAVAILABLE')
    await find('우리 동네 빵집')
    await userEvent.click(await screen.findByTestId('register-manual'))
    expect(screen.getByTestId('confirm-name')).toHaveValue('우리 동네 빵집')
    expect(screen.queryByTestId('google-reference')).toBeNull()
  })
})
