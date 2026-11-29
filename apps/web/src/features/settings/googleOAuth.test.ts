import { afterEach, describe, expect, it, vi } from 'vitest'

afterEach(() => {
  vi.unstubAllEnvs()
  vi.resetModules()
  sessionStorage.clear()
})

describe('Google OAuth', () => {
  it('클라이언트 ID가 없으면 인가 주소를 만들지 않는다', async () => {
    vi.stubEnv('VITE_GOOGLE_OAUTH_CLIENT_ID', '')
    const { buildAuthUrl } = await import('./googleOAuth')
    expect(buildAuthUrl()).toBeNull()
  })

  it('범위 두 개, offline, prompt=consent, state를 담는다', async () => {
    vi.stubEnv('VITE_GOOGLE_OAUTH_CLIENT_ID', 'client-x')
    const { buildAuthUrl, consumeState } = await import('./googleOAuth')
    const url = new URL(buildAuthUrl()!)
    expect(url.origin + url.pathname).toBe('https://accounts.google.com/o/oauth2/v2/auth')
    const q = url.searchParams
    expect(q.get('client_id')).toBe('client-x')
    expect(q.get('response_type')).toBe('code')
    expect(q.get('access_type')).toBe('offline')
    expect(q.get('prompt')).toBe('consent')
    expect(q.get('redirect_uri')).toBe(`${window.location.origin}/settings/calendar/callback`)
    expect(q.get('scope')!.split(' ')).toEqual([
      'https://www.googleapis.com/auth/calendar.events',
      'https://www.googleapis.com/auth/calendar.calendarlist.readonly',
    ])
    const state = q.get('state')!
    expect(state).toMatch(/^[0-9a-f]{32}$/)
    expect(consumeState('다른 값')).toBe(false) // 한 번 소비하면 사라진다
    expect(consumeState(state)).toBe(false)
  })

  it('state는 한 번만 맞는다', async () => {
    vi.stubEnv('VITE_GOOGLE_OAUTH_CLIENT_ID', 'client-x')
    const { buildAuthUrl, consumeState } = await import('./googleOAuth')
    const state = new URL(buildAuthUrl()!).searchParams.get('state')!
    expect(consumeState(state)).toBe(true)
    expect(consumeState(state)).toBe(false)
    expect(consumeState(null)).toBe(false)
  })
})
