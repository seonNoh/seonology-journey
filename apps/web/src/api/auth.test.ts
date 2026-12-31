import { beforeEach, describe, expect, it, vi } from 'vitest'

const update = vi.fn<(minValidity: number) => Promise<boolean>>()
const clearToken = vi.fn()
const kcLogin = vi.fn().mockResolvedValue(undefined)
const kcLogout = vi.fn().mockResolvedValue(undefined)
let authenticated = true
/** 갱신이 성공하면 바뀌는 Access Token */
let token = 'access-1'

vi.mock('keycloak-js', () => ({
  default: class {
    get token() {
      return token
    }
    get authenticated() {
      return authenticated
    }
    init = vi.fn().mockResolvedValue(true)
    updateToken = update
    clearToken = clearToken
    login = kcLogin
    logout = kcLogout
    onTokenExpired?: () => void
  },
}))

import {
  __resetAuthForTest,
  getAccessToken,
  initAuth,
  login,
  logout,
  refreshToken,
  saveReturnPath,
  subscribeAuth,
  takeReturnPath,
} from './auth'

beforeEach(async () => {
  __resetAuthForTest()
  update.mockReset()
  clearToken.mockReset()
  kcLogin.mockClear()
  kcLogout.mockReset().mockResolvedValue(undefined)
  authenticated = true
  token = 'access-1'
  sessionStorage.clear()
  localStorage.clear()
  window.history.replaceState(null, '', '/')
  await initAuth()
})

describe('토큰 갱신', () => {
  it('동시에 부른 갱신 요청은 하나만 보낸다(Refresh Token 회전)', async () => {
    let release: (v: boolean) => void = () => {}
    update.mockImplementation(() => new Promise<boolean>((r) => (release = r)))
    const calls = [getAccessToken(), getAccessToken(), refreshToken(), getAccessToken()]
    release(true)
    const results = await Promise.all(calls)
    expect(update).toHaveBeenCalledTimes(1)
    expect(results[0]).toBe('access-1')
    expect(results[1]).toBe('access-1')
    expect(results[2]).toBe(true)
  })

  it('끝난 뒤의 다음 요청은 새로 보낸다', async () => {
    update.mockResolvedValue(true)
    await getAccessToken()
    await getAccessToken()
    expect(update).toHaveBeenCalledTimes(2)
  })

  it('강제 갱신은 만료까지 남은 시간과 상관없이 갱신한다', async () => {
    update.mockResolvedValue(true)
    await getAccessToken(true)
    expect(update).toHaveBeenCalledWith(-1)
  })

  it('갱신에 실패하면 토큰을 지우고 undefined를 돌려준다', async () => {
    update.mockRejectedValue(new Error('invalid_grant'))
    expect(await getAccessToken()).toBeUndefined()
    expect(clearToken).toHaveBeenCalledTimes(1)
  })

  it('로그인하지 않았으면 갱신하지 않는다', async () => {
    authenticated = false
    expect(await getAccessToken()).toBeUndefined()
    expect(update).not.toHaveBeenCalled()
  })
})

/** keycloak-js의 NetworkError처럼 응답을 담은 오류 */
const httpError = (status: number) =>
  Object.assign(new Error('Server responded with an invalid status.'), {
    response: new Response(null, { status }),
  })

