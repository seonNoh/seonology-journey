import { describe, expect, it } from 'vitest'
import {
  formatCountdown,
  formatDistance,
  formatPeriod,
  isoToZonedLocal,
  isValidTimeZone,
  zonedLocalToIso,
} from './format'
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
