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
/** 진행 중인 토큰 갱신. 렐름이 Refresh Token을 회전하므로 갱신 요청은 항상 하나만 나간다 */
let refreshInFlight: Promise<boolean> | null = null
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
    void refreshToken(MIN_VALIDITY_SECONDS).then((ok) => {
      if (ok) emit()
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

/**
 * Refresh Token을 쓰는 곳은 이 함수 하나이다. 렐름이 회전을 켜 두었으므로(이전 Refresh Token은 한 번 쓰면 무효)
 * 같은 순간에 갱신 요청이 둘 나가면 나중 요청이 이미 쓴 토큰을 다시 보내 세션이 끊긴다.
 * 진행 중인 갱신이 있으면 그 결과를 함께 기다린다. 갱신에 실패하면 로그인 상태를 지운다.
 * `force`이면 만료까지 남은 시간과 상관없이 갱신한다(서버가 만료 시각에 연결을 닫은 경우).
 */
export function refreshToken(minValidity = MIN_VALIDITY_SECONDS, force = false): Promise<boolean> {
  if (!kc?.authenticated) return Promise.resolve(false)
  if (refreshInFlight) return refreshInFlight
  const instance = kc
  const run = instance
    .updateToken(force ? -1 : minValidity)
    .then(() => true)
    .catch(() => {
      writeHint(false)
      instance.clearToken()
      emit()
      return false
    })
    .finally(() => {
      if (refreshInFlight === run) refreshInFlight = null
    })
  refreshInFlight = run
  return run
}

/** 만료가 가까우면 Refresh Token으로 갱신한 뒤 Access Token을 돌려준다. 메모리 값만 쓴다. */
export async function getAccessToken(force = false): Promise<string | undefined> {
  if (!kc?.authenticated) return undefined
  if (!(await refreshToken(MIN_VALIDITY_SECONDS, force))) return undefined
  return kc.token
}

/** 테스트용: 모듈 상태 초기화 */
export function __resetAuthForTest() {
  kc = null
  initPromise = null
  refreshInFlight = null
  listeners.clear()
}
