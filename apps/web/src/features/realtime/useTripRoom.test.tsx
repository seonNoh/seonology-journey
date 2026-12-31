import type { ReactNode } from 'react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, renderHook } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

const getAccessToken = vi.hoisted(() => vi.fn())
vi.mock('@/api/auth', () => ({ getAccessToken }))

import { useTripRoom } from './useTripRoom'

class FakeSocket {
  static all: FakeSocket[] = []
  onopen?: () => void
  onclose?: (ev: { code: number }) => void
  onmessage?: (ev: { data: string }) => void
  onerror?: () => void
  close = vi.fn()
  constructor(
    public url: string,
    public protocols: string[],
  ) {
    FakeSocket.all.push(this)
  }
}

const start = () =>
  renderHook(() => useTripRoom('t1'), {
    wrapper: ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={new QueryClient()}>{children}</QueryClientProvider>
    ),
  })
const pass = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms))

beforeEach(() => {
  vi.useFakeTimers()
  vi.stubGlobal('WebSocket', FakeSocket)
  FakeSocket.all = []
  getAccessToken.mockReset()
})
afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

describe('useTripRoom', () => {
  it('토큰을 갱신하다 네트워크 오류가 나면 간격을 늘려 다시 연결한다', async () => {
    getAccessToken
      .mockRejectedValueOnce(new TypeError('Failed to fetch'))
      .mockRejectedValueOnce(new TypeError('Failed to fetch'))
      .mockResolvedValue('tok')
    start()
    await pass(0)
    expect(getAccessToken).toHaveBeenCalledTimes(1)
    await pass(1000)
    expect(getAccessToken).toHaveBeenCalledTimes(2)
    await pass(1999)
    expect(getAccessToken).toHaveBeenCalledTimes(2)
    await pass(1)
    expect(FakeSocket.all).toHaveLength(1)
    expect(FakeSocket.all[0].protocols).toEqual(['bearer', 'tok'])
  })

  it('만료로 닫힌 뒤 갱신이 네트워크 오류로 실패하면 다음에도 강제로 갱신한다', async () => {
    getAccessToken.mockResolvedValueOnce('old')
    start()
    await pass(0)
    act(() => FakeSocket.all[0].onopen?.())
    getAccessToken.mockRejectedValueOnce(new TypeError('Failed to fetch')).mockResolvedValue('new')
    act(() => FakeSocket.all[0].onclose?.({ code: 4401 }))
    await pass(1000)
    expect(getAccessToken.mock.calls.map((c) => c[0])).toEqual([false, true, true])
    expect(FakeSocket.all[1].protocols).toEqual(['bearer', 'new'])
  })

  it('화면을 떠나거나 로그아웃되면 다시 연결하지 않는다', async () => {
    getAccessToken.mockRejectedValue(new TypeError('Failed to fetch'))
    const { unmount } = start()
    await pass(0)
    unmount()
    await pass(60_000)
    expect(getAccessToken).toHaveBeenCalledTimes(1)

    getAccessToken.mockReset().mockResolvedValue(undefined)
    start()
    await pass(60_000)
    expect(getAccessToken).toHaveBeenCalledTimes(1)
    expect(FakeSocket.all).toHaveLength(0)
  })
})
