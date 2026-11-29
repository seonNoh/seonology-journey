import { createHash, randomBytes } from 'node:crypto'
import type { IncomingMessage, ServerResponse } from 'node:http'
import { b64url, CORS, decodeJwt, jwt, readBody, send } from './util'

/** 시험 제어 값과 호출 기록. 모든 값은 메모리에만 둔다. */
export const control = {
  accessTtlSec: 300,
  refreshTtlSec: 1800,
  loginUser: 'seon',
}

export interface AuthRecord {
  idpHint: string | null
  codeChallengeMethod: string | null
  prompt: string | null
  responseType: string | null
  user: string
}

export const oidcStats = {
  authRequests: [] as AuthRecord[],
  grants: { authorization_code: 0, refresh_token: 0 },
  rejectedRefresh: 0,
  pkceFailures: 0,
  logouts: 0,
}

export function resetOidc(): void {
  control.accessTtlSec = 300
  control.loginUser = 'seon'
  oidcStats.authRequests = []
  oidcStats.grants = { authorization_code: 0, refresh_token: 0 }
  oidcStats.rejectedRefresh = 0
  oidcStats.pkceFailures = 0
  oidcStats.logouts = 0
  sessions.clear()
  codes.clear()
  activeRefresh.clear()
}

interface Code {
  challenge: string | null
  nonce: string | null
  redirectUri: string
  clientId: string
  user: string
  sessionId: string
}

const REALM = 'seonology-journey'
const sessions = new Map<string, string>() // sessionId -> user
const codes = new Map<string, Code>()
const activeRefresh = new Map<string, string>() // refresh jti -> sessionId

export function issuerOf(origin: string): string {
  return `${origin}/realms/${REALM}`
}

export const displayNameOf = (user: string): string =>
  user === 'kkogu' ? 'Kkogu' : user === 'seon' ? 'Seon' : user

function issueTokens(
  origin: string,
  sessionId: string,
  user: string,
  clientId: string,
  nonce: string | null,
) {
  const iat = Math.floor(Date.now() / 1000)
  const base = {
    iss: issuerOf(origin),
    aud: clientId,
    sub: `mock-sub-${user}`,
    azp: clientId,
    iat,
    session_state: sessionId,
    sid: sessionId,
    preferred_username: user,
  }
  const refreshJti = randomBytes(12).toString('hex')
  activeRefresh.set(refreshJti, sessionId)
  return {
    access_token: jwt({
      ...base,
      typ: 'Bearer',
      exp: iat + control.accessTtlSec,
      jti: randomBytes(8).toString('hex'),
      realm_access: { roles: user === 'intruder' ? [] : ['journey-admin'] },
    }),
    id_token: jwt({
      ...base,
      typ: 'ID',
      exp: iat + control.accessTtlSec,
      ...(nonce ? { nonce } : {}),
      name: displayNameOf(user),
    }),
    refresh_token: jwt({
      ...base,
      typ: 'Refresh',
      exp: iat + control.refreshTtlSec,
      jti: refreshJti,
    }),
    token_type: 'Bearer',
    expires_in: control.accessTtlSec,
    refresh_expires_in: control.refreshTtlSec,
    'not-before-policy': 0,
    session_state: sessionId,
    scope: 'openid',
  }
}

function cookie(req: IncomingMessage, name: string): string | undefined {
  const raw = req.headers.cookie ?? ''
  for (const part of raw.split(';')) {
    const [k, ...v] = part.trim().split('=')
    if (k === name) return v.join('=')
  }
  return undefined
}

const COOKIE = 'mock_kc_session'

