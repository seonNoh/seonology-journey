import { describe, expect, it, vi } from 'vitest'
import { uuid7 } from './uuid7'

describe('uuid7', () => {
  it('RFC 9562 v7 형식이며 버전과 변형 비트가 맞다', () => {
    for (let i = 0; i < 200; i++)
      expect(uuid7()).toMatch(
        /^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/,
      )
  })

  it('앞 48비트에 밀리초 시각을 담는다(RFC 9562 부록 A.6의 시각)', () => {
    expect(uuid7(0x017f22e279b0).slice(0, 13)).toBe('017f22e2-79b0')
  })

  it('시각 순서대로 정렬된다', () => {
    expect(uuid7(1_800_000_000_000) < uuid7(1_800_000_000_001)).toBe(true)
  })

  it('겹치지 않으며 v4를 만드는 randomUUID를 쓰지 않는다', () => {
    const v4 = vi.spyOn(crypto, 'randomUUID')
    expect(new Set(Array.from({ length: 1000 }, () => uuid7(1))).size).toBe(1000)
    expect(v4).not.toHaveBeenCalled()
    v4.mockRestore()
  })
})
