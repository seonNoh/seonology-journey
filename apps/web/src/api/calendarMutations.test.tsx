import type { ReactNode } from 'react'
import { QueryClientProvider } from '@tanstack/react-query'
import { act, renderHook, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { createQueryClient } from '@/app/queryClient'
import { api } from './client'
import { useCalendarMutations, useMe } from './hooks'

const connection = {
  google_email: 'seon.demo@example.com',
  target_calendar_id: 'primary',
  sync_enabled: true,
  updated_at: '2026-12-30T00:00:00Z',
}
const reply = (data: unknown) => ({ data, response: new Response(null, { status: 200 }) }) as never

afterEach(() => vi.restoreAllMocks())

describe('useCalendarMutations', () => {
  it('연결 전에 보낸 /me 응답이 연결 뒤에 도착해도 연결된 상태를 보여 준다', async () => {
    let deliverStale: () => void = () => undefined
    const get = vi
      .spyOn(api, 'GET')
      .mockReturnValueOnce(
        new Promise((resolve) => {
          deliverStale = () => resolve(reply({ calendar_connection: null }))
        }) as never,
      )
      .mockResolvedValue(reply({ calendar_connection: connection }))
    vi.spyOn(api, 'POST').mockResolvedValue(reply(connection))

    const client = createQueryClient()
    const wrapper = ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    )
    const { result } = renderHook(() => ({ me: useMe(), calendar: useCalendarMutations() }), {
      wrapper,
    })
    await waitFor(() => expect(get).toHaveBeenCalledTimes(1))

    await act(async () => {
      const connecting = result.current.calendar.connect.mutateAsync({ code: 'c', state: 's' })
      // 연결 응답을 처리할 시간을 준 뒤 늦은 /me 응답을 전달한다
      await new Promise((resolve) => setTimeout(resolve, 20))
      deliverStale()
      await connecting
    })

    await waitFor(() => expect(result.current.me.data?.calendar_connection).toEqual(connection))
    expect(get).toHaveBeenCalledTimes(2)
    client.clear()
  })
})
