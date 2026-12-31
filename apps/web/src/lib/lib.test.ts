import { describe, expect, it } from 'vitest'
import {
  formatAmount,
  formatCountdown,
  formatDistance,
  formatLongDate,
  formatPeriod,
  isoToZonedLocal,
  isValidTimeZone,
  todayIn,
  zonedLocalToIso,
} from './format'
import { googleDirectionsUrl, mapsTravelMode } from './mapsUrl'
import { decodePolyline, encodePolyline } from './polyline'
import { sha256Hex } from './sha256'

describe('format', () => {
  it('시간대별 현지 시각과 ISO를 서로 바꾼다', () => {
    expect(zonedLocalToIso('2026-12-03T09:30', 'Asia/Tokyo')).toBe('2026-12-03T00:30:00.000Z')
    expect(isoToZonedLocal('2026-12-03T00:30:00.000Z', 'Asia/Tokyo')).toBe('2026-12-03T09:30')
    expect(isoToZonedLocal('2026-12-03T00:30:00.000Z', 'Asia/Seoul')).toBe('2026-12-03T09:30')
    expect(isoToZonedLocal(null, 'Asia/Tokyo')).toBe('')
    expect(zonedLocalToIso('잘못된 값', 'Asia/Tokyo')).toBeNull()
  })

  it('IANA 시간대 이름을 검사한다', () => {
    expect(isValidTimeZone('Europe/Paris')).toBe(true)
    expect(isValidTimeZone('Asia/Tokyo')).toBe(true)
    expect(isValidTimeZone('Paris')).toBe(false)
    expect(isValidTimeZone('')).toBe(false)
  })

  it('기간·거리·카운트다운 표기', () => {
    expect(formatPeriod('2026-12-03', '2026-12-07')).toBe('2026.12.03 – 12.07')
    expect(formatPeriod('2026-12-30', '2027-01-02')).toBe('2026.12.30 – 2027.01.02')
    expect(formatPeriod('2026-12-03', '2026-12-03')).toBe('2026.12.03')
    expect(formatDistance(85)).toMatch(/85\s?m/)
    expect(formatCountdown(3_725_000)).toBe('01:02:05')
  })

  it('금액은 언어별 통화 이름을 붙이고 다른 통화는 코드를 붙인다', () => {
    expect(formatAmount(3482, 'JPY', 'ko')).toBe('3,482엔')
    expect(formatAmount(3482, 'JPY', 'ja')).toBe('3,482円')
    expect(formatAmount(48000, 'KRW', 'ko-KR')).toBe('48,000원')
    expect(formatAmount(48000, 'KRW', 'ja-JP')).toBe('48,000ウォン')
    expect(formatAmount(12.5, 'USD', 'ko')).toBe('12.50 USD')
    expect(formatAmount(-1500, 'JPY', 'ko')).toBe('-1,500엔')
    expect(formatAmount(1, '??', 'ko')).toBe('1.00 ??')
  })

  it('날짜는 요일을 붙이고 올해가 아니면 연도를 붙인다', () => {
    expect(formatLongDate('2026-12-29', 'ko', '2026-12-31')).toBe('12월 29일 화요일')
    expect(formatLongDate('2026-12-29', 'ja', '2026-12-31')).toBe('12月29日(火)')
    expect(formatLongDate('2027-01-02', 'ko', '2026-12-31')).toBe('2027년 1월 2일 토요일')
    expect(formatLongDate('2027-01-02', 'ja', '2026-12-31')).toBe('2027年1月2日(土)')
  })

  it('오늘은 지정한 시간대로 정한다', () => {
    const now = new Date('2026-12-31T16:00:00Z')
    expect(todayIn('Asia/Tokyo', now)).toBe('2027-01-01')
    expect(todayIn('UTC', now)).toBe('2026-12-31')
  })
})

describe('polyline', () => {
  it('인코딩한 경로를 그대로 푼다', () => {
    const pts: [number, number][] = [
      [139.7006, 35.6896],
      [139.1074, 35.2326],
    ]
    const back = decodePolyline(encodePolyline(pts))
    expect(back).toHaveLength(2)
    expect(back[1]![0]).toBeCloseTo(139.1074, 5)
    expect(back[1]![1]).toBeCloseTo(35.2326, 5)
  })

  it('형식이 틀리면 빈 배열', () => {
    expect(decodePolyline('')).toEqual([])
    expect(decodePolyline('!!!')).toEqual([])
  })
})

describe('sha256', () => {
  it('빈 파일과 문자열의 SHA-256', async () => {
    expect(await sha256Hex(new Blob([]))).toBe(
      'e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855',
    )
    expect(await sha256Hex(new Blob(['abc']))).toBe(
      'ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad',
    )
  })
})

describe('googleDirectionsUrl', () => {
  it('좌표가 있으면 좌표로, 없으면 역 이름으로 대중교통 길찾기 주소를 만든다', () => {
    expect(
      googleDirectionsUrl(
        { name: '東京', geom: { lat: 35.681236, lng: 139.767125 } },
        { name: '新宿', geom: { lat: 35.690921, lng: 139.700258 } },
      ),
    ).toBe(
      'https://www.google.com/maps/dir/?api=1&origin=35.681236%2C139.767125&destination=35.690921%2C139.700258&travelmode=transit',
    )
    expect(googleDirectionsUrl('東京駅', '京都駅')).toBe(
      'https://www.google.com/maps/dir/?api=1&origin=%E6%9D%B1%E4%BA%AC%E9%A7%85&destination=%E4%BA%AC%E9%83%BD%E9%A7%85&travelmode=transit',
    )
    expect(googleDirectionsUrl({ name: '서울역' }, '강남 역')).toBe(
      'https://www.google.com/maps/dir/?api=1&origin=%EC%84%9C%EC%9A%B8%EC%97%AD&destination=%EA%B0%95%EB%82%A8+%EC%97%AD&travelmode=transit',
    )
  })

  it('출발지나 도착지가 비면 주소를 만들지 않는다', () => {
    expect(googleDirectionsUrl(' ', '新宿')).toBeNull()
    expect(googleDirectionsUrl({ name: '' }, '新宿')).toBeNull()
  })

  it('도보·자동차 길찾기 주소를 만든다', () => {
    expect(googleDirectionsUrl('新宿', '渋谷', 'walking')).toContain('&travelmode=walking')
    expect(googleDirectionsUrl('新宿', '渋谷', 'driving')).toContain('&travelmode=driving')
  })

  it('교통 카드의 이동 수단을 travelmode로 바꾸고, 항공편은 제외한다', () => {
    expect(mapsTravelMode('shinkansen')).toBe('transit')
    expect(mapsTravelMode('bus')).toBe('transit')
    expect(mapsTravelMode(undefined)).toBe('transit')
    expect(mapsTravelMode('taxi')).toBe('driving')
    expect(mapsTravelMode('walk')).toBe('walking')
    expect(mapsTravelMode('flight')).toBeNull()
  })
})
