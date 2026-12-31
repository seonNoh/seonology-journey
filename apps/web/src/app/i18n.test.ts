import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { beforeEach, describe, expect, it, vi } from 'vitest'

const load = async (saved?: string) => {
  vi.resetModules()
  localStorage.clear()
  if (saved) localStorage.setItem('journey:lang', saved)
  const mod = await import('./i18n')
  await mod.i18nComplete
  return mod
}

beforeEach(() => {
  vi.doUnmock('./locales/ja/first')
  vi.doUnmock('./locales/ko/rest')
})

describe('i18n', () => {
  it('문구 파일을 정적으로 가져오지 않는다', () => {
    const text = readFileSync(resolve(import.meta.dirname, 'i18n.ts'), 'utf8')
    expect(text).not.toMatch(/^import .*locales/m)
  })

  it('시작할 때 쓰는 언어만 불러오고, 바꿀 때 나머지를 불러온다', async () => {
    const { default: i18n, setLang } = await load('ja')
    expect(i18n.t('nav.today')).toBe('今日')
    expect(document.documentElement.lang).toBe('ja')
    expect(i18n.hasResourceBundle('ko', 'translation')).toBe(false)

    await setLang('ko')
    expect(i18n.t('nav.today')).toBe('오늘')
    expect(document.documentElement.lang).toBe('ko')
    expect(localStorage.getItem('journey:lang')).toBe('ko')
  })

  it('문구를 받지 못하면 지금 언어를 유지하고 저장하지 않는다', async () => {
    const { default: i18n, setLang } = await load('ko')
    vi.doMock('./locales/ja/first', () => {
      throw new Error('404')
    })
    await expect(setLang('ja')).rejects.toThrow()
    expect(i18n.language).toBe('ko')
    expect(i18n.t('nav.today')).toBe('오늘')
    expect(localStorage.getItem('journey:lang')).toBe('ko')
  })

  it('나머지 문구가 늦거나 실패해도 첫 화면은 그릴 수 있다', async () => {
    vi.resetModules()
    localStorage.setItem('journey:lang', 'ko')
    let fail!: () => void
    const wait = new Promise<void>((r) => (fail = r))
    vi.doMock('./locales/ko/rest', async () => {
      await wait
      throw new Error('404')
    })
    const { default: i18n, i18nReady, i18nComplete } = await import('./i18n')
    await i18nReady
    expect(i18n.t('today.next')).toBe('다음 일정')
    expect(i18n.hasResourceBundle('ko', 'rest')).toBe(false)
    fail()
    await expect(i18nComplete).rejects.toThrow()
    expect(i18n.t('today.next')).toBe('다음 일정')
  })

  it('나머지 문구를 받으면 같은 t()로 찾는다', async () => {
    const { default: i18n } = await load('ja')
    expect(i18n.t('settings.trash')).toBe('ゴミ箱')
    expect(i18n.t('없는.키')).toBe('없는.키')
  })
})
