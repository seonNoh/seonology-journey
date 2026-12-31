import { lazy, type ComponentType, type LazyExoticComponent } from 'react'
import { loadMoreIcons } from '@/components/Icon'
import { i18nComplete } from './i18n'

const RELOADED_KEY = 'journey:chunk-reload'
/** 같은 오류로 새로 고침을 되풀이하지 않는 시간 */
const RELOAD_GAP_MS = 60_000

/**
 * 새 버전을 배포하면 이전 화면 파일이 사라진다. 열어 둔 화면에서 처음 가는 주소를 누르면 파일을 받지 못하므로
 * 한 번 새로 고쳐 새 버전을 받는다. 연결이 끊긴 때에는 새로 고치면 화면을 잃으므로 하지 않는다.
 */
export function shouldReload(now = Date.now()): boolean {
  if (navigator.onLine === false) return false
  try {
    if (now - Number(sessionStorage.getItem(RELOADED_KEY) ?? 0) < RELOAD_GAP_MS) return false
    sessionStorage.setItem(RELOADED_KEY, String(now))
    return true
  } catch {
    // 새로 고쳤는지 적어 둘 수 없으면 되풀이될 수 있다
    return false
  }
}

/** 주소마다 나눠 받는 화면. 그 화면의 문구와 아이콘까지 받은 뒤에 그린다 */
export function lazyPage(load: () => Promise<ComponentType>): LazyExoticComponent<ComponentType> {
  return lazy(async () => {
    try {
      const [page] = await Promise.all([load(), i18nComplete, loadMoreIcons()])
      return { default: page }
    } catch (e) {
      if (!shouldReload()) throw e
      window.location.reload()
      // 새로 고치는 동안 오류 화면을 보이지 않는다
      return new Promise<never>(() => {})
    }
  })
}
