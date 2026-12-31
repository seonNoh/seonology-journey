import { StrictMode } from 'react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router'
import { beforeEach, describe, expect, it, vi } from 'vitest'

const auth = vi.hoisted(() => ({ status: 'anon' as 'anon' | 'authed' | 'loading' }))
const useSync = vi.hoisted(() => vi.fn())
const get = vi.hoisted(() => vi.fn())
vi.mock('./AuthContext', () => ({ useAuth: () => ({ ...auth, login: vi.fn(), logout: vi.fn() }) }))
vi.mock('@/api/sync', () => ({ useSync }))
vi.mock('@/api/client', async (original) => ({
  ...(await original<typeof import('@/api/client')>()),
  api: { GET: get },
}))

import { ApiError } from '@/api/client'
import i18n from '@/app/i18n'
import { storedDeviceId } from '@/features/push/webPush'
import { LoginPage } from '@/pages/LoginPage'
import { RequireAuth } from './RequireAuth'

const RETURN_KEY = 'journey:return-to'

function Where() {
  const { pathname, search, hash } = useLocation()
  return <p data-testid="where">{pathname + search + hash}</p>
}

function open(path: string) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const tree = () => (
    <StrictMode>
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={[path]}>
          <Where />
          <Routes>
            <Route path="/login" element={<LoginPage />} />
            <Route element={<RequireAuth />}>
              <Route path="*" element={<p>본문</p>} />
            </Route>
          </Routes>
        </MemoryRouter>
      </QueryClientProvider>
    </StrictMode>
  )
  const view = render(tree())
  return { rerender: () => view.rerender(tree()) }
}
const where = () => screen.getByTestId('where').textContent

beforeEach(async () => {
  await i18n.changeLanguage('ko')
  sessionStorage.clear()
  useSync.mockReset()
  get.mockReset()
  get.mockImplementation(async (path: string) => ({
    data: path.endsWith('/settings') ? { hide_amounts: false, version: 1 } : { username: 'seon' },
    response: new Response(null, { status: 200 }),
  }))
  auth.status = 'anon'
})

describe('RequireAuth', () => {
  it('로그인하지 않았으면 쿼리와 해시까지 적어 두고 로그인 화면으로 보낸다', () => {
    open('/settings?trip=t1#sec-jobs')
    expect(where()).toBe('/login')
    expect(sessionStorage.getItem(RETURN_KEY)).toBe('/settings?trip=t1#sec-jobs')
  })

  it('로그인 화면에 있을 때 로그인되면 적어 둔 주소로 돌아간다', async () => {
    const { rerender } = open('/trips/t1?day=d2')
    expect(where()).toBe('/login')
    auth.status = 'authed'
    rerender()
    await waitFor(() => expect(where()).toBe('/trips/t1?day=d2'))
    expect(sessionStorage.getItem(RETURN_KEY)).toBeNull()
  })

  it('적어 둔 주소가 없으면 오늘로 간다', async () => {
    auth.status = 'authed'
    open('/login')
    await waitFor(() => expect(where()).toBe('/'))
  })

  it('Keycloak이 돌려보낸 /에서 적어 둔 주소로 옮긴다', async () => {
    sessionStorage.setItem(RETURN_KEY, '/trips/t1')
    auth.status = 'authed'
    open('/')
    await waitFor(() => expect(where()).toBe('/trips/t1'))
  })

  it('로그인을 취소하고 /로 돌아와도 먼저 적어 둔 주소를 지우지 않는다', () => {
    sessionStorage.setItem(RETURN_KEY, '/trips/t1')
    open('/#error=access_denied&state=x')
    expect(where()).toBe('/login')
    expect(sessionStorage.getItem(RETURN_KEY)).toBe('/trips/t1')
  })

  it('로그인한 동안에만 동기화하고, 허용되지 않은 계정이면 멈춘다', async () => {
    open('/trips')
    expect(useSync).toHaveBeenLastCalledWith(false, { deviceId: storedDeviceId })

    get.mockRejectedValue(new ApiError(403, 'FORBIDDEN', 'raw'))
    auth.status = 'authed'
    open('/trips/x')
    expect(useSync).toHaveBeenLastCalledWith(true, { deviceId: storedDeviceId })
    expect(await screen.findByTestId('forbidden-logout')).toBeInTheDocument()
    expect(useSync).toHaveBeenLastCalledWith(false, { deviceId: storedDeviceId })
  })
})
