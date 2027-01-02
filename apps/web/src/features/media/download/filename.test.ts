import { describe, expect, it } from 'vitest'
import { cleanName, downloadName, formatBytes, uniqueNames, zipName } from './filename'

const media = (over: Partial<Parameters<typeof downloadName>[0]> = {}) => ({
  taken_at: '2026-12-31T15:04:05Z',
  taken_tz: 'Asia/Tokyo',
  created_at: '2027-01-02T00:00:00Z',
  mime_type: 'image/jpeg',
  original_name: 'IMG_0001.JPG',
  ...over,
})

describe('내려받는 원본의 이름', () => {
  it('촬영지의 시각을 앞에 붙인다', () => {
    expect(downloadName(media())).toBe('20270101_000405_IMG_0001.JPG')
    expect(downloadName(media({ taken_tz: 'America/New_York' }))).toBe(
      '20261231_100405_IMG_0001.JPG',
    )
    // 예전에 올린 사진의 시간대 형식
    expect(downloadName(media({ taken_tz: '-03:30' }))).toBe('20261231_113405_IMG_0001.JPG')
  })

  it('촬영 시각이 없으면 등록 시각을, 시간대를 모르면 일본 시각을 쓴다', () => {
    expect(downloadName(media({ taken_at: undefined, taken_tz: undefined }))).toBe(
      '20270102_090000_IMG_0001.JPG',
    )
    expect(downloadName(media({ taken_tz: 'Nowhere/City' }))).toMatch(/^20270101_000405_/)
  })

  it('경로 구분자와 제어 문자를 없애고, 이름이나 확장자가 없으면 채운다', () => {
    expect(cleanName('..\\a/b\u0000\u202e:c?.jpg ')).toBe('abc.jpg')
    expect(downloadName(media({ original_name: '../../etc/passwd' }))).toBe(
      '20270101_000405_etcpasswd.jpg',
    )
    expect(downloadName(media({ original_name: '사진 1.5배' }))).toBe(
      '20270101_000405_사진 1.5배.jpg',
    )
    expect(downloadName(media({ original_name: undefined, mime_type: 'video/quicktime' }))).toBe(
      '20270101_000405_video.mov',
    )
  })

  it('긴 이름은 글자 중간을 자르지 않고 200바이트로 줄인다', () => {
    const name = downloadName(media({ original_name: `${'가'.repeat(150)}.heic` }))
    expect(new TextEncoder().encode(name).length).toBeLessThanOrEqual(200)
    expect(name).toMatch(/^20270101_000405_가+\.heic$/)
  })

  it('같은 이름에는 번호를 붙인다. 대소문자만 달라도 같은 이름이다', () => {
    const unique = uniqueNames()
    expect(['a.jpg', 'A.JPG', 'a_2.jpg', 'a.jpg', 'b'].map(unique)).toEqual([
      'a.jpg',
      'A_2.JPG',
      'a_2_2.jpg',
      'a_3.jpg',
      'b',
    ])
  })

  it('zip의 이름과 크기 표시', () => {
    expect(zipName('도쿄/겨울 여행')).toBe('도쿄겨울 여행.zip')
    expect(zipName('..')).toBe('journey.zip')
    expect(zipName(undefined)).toBe('journey.zip')
    expect([0, 1, 1024 ** 2, 1.25 * 1024 ** 3].map(formatBytes)).toEqual([
      '0KB',
      '1KB',
      '1.0MB',
      '1.3GB',
    ])
  })
})
