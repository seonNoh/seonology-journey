import { afterEach, describe, expect, it } from 'vitest'
import { setThemePreference, THEME_KEY } from './theme'

describe('화면 모드', () => {
  afterEach(() => setThemePreference('system'))

  it('고른 모드를 문서에 붙이고 이 브라우저에 저장한다', () => {
    setThemePreference('dark')
    expect(document.documentElement.dataset.theme).toBe('dark')
    expect(localStorage.getItem(THEME_KEY)).toBe('dark')

    setThemePreference('light')
    expect(document.documentElement.dataset.theme).toBe('light')
    expect(localStorage.getItem(THEME_KEY)).toBe('light')
  })

  it('기기 설정으로 돌리면 저장값을 지우고 기기 모드를 따른다', () => {
    setThemePreference('dark')
    setThemePreference('system')
    expect(localStorage.getItem(THEME_KEY)).toBeNull()
    // 테스트 환경에는 다크 기기 설정이 없으므로 라이트가 된다
    expect(document.documentElement.dataset.theme).toBe('light')
  })
})
