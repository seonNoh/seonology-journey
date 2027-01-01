import { cleanup, render } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import i18n from '@/app/i18n'
import { resetModalLayers } from './modalLayer'
import { Sheet } from './Sheet'

beforeEach(() => i18n.changeLanguage('ko'))
afterEach(() => vi.useRealTimers())

// CI 5641: 시험 환경을 정리한 뒤 예약이 실행되어 `window is not defined`로 실패했다
it('시트를 연 채 정리해도 예약과 방문 기록 표시가 남지 않는다', () => {
  // React의 예약(setImmediate)은 세지 않는다
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
  render(
    <Sheet open title="카드" onClose={() => {}}>
      <input aria-label="이름" />
    </Sheet>,
  )
  vi.runOnlyPendingTimers()
  expect(window.history.state).toMatchObject({ journeyLayer: 1 })

  cleanup()
  expect(vi.getTimerCount()).toBe(1)
  // 층을 되돌리는 예약이 실행되면 1초 예약이 이어진다
  vi.runOnlyPendingTimers()
  expect(vi.getTimerCount()).toBeGreaterThan(0)

  resetModalLayers()
  expect(vi.getTimerCount()).toBe(0)
  expect(document.body.style.overflow).toBe('')
  // popstate 처리기가 남아 있으면 다시 예약한다
  window.dispatchEvent(new PopStateEvent('popstate'))
  expect(vi.getTimerCount()).toBe(0)
})
