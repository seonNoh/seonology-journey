/**
 * Keycloak 인증(설계서 4장).
 * Authorization Code + PKCE(S256). Access Token과 Refresh Token은 keycloak-js 인스턴스의 메모리에만 있다.
 * localStorage에는 "이전에 로그인했다"는 힌트 한 비트만 남기며 토큰은 쓰지 않는다.
 */
import type Keycloak from 'keycloak-js'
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
let refreshInFlightForced = false
/** 로그아웃을 시작하면 `/login`으로 옮겨지는 동안 복귀 경로를 저장하지 않는다 */
let loggingOut = false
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

/** 첫 화면의 파일에서 나눠 받는다. 로그인 확인에 필요하므로 이 파일을 읽을 때 바로 받기 시작한다 */
const loadKeycloak = () => import('keycloak-js').then((m) => m.default)
loadKeycloak().catch(() => {})

export function initAuth(): Promise<AuthSnapshot> {
  initPromise ??= startAuth()
  return initPromise
}

async function startAuth(): Promise<AuthSnapshot> {
  let Client: typeof Keycloak
  try {
    Client = await loadKeycloak()
  } catch {
    // 파일을 받지 못했다. 로그인 여부는 알 수 없으므로 힌트를 남기고, 로그인을 누르면 다시 받는다
    initPromise = null
    return { authenticated: false }
  }
  kc = new Client({
    url: env.keycloakUrl,
    realm: env.keycloakRealm,
    clientId: env.keycloakClientId,
  })
  const instance = kc
  instance.onTokenExpired = () => {
    void refreshToken(MIN_VALIDITY_SECONDS)
      .then((ok) => {
        if (ok) emit()
      })
      .catch(() => {
        /* 네트워크 오류: 로그인 상태를 유지하고 다음 요청 때 다시 갱신한다 */
      })
  }
  return instance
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
      return { authenticated: false }
    })
}

export async function login(method: LoginMethod): Promise<void> {
  if (!kc) await initAuth()
  if (!kc) throw new Error('auth not initialized')
  loggingOut = false
  // `/login`에서 부르면 저장하지 않으므로 `/login`으로 오기 전에 저장한 경로가 남는다
  saveReturnPath(window.location.pathname + window.location.search + window.location.hash)
  return kc.login({
    redirectUri: `${window.location.origin}/`,
    idpHint: method === 'x509' ? X509_IDP_HINT : undefined,
  })
}

/** 같은 출처의 앱 경로이면 정규화해 돌려주고, 외부 주소와 로그인 화면이면 null이다 */
function safeReturnPath(path: string | null): string | null {
  if (!path || !path.startsWith('/') || path.startsWith('//')) return null
  let url: URL
  try {
    url = new URL(path, window.location.origin)
  } catch {
    return null
  }
  // `/\host`나 `/.//host`처럼 해석한 뒤에 외부 주소가 되는 값도 거른다
  if (url.origin !== window.location.origin || url.pathname.startsWith('//')) return null
  if (url.pathname === '/login' || url.pathname.startsWith('/login/')) return null
  return url.pathname + url.search + url.hash
}

/** `/login`으로 보내기 전에 부른다. 로그인한 뒤 `takeReturnPath()`가 이 경로를 돌려준다 */
export function saveReturnPath(path: string): void {
  if (loggingOut) return
  const safe = safeReturnPath(path)
  if (!safe) return
  try {
    sessionStorage.setItem(RETURN_KEY, safe)
  } catch {
    /* 복귀 경로는 편의 기능이다 */
  }
}

function clearReturnPath(): void {
  try {
    sessionStorage.removeItem(RETURN_KEY)
  } catch {
    /* 저장소를 쓸 수 없으면 저장된 값도 없다 */
  }
}

/** 저장한 복귀 경로를 한 번만 돌려준다 */
export function takeReturnPath(): string | null {
  try {
    const v = sessionStorage.getItem(RETURN_KEY)
    sessionStorage.removeItem(RETURN_KEY)
    return safeReturnPath(v)
  } catch {
    return null
  }
}

export async function logout(): Promise<void> {
  writeHint(false)
  clearReturnPath()
  if (!kc) return
  loggingOut = true
  try {
    await kc.logout({ redirectUri: `${window.location.origin}/login` })
  } catch (e) {
    loggingOut = false
    throw e
  }
}

/**
 * Keycloak이 Refresh Token을 거부했는지 본다. 연결 실패, 시간 초과, 5xx는 거부가 아니다.
 * keycloak-js는 HTTP 오류에 `response`를 담아 던지고, Refresh Token이 없으면 일반 Error를 던진다.
 */
function isRefreshRejected(err: unknown): boolean {
  const status = (err as { response?: { status?: number } } | undefined)?.response?.status
  if (status !== undefined) return status === 400 || status === 401
  return err instanceof Error && /invalid_grant|no refresh token/i.test(err.message)
}

/**
 * Refresh Token을 쓰는 곳은 이 함수 하나이다. 렐름이 회전을 켜 두었으므로(이전 Refresh Token은 한 번 쓰면 무효)
 * 같은 순간에 갱신 요청이 둘 나가면 나중 요청이 이미 쓴 토큰을 다시 보내 세션이 끊긴다.
 * 진행 중인 갱신이 있으면 그 결과를 함께 기다린다.
 * Keycloak이 토큰을 거부하면 로그인 상태를 지우고 false를 돌려준다. 네트워크 오류이면 로그인 상태를 유지하고 오류를 던진다.
 * `force`이면 만료까지 남은 시간과 상관없이 갱신한다(서버가 만료 시각에 연결을 닫은 경우).
 */
export function refreshToken(minValidity = MIN_VALIDITY_SECONDS, force = false): Promise<boolean> {
  if (!kc?.authenticated) return Promise.resolve(false)
  if (refreshInFlight) {
    if (!force || refreshInFlightForced) return refreshInFlight
    // 진행 중인 일반 갱신은 만료 전이면 토큰을 바꾸지 않으므로, 끝난 뒤 바뀌지 않았으면 강제로 갱신한다
    const before = kc.token
    return refreshInFlight.then((ok) => {
      if (!ok || kc?.token !== before) return ok
      return refreshToken(minValidity, true)
    })
  }
  const instance = kc
  const run = instance
    .updateToken(force ? -1 : minValidity)
    .then(() => true)
    .catch((err: unknown) => {
      if (!isRefreshRejected(err)) throw err
      writeHint(false)
      void instance.clearToken()
      emit()
      return false
    })
    .finally(() => {
      if (refreshInFlight === run) refreshInFlight = null
    })
  refreshInFlight = run
  refreshInFlightForced = force
  return run
}

/** 만료가 가까우면 Refresh Token으로 갱신한 뒤 Access Token을 돌려준다. 메모리 값만 쓴다. 갱신 중 네트워크 오류는 던진다. */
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
  refreshInFlightForced = false
  loggingOut = false
  listeners.clear()
}
