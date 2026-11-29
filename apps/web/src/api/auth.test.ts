import { beforeEach, describe, expect, it, vi } from 'vitest'

const update = vi.fn<(minValidity: number) => Promise<boolean>>()
const clearToken = vi.fn()
let authenticated = true

vi.mock('keycloak-js', () => ({
  default: class {
    token = 'access-1'
    get authenticated() {
      return authenticated
    }
    init = vi.fn().mockResolvedValue(true)
    updateToken = update
    clearToken = clearToken
    onTokenExpired?: () => void
  },
}))

import { __resetAuthForTest, getAccessToken, initAuth, refreshToken } from './auth'

beforeEach(async () => {
  __resetAuthForTest()
  update.mockReset()
  clearToken.mockReset()
  authenticated = true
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
