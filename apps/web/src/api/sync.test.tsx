import { StrictMode, type ReactNode } from 'react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { renderHook, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { useSync } from './sync'

const start = vi.fn()
const stop = vi.fn()
const create = vi.fn(() => ({ start, stop }))

const qc = new QueryClient()
const wrapper = ({ children }: { children: ReactNode }) => (
  <StrictMode>
    <QueryClientProvider client={qc}>{children}</QueryClientProvider>
  </StrictMode>
)
const open = (enabled: boolean) =>
  renderHook(({ on }) => useSync(on, { deviceId: () => 'dev' }), {
    wrapper,
    initialProps: { on: enabled },
  })
/** 받기 시작한 파일이 모두 도착할 때까지 기다린다 */
const settle = () => vi.dynamicImportSettled()

beforeEach(() => {
  vi.resetModules()
  vi.clearAllMocks()
  vi.doMock('./syncClient', () => ({ createSyncClient: create }))
})
afterEach(() => vi.doUnmock('./syncClient'))

it('로그인하면 동기화 코드를 받아 한 번만 시작하고, 로그아웃하면 멈춘다', async () => {
  const { rerender } = open(true)
  await waitFor(() => expect(start).toHaveBeenCalled())
  await settle()
  expect(start).toHaveBeenCalledTimes(1)
  expect(create).toHaveBeenCalledWith(qc, { deviceId: expect.any(Function), late: false })
  const [, options] = create.mock.calls[0] as unknown as [unknown, { deviceId: () => string }]
  expect(options.deviceId()).toBe('dev')
  rerender({ on: false })
  expect(stop).toHaveBeenCalledTimes(1)
})

it('로그인하지 않았으면 받지 않는다', async () => {
  open(false)
  await settle()
  expect(create).not.toHaveBeenCalled()
})

it('받는 동안 로그아웃하면 시작하지 않는다', async () => {
  const { rerender } = open(true)
  rerender({ on: false })
  await settle()
  expect(create).not.toHaveBeenCalled()
})

it('받지 못하면 다시 받고, 그동안의 변경을 읽도록 늦었다고 알린다', async () => {
  const failed = vi.fn(() => {
    throw new TypeError('Failed to fetch')
  })
  vi.doMock('./syncClient', failed)
  open(true)
  await waitFor(() => expect(failed).toHaveBeenCalled())
  await settle()
  expect(create).not.toHaveBeenCalled()
  vi.doMock('./syncClient', () => ({ createSyncClient: create }))
  await waitFor(() => expect(start).toHaveBeenCalledTimes(1), { timeout: 5_000 })
  expect(create).toHaveBeenCalledWith(qc, expect.objectContaining({ late: true }))
})