describe('갱신 실패의 구분', () => {
  it.each([
    ['연결 실패', new TypeError('Failed to fetch')],
    ['시간 초과', new DOMException('timed out', 'TimeoutError')],
    ['Keycloak 5xx', httpError(503)],
  ])('%s이면 로그인 상태를 유지하고 오류를 그대로 던진다', async (_name, error) => {
    const changed = vi.fn()
    subscribeAuth(changed)
    update.mockRejectedValue(error)
    await expect(refreshToken()).rejects.toBe(error)
    await expect(getAccessToken()).rejects.toBe(error)
    expect(clearToken).not.toHaveBeenCalled()
    expect(changed).not.toHaveBeenCalled()
    expect(localStorage.getItem('journey:sso-hint')).toBe('1')
  })

  it('네트워크 오류 뒤에는 다음 요청이 다시 갱신한다', async () => {
    update.mockRejectedValueOnce(new TypeError('Failed to fetch')).mockResolvedValue(true)
    await expect(getAccessToken()).rejects.toThrow('Failed to fetch')
    expect(await getAccessToken()).toBe('access-1')
  })

  it.each([400, 401])('Keycloak이 %i로 거부하면 로그아웃 상태로 바꾼다', async (status) => {
    const changed = vi.fn()
    subscribeAuth(changed)
    update.mockRejectedValue(httpError(status))
    expect(await refreshToken()).toBe(false)
    expect(clearToken).toHaveBeenCalledTimes(1)
    expect(changed).toHaveBeenCalledTimes(1)
    expect(localStorage.getItem('journey:sso-hint')).toBeNull()
  })

  it('일반 갱신 중에 부른 강제 갱신은 토큰이 바뀌지 않았으면 한 번 더 갱신한다', async () => {
    update.mockResolvedValueOnce(false).mockImplementationOnce(async () => {
      token = 'access-2'
      return true
    })
    const [plain, forced, forced2] = await Promise.all([
      getAccessToken(),
      getAccessToken(true),
      getAccessToken(true),
    ])
    expect(plain).toBe('access-1')
    expect([forced, forced2]).toEqual(['access-2', 'access-2'])
    expect(update.mock.calls).toEqual([[30], [-1]])
  })

  it('일반 갱신이 토큰을 바꿨으면 강제 갱신을 더 보내지 않는다', async () => {
    update.mockImplementationOnce(async () => {
      await Promise.resolve()
      token = 'access-2'
      return true
    })
    const [, forced] = await Promise.all([getAccessToken(), getAccessToken(true)])
    expect(forced).toBe('access-2')
    expect(update).toHaveBeenCalledTimes(1)
  })
})

describe('로그인 뒤 복귀 경로', () => {
  it('쿼리와 해시까지 저장하고 한 번만 돌려준다', () => {
    saveReturnPath('/settings?trip=abc#sec-jobs')
    expect(takeReturnPath()).toBe('/settings?trip=abc#sec-jobs')
    expect(takeReturnPath()).toBeNull()
  })

  it.each([
    'https://evil.example/',
    '//evil.example/x',
    '/\\evil.example/x',
    '/\t/evil.example/x',
    '/.//evil.example/x',
    'javascript:alert(1)',
    'trips/1',
    '',
    '/login',
    '/login?x=1',
  ])('%j은 저장하지도 돌려주지도 않는다', (path) => {
    saveReturnPath(path)
    expect(sessionStorage.getItem('journey:return-to')).toBeNull()
    sessionStorage.setItem('journey:return-to', path)
    expect(takeReturnPath()).toBeNull()
  })

  it('로그인 화면에서 로그인해도 먼저 저장한 경로가 남는다', async () => {
    saveReturnPath('/trips/1?day=2')
    window.history.replaceState(null, '', '/login')
    await login('password')
    expect(takeReturnPath()).toBe('/trips/1?day=2')
  })

  it('다른 화면에서 로그인하면 그 주소를 저장한다', async () => {
    window.history.replaceState(null, '', '/trips/1?day=2#top')
    await login('password')
    expect(takeReturnPath()).toBe('/trips/1?day=2#top')
  })

  it('로그아웃하면 저장한 경로를 지우고 새로 저장하지 않는다', async () => {
    saveReturnPath('/trips/1')
    await logout()
    saveReturnPath('/trips/2')
    expect(takeReturnPath()).toBeNull()
    expect(kcLogout).toHaveBeenCalledTimes(1)
  })

  it('로그아웃 요청이 실패하면 다시 저장할 수 있다', async () => {
    kcLogout.mockRejectedValue(new Error('x'))
    await expect(logout()).rejects.toThrow('x')
    saveReturnPath('/trips/2')
    expect(takeReturnPath()).toBe('/trips/2')
  })
})

describe('keycloak-js 파일을 받지 못했을 때', () => {
  it('로그인 힌트를 지우지 않고, 로그인을 누르면 다시 받아 진행한다', async () => {
    vi.resetModules()
    let online = false
    const relogin = vi.fn().mockResolvedValue(undefined)
    vi.doMock('keycloak-js', () => ({
      get default() {
        if (!online) throw new TypeError('Failed to fetch dynamically imported module')
        return class {
          authenticated = false
          init = vi.fn().mockResolvedValue(false)
          login = relogin
        }
      },
    }))
    localStorage.setItem('journey:sso-hint', '1')
    const auth = await import('./auth')
    expect(await auth.initAuth()).toEqual({ authenticated: false })
    expect(localStorage.getItem('journey:sso-hint')).toBe('1')
    await expect(auth.login('password')).rejects.toThrow('auth not initialized')
    online = true
    await auth.login('password')
    expect(relogin).toHaveBeenCalledTimes(1)
  })
})
