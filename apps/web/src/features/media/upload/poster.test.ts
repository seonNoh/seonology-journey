import { describe, expect, it } from 'vitest'
import { fitWithin, POSTER_MAX_BYTES, POSTER_MAX_SIDE } from './poster'

describe('poster', () => {
  it('긴 변을 1600px 이하로 줄이고 비율을 지킨다', () => {
    expect(fitWithin(3840, 2160)).toEqual({ width: 1600, height: 900 })
    expect(fitWithin(1080, 1920)).toEqual({ width: 900, height: 1600 })
    expect(fitWithin(4000, 4000)).toEqual({ width: 1600, height: 1600 })
  })

  it('작은 영상은 키우지 않는다', () => {
    expect(fitWithin(640, 360)).toEqual({ width: 640, height: 360 })
    expect(fitWithin(1, 1)).toEqual({ width: 1, height: 1 })
  })

  it('한도 상수', () => {
    expect(POSTER_MAX_SIDE).toBe(1600)
    expect(POSTER_MAX_BYTES).toBe(2 * 1024 * 1024)
  })
})
