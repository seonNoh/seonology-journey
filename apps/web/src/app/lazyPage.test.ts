import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { i18nComplete } from './i18n'
import { shouldReload } from './lazyPage'

// 문구를 받는 중에 시험이 끝나면 처리되지 않은 오류로 남는다
beforeAll(() => i18nComplete)

beforeEach(() => sessionStorage.clear())
afterEach(() => vi.restoreAllMocks())

describe('화면 파일을 받지 못했을 때', () => {
  it('한 번만 새로 고치고 1분 안에는 되풀이하지 않는다', () => {
    const now = Date.now()
    expect(shouldReload(now)).toBe(true)
    expect(shouldReload(now + 59_000)).toBe(false)
    expect(shouldReload(now + 60_000)).toBe(true)
  })

  it('연결이 끊겼으면 새로 고치지 않는다', () => {
    vi.spyOn(navigator, 'onLine', 'get').mockReturnValue(false)
    expect(shouldReload()).toBe(false)
  })
})
