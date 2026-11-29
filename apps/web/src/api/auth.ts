/**
 * Keycloak 인증(설계서 4장).
 * Authorization Code + PKCE(S256). Access Token과 Refresh Token은 keycloak-js 인스턴스의 메모리에만 있다.
 * localStorage에는 "이전에 로그인했다"는 힌트 한 비트만 남기며 토큰은 쓰지 않는다.
 */
import Keycloak from 'keycloak-js'
import { env, X509_IDP_HINT } from '@/lib/env'

export type LoginMethod = 'password' | 'x509'

export interface AuthSnapshot {
  authenticated: boolean
  username?: string
}

const HINT_KEY = 'journey:sso-hint'
const RETURN_KEY = 'journey:return-to'
/** 만료 30초 전부터 갱신한다 */
const MIN_VALIDITY_SECONDS = 30

let kc: Keycloak | null = null
let initPromise: Promise<AuthSnapshot> | null = null
const listeners = new Set<(s: AuthSnapshot) => void>()

function readHint(): boolean {
  try {
    return localStorage.getItem(HINT_KEY) === '1'
  } catch {
    return false
  }
}

function writeHint(on: boolean) {
  try {
    if (on) localStorage.setItem(HINT_KEY, '1')
    else localStorage.removeItem(HINT_KEY)
  } catch {
    /* 저장소를 쓸 수 없어도 로그인 자체는 동작한다 */
  }
}

function snapshot(): AuthSnapshot {
  const parsed = kc?.tokenParsed as { preferred_username?: string } | undefined
  return { authenticated: !!kc?.authenticated, username: parsed?.preferred_username }
}

function emit() {
  const s = snapshot()
  listeners.forEach((fn) => fn(s))
}

export function subscribeAuth(fn: (s: AuthSnapshot) => void): () => void {
  listeners.add(fn)
  return () => listeners.delete(fn)
}

export function initAuth(): Promise<AuthSnapshot> {
  if (initPromise) return initPromise
  kc = new Keycloak({
    url: env.keycloakUrl,
    realm: env.keycloakRealm,
    clientId: env.keycloakClientId,
  })
  const instance = kc
  instance.onTokenExpired = () => {
    instance.updateToken(MIN_VALIDITY_SECONDS).then(emit, () => {
      writeHint(false)
      instance.clearToken()
      emit()
    })
  }
  initPromise = instance
    .init({
      // 이전에 로그인한 브라우저만 Keycloak 세션 확인 왕복(prompt=none)을 한다.
      onLoad: readHint() ? 'check-sso' : undefined,
      pkceMethod: 'S256',
      checkLoginIframe: false,
    })
    .then(() => {
      writeHint(!!instance.authenticated)
      return snapshot()
    })
    .catch(() => {
      writeHint(false)
      return { authenticated: false } as AuthSnapshot
    })
  return initPromise
}

export function login(method: LoginMethod): Promise<void> {
  if (!kc) throw new Error('auth not initialized')
  try {
    sessionStorage.setItem(RETURN_KEY, window.location.pathname + window.location.search)
  } catch {
    /* 복귀 경로는 편의 기능이다 */
  }
  return kc.login({
    redirectUri: `${window.location.origin}/`,
    idpHint: method === 'x509' ? X509_IDP_HINT : undefined,
  })
}

export function takeReturnPath(): string | null {
  try {
    const v = sessionStorage.getItem(RETURN_KEY)
    sessionStorage.removeItem(RETURN_KEY)
    return v && v !== '/login' ? v : null
  } catch {
    return null
  }
}

export async function logout(): Promise<void> {
  writeHint(false)
  if (!kc) return
  await kc.logout({ redirectUri: `${window.location.origin}/login` })
}

/** 만료가 가까우면 Refresh Token으로 갱신한 뒤 Access Token을 돌려준다. 메모리 값만 쓴다. */
export async function getAccessToken(): Promise<string | undefined> {
  if (!kc?.authenticated) return undefined
  try {
    await kc.updateToken(MIN_VALIDITY_SECONDS)
  } catch {
    writeHint(false)
    kc.clearToken()
    emit()
    return undefined
  }
  return kc.token
}

/** 테스트용: 모듈 상태 초기화 */
export function __resetAuthForTest() {
  kc = null
  initPromise = null
  listeners.clear()
}
