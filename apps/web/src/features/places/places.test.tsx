import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { SavedPlace } from '@/api/types'
import i18n from '@/app/i18n'
import {
  GoogleAttribution,
  GooglePhotoAuthors,
  HotPepperAttribution,
  PlaceAttribution,
  WeatherAttribution,
} from './Attribution'
import { placeMeta, placeName } from './placeMeta'
import { PlaceRow } from './PlaceRow'
import { StarsInput } from './Stars'

const place = {
  id: 'p1',
  source: 'overture',
  name: { original: 'みなと食堂', ko: '미나토 식당', ja: null },
  category: 'restaurant',
  area_name: '중앙구',
  visit_count: 3,
  average_stars: 4.25,
} as SavedPlace

beforeEach(() => i18n.changeLanguage('ko'))

describe('출처 문구', () => {
  it('Google Maps는 번역하지 않고 정해진 크기와 색으로 한 줄에 쓴다', () => {
    render(<GoogleAttribution />)
    const el = screen.getByText('Google Maps')
    expect(el).toHaveAttribute('translate', 'no')
    // text-sub는 14px이다. 정책은 12~16px, 굵기 400, #5E5E5E 또는 흰색만 허용한다
    expect(el).toHaveClass('whitespace-nowrap', 'text-sub', 'font-normal', 'text-[#5e5e5e]')
    // 기본 색을 지운 토큰 파일에는 text-white가 없어 값을 직접 쓴다
    expect(el.className).toContain('[:root[data-theme=dark]_&]:text-[#ffffff]')
  })

  it('Hot Pepper와 Open-Meteo는 정해진 문구와 링크를 쓴다', () => {
    render(
      <>
        <HotPepperAttribution />
        <WeatherAttribution />
      </>,
    )
    expect(screen.getByTestId('attribution-hotpepper')).toHaveTextContent(
      'Powered by ホットペッパーグルメ Webサービス',
    )
    expect(screen.getByRole('link', { name: 'ホットペッパーグルメ Webサービス' })).toHaveAttribute(
      'href',
      'http://webservice.recruit.co.jp/',
    )
    expect(screen.getByRole('link', { name: 'Weather data by Open-Meteo.com' })).toHaveAttribute(
      'href',
      'https://open-meteo.com/',
    )
  })

  it.each([
    ['ko', 'overture', null, '© Overture Maps Foundation'],
    ['ko', 'overture', '© Overture Maps Foundation, Meta', '© Overture Maps Foundation, Meta'],
    ['ko', 'osm', null, '© OpenStreetMap contributors'],
    ['ko', 'tourapi', '한국관광공사', '한국관광공사'],
    ['ja', 'tourapi', '한국관광공사', '韓国観光公社'],
    ['ko', 'road_station', '国土交通省', '국토교통성'],
    ['ja', 'road_station', '国土交通省', '国土交通省'],
  ] as const)('%s 화면의 %s', async (lang, source, attribution, text) => {
    await i18n.changeLanguage(lang)
    render(<PlaceAttribution place={{ source, attribution }} />)
    expect(screen.getByTestId('attribution-place').textContent).toBe(text)
  })

  it('직접 등록한 장소에는 출처가 없다', () => {
    const { container } = render(<PlaceAttribution place={{ source: 'user', attribution: null }} />)
    expect(container).toBeEmptyDOMElement()
  })

  it('Google 사진의 작성자를 모두 보이고 주소가 있으면 잇는다', () => {
    render(
      <GooglePhotoAuthors
        authors={[{ name: 'A', uri: 'https://maps.example/a' }, { name: 'B' }]}
      />,
    )
    expect(screen.getByTestId('attribution-photo').textContent).toBe('사진: A, B')
    expect(screen.getByRole('link', { name: 'A' })).toHaveAttribute(
      'href',
      'https://maps.example/a',
    )
  })
})

describe('장소 이름과 분류', () => {
  it('별명, 화면 언어, 원래 이름 순서로 쓴다', () => {
    expect(placeName(place, 'ko')).toBe('미나토 식당')
    expect(placeName(place, 'ja')).toBe('みなと食堂')
    expect(placeName({ ...place, alias: '단골집' }, 'ja')).toBe('단골집')
  })

  it('모르는 분류는 기타로 그린다', () => {
    expect(placeMeta('new_kind' as never)).toBe(placeMeta('other'))
  })
})

describe('PlaceRow', () => {
  it('분류, 지역, 방문 횟수, 별점을 보이고 가리킨 장소를 알린다', async () => {
    const onHover = vi.fn()
    render(
      <MemoryRouter>
        <PlaceRow place={place} to="/places/p1" onHover={onHover} />
      </MemoryRouter>,
    )
    expect(screen.getByText('음식점 · 중앙구 · 3회 방문')).toBeInTheDocument()
    expect(screen.getByRole('img', { name: '5점 중 4.3점' })).toBeInTheDocument()
    await userEvent.hover(screen.getByTestId('place-row'))
    expect(onHover).toHaveBeenLastCalledWith('p1')
    await userEvent.unhover(screen.getByTestId('place-row'))
    expect(onHover).toHaveBeenLastCalledWith(null)
    await userEvent.tab()
    expect(onHover).toHaveBeenLastCalledWith('p1')
  })
})

describe('StarsInput', () => {
  it('고르고, 고른 별을 다시 누르면 지운다', async () => {
    const onChange = vi.fn()
    const { rerender } = render(<StarsInput value={null} onChange={onChange} label="내 별점" />)
    await userEvent.click(screen.getByRole('radio', { name: '5점 중 4점' }))
    expect(onChange.mock.calls).toEqual([[4]])
    rerender(<StarsInput value={4} onChange={onChange} label="내 별점" />)
    expect(screen.getByRole('radio', { name: '5점 중 4점' })).toBeChecked()
    await userEvent.click(screen.getByRole('radio', { name: '5점 중 4점' }))
    expect(onChange.mock.calls).toEqual([[4], [null]])
  })
})
