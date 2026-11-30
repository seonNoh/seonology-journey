import { useSyncExternalStore } from 'react'

/**
 * 화면 모드. 기본은 기기 설정을 따르고, 설정 화면에서 고른 값은 이 브라우저에만 저장한다.
 * index.html 의 인라인 스크립트가 첫 화면을 그리기 전에 같은 규칙으로 data-theme 을 먼저 붙인다.
 */
export const THEME_KEY = 'journey:theme'
export type ThemePreference = 'system' | 'light' | 'dark'
export type ColorScheme = 'light' | 'dark'

const DARK_QUERY = '(prefers-color-scheme: dark)'
const listeners = new Set<() => void>()

function readPreference(): ThemePreference {
  try {
    const saved = localStorage.getItem(THEME_KEY)
    if (saved === 'light' || saved === 'dark') return saved
  } catch {
    /* 저장소 없이도 동작 */
  }
  return 'system'
}

let preference: ThemePreference = readPreference()

function systemScheme(): ColorScheme {
  return typeof window !== 'undefined' && window.matchMedia?.(DARK_QUERY).matches ? 'dark' : 'light'
}

function resolve(pref: ThemePreference): ColorScheme {
  return pref === 'system' ? systemScheme() : pref
}

let scheme: ColorScheme = resolve(preference)

function apply() {
  scheme = resolve(preference)
  if (typeof document === 'undefined') return
  const root = document.documentElement
  root.dataset.theme = scheme
  // 브라우저 주소창 색도 지면 색에 맞춘다
  const surface = getComputedStyle(root).getPropertyValue('--color-white').trim()
  document.querySelector('meta[name="theme-color"]')?.setAttribute('content', surface || '#ffffff')
  listeners.forEach((l) => l())
}

export function setThemePreference(next: ThemePreference) {
  try {
    if (next === 'system') localStorage.removeItem(THEME_KEY)
    else localStorage.setItem(THEME_KEY, next)
  } catch {
    /* 무시 */
  }
  preference = next
  apply()
}

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => listeners.delete(listener)
}

/** 설정 화면에서 고른 값 */
export function useThemePreference(): ThemePreference {
  return useSyncExternalStore(subscribe, () => preference)
}

/** 지금 화면에 적용된 모드(기기 설정을 풀어낸 값) */
export function useColorScheme(): ColorScheme {
  return useSyncExternalStore(subscribe, () => scheme)
}

if (typeof window !== 'undefined') {
  // 기기 설정을 따를 때는 기기에서 모드를 바꾸면 바로 따라간다
  window.matchMedia?.(DARK_QUERY).addEventListener?.('change', () => {
    if (preference === 'system') apply()
  })
  apply()
}