/** Keycloak 프로토콜 흉내. 처리했으면 true */
export async function handleOidc(
  req: IncomingMessage,
  res: ServerResponse,
  url: URL,
  origin: string,
): Promise<boolean> {
  const prefix = `/realms/${REALM}/protocol/openid-connect/`
  if (!url.pathname.startsWith(prefix)) return false
  const endpoint = url.pathname.slice(prefix.length)

  if (endpoint === 'auth') {
    const q = url.searchParams
    const redirectUri = q.get('redirect_uri') ?? ''
    const state = q.get('state') ?? ''
    const fragment = (q.get('response_mode') ?? 'fragment') === 'fragment'
    const prompt = q.get('prompt')
    const hint = q.get('kc_idp_hint')
    oidcStats.authRequests.push({
      idpHint: hint,
      codeChallengeMethod: q.get('code_challenge_method'),
      prompt,
      responseType: q.get('response_type'),
      user: control.loginUser,
    })
    const existing = cookie(req, COOKIE)
    const back = (params: Record<string, string>, extraHeaders: Record<string, string> = {}) => {
      const sep = fragment ? '#' : redirectUri.includes('?') ? '&' : '?'
      const qs = new URLSearchParams(params).toString()
      res.writeHead(302, { Location: `${redirectUri}${sep}${qs}`, ...extraHeaders })
      res.end()
    }
    if (prompt === 'none' && !(existing && sessions.has(existing))) {
      back({ error: 'login_required', state })
      return true
    }
    const sessionId =
      existing && sessions.has(existing) ? existing : randomBytes(12).toString('hex')
    const user = sessions.get(sessionId) ?? control.loginUser
    sessions.set(sessionId, user)
    const code = randomBytes(16).toString('hex')
    codes.set(code, {
      challenge: q.get('code_challenge'),
      nonce: q.get('nonce'),
      redirectUri,
      clientId: q.get('client_id') ?? '',
      user,
      sessionId,
    })
    back(
      { state, session_state: sessionId, iss: issuerOf(origin), code },
      { 'Set-Cookie': `${COOKIE}=${sessionId}; Path=/; SameSite=Lax` },
    )
    return true
  }

  if (endpoint === 'token' && req.method === 'POST') {
    const form = new URLSearchParams((await readBody(req)).toString('utf8'))
    const grant = form.get('grant_type')
    const clientId = form.get('client_id') ?? ''
    if (grant === 'authorization_code') {
      const c = codes.get(form.get('code') ?? '')
      codes.delete(form.get('code') ?? '')
      const verifier = form.get('code_verifier') ?? ''
      const okPkce =
        !!c?.challenge && b64url(createHash('sha256').update(verifier).digest()) === c.challenge
      if (!c || c.redirectUri !== form.get('redirect_uri') || c.clientId !== clientId || !okPkce) {
        if (c && !okPkce) oidcStats.pkceFailures++
        send(res, 400, { error: 'invalid_grant', error_description: 'Code not valid' })
        return true
      }
      oidcStats.grants.authorization_code++
      send(res, 200, issueTokens(origin, c.sessionId, c.user, c.clientId, c.nonce))
      return true
    }
    if (grant === 'refresh_token') {
      const payload = decodeJwt(form.get('refresh_token') ?? '')
      const jti = String(payload?.jti ?? '')
      const sid = activeRefresh.get(jti)
      if (!sid || !sessions.has(sid)) {
        oidcStats.rejectedRefresh++
        send(res, 400, { error: 'invalid_grant', error_description: 'Token is not active' })
        return true
      }
      activeRefresh.delete(jti) // 회전: 한 번 쓴 Refresh Token은 다시 받아주지 않는다
      oidcStats.grants.refresh_token++
      send(res, 200, issueTokens(origin, sid, sessions.get(sid)!, clientId, null))
      return true
    }
    send(res, 400, { error: 'unsupported_grant_type' })
    return true
  }

  if (endpoint === 'logout') {
    oidcStats.logouts++
    const sid = cookie(req, COOKIE)
    if (sid) sessions.delete(sid)
    const back =
      url.searchParams.get('post_logout_redirect_uri') ??
      url.searchParams.get('redirect_uri') ??
      `${origin}/`
    res.writeHead(302, { Location: back, 'Set-Cookie': `${COOKIE}=; Path=/; Max-Age=0`, ...CORS })
    res.end()
    return true
  }

  send(res, 404, { error: 'not_found' })
  return true
}
