import { env, GOOGLE_CALENDAR_SCOPES } from '@/lib/env'

const STATE_KEY = 'journey:gcal-state'
export const CALLBACK_PATH = '/settings/calendar/callback'

export function redirectUri(): string {
  return `${window.location.origin}${CALLBACK_PATH}`
}

function randomState(): string {
  const bytes = crypto.getRandomValues(new Uint8Array(16))
  return Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('')
}

/** Google OAuth 인가 주소(코드 교환은 서버가 한다). state는 이 탭의 sessionStorage에만 둔다 */
export function buildAuthUrl(): string | null {
  if (!env.googleClientId) return null
  const state = randomState()
  try {
    sessionStorage.setItem(STATE_KEY, state)
  } catch {
    return null
  }
  const p = new URLSearchParams({
    client_id: env.googleClientId,
    redirect_uri: redirectUri(),
    response_type: 'code',
    scope: GOOGLE_CALENDAR_SCOPES.join(' '),
    access_type: 'offline',
    prompt: 'consent',
    include_granted_scopes: 'true',
    state,
  })
  return `https://accounts.google.com/o/oauth2/v2/auth?${p.toString()}`
}

export function consumeState(received: string | null): boolean {
  try {
    const expected = sessionStorage.getItem(STATE_KEY)
    sessionStorage.removeItem(STATE_KEY)
    return !!expected && !!received && expected === received
  } catch {
    return false
  }
}
