import { createHash } from 'node:crypto'
import type { IncomingMessage, ServerResponse } from 'node:http'
import { Readable } from 'node:stream'
import { pipeline } from 'node:stream/promises'
import type { Spec } from './spec'
import { store, type Rec } from './store'
import { CORS, decodeJwt, nowIso, readBody, send, uuidv7 } from './util'

/** 목 API의 공통부: 경로 등록, 오류, 쪽 나누기, 인증, 요청·응답 검증. 경로는 `routes/`에 있다 */

export class HttpError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
    message: string,
    readonly currentVersion?: number,
  ) {
    super(message)
  }
}

export interface Ctx {
  /** 요청을 보낸 웹 앱의 주소(Origin 헤더) */
  appOrigin: string
  params: Record<string, string>
  query: URLSearchParams
  body: any
  raw: Buffer
  user: string
  origin: string
}
export interface Result {
  status: number
  body?: unknown
  headers?: Record<string, string>
  /** JSON 대신 차례로 보낼 내용. 받는 쪽이 끊으면 나머지를 만들지 않는다 */
  stream?: Iterable<Buffer>
}
type Handler = (c: Ctx) => Result | Promise<Result>

interface Route {
  method: string
  re: RegExp
  names: string[]
  opId: string
  handler: Handler
  /** 정의 파일에 아직 없는 요청·응답 형식은 직접 지정한다 */
  reqSchema?: object
  resSchema?: string
  /** 로그인하지 않은 사람이 부르는 경로. `user`는 빈 문자열이다 */
  noAuth?: boolean
  /** 오류를 포함한 모든 응답에 붙이는 헤더 */
  headers?: Record<string, string>
  /** 정의에 없는 본문 필드와 쿼리도 거절한다. 정의에 `additionalProperties: false`가 거의 없어 검증기만으로는 통과한다 */
  strict?: boolean
}

export const apiStats = {
  requests: 0,
  validationFailures: [] as string[],
  calendarConnectBodies: [] as Rec[],
  /** `/visits:batch`가 받은 본문의 원문. 검증에 실패한 요청도 남긴다 */
  visitBatches: [] as string[],
  unauthorized: 0,
  /** 로그인 없는 경로에 `Authorization`을 보낸 요청. 공유 화면은 0이어야 한다 */
  publicWithAuth: 0,
  /** `Idempotency-Key`를 보낸 요청, 저장된 응답을 돌려준 요청, 내용이 달라 거부한 요청의 수 */
  idempotency: { keyed: 0, replayed: 0, mismatched: 0 },
}

export function resetApi(): void {
  apiStats.requests = 0
  apiStats.validationFailures = []
  apiStats.calendarConnectBodies = []
  apiStats.visitBatches = []
  apiStats.unauthorized = 0
  apiStats.publicWithAuth = 0
  apiStats.idempotency = { keyed: 0, replayed: 0, mismatched: 0 }
  saved.clear()
}

const routes: Route[] = []

export function route(
  method: string,
  path: string,
  opId: string,
  handler: Handler,
  extra: Partial<Route> = {},
): void {
  const names: string[] = []
  const re = new RegExp(
    '^' +
      path.replace(/[.*+?^$()|[\]\\]/g, '\\$&').replace(/\{([^}]+)\}/g, (_m, n: string) => {
        names.push(n)
        return '([^/]+)'
      }) +
      '$',
  )
  routes.push({ method, re, names, opId, handler, ...extra })
}

export const bad = (message: string) => new HttpError(400, 'VALIDATION_FAILED', message)
export const notFound = (what: string) =>
  new HttpError(404, 'NOT_FOUND', `${what}을(를) 찾을 수 없습니다.`)
export const forbidden = (message: string) => new HttpError(403, 'FORBIDDEN', message)
export const conflict = (what: string, v: number) =>
  new HttpError(409, 'VERSION_CONFLICT', `다른 기기에서 먼저 수정된 ${what}입니다.`, v)

export function page(items: Rec[], q: URLSearchParams, extra: Rec = {}): Result {
  const limit = Number(q.get('limit') ?? 50)
  // 실제 서버처럼 100을 넘으면 거부한다
  if (!Number.isInteger(limit) || limit < 1 || limit > 100) throw bad('limit는 1~100입니다.')
  const offset = Number(q.get('cursor') ?? 0) || 0
  const slice = items.slice(offset, offset + limit)
  const next = offset + limit < items.length ? String(offset + limit) : null
  return { status: 200, body: { items: slice, nextCursor: next, ...extra } }
}

export function trip(id: string): Rec {
  const t = store.trips.get(id)
  if (!t) throw notFound('여정')
  return t
}

export function card(id: string): Rec {
  const c = store.cards.get(id)
  if (!c) throw notFound('카드')
  return c
}

export const requiresDay = (category: string, status: string) =>
  category === 'transit' ||
  category === 'lodging' ||
  (category === 'schedule' && status === 'confirmed')

export function applyPatch(target: Rec, body: Rec, who: string, label: string): void {
  if (body.version !== target.version) throw conflict(label, target.version)
  for (const [k, v] of Object.entries(body)) if (k !== 'version') target[k] = v
  target.version += 1
  target.updated_by = who
  if ('updated_at' in target || label === '카드' || label === '여정') target.updated_at = nowIso()
}

// ───────── Idempotency-Key ─────────
interface SavedResponse {
  /** 메서드, 경로, 본문의 해시. 다르면 같은 키로 다른 내용을 보낸 것이다 */
  fingerprint: string
  status: number
  body?: unknown
}
interface IdempotencySlot {
  stored?: SavedResponse
  save: (r: Result) => void
}

const saved = new Map<string, SavedResponse>()
const UUID_V7 = /^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/i
/**
 * 서버가 키의 형식만 확인하고 응답을 저장하지 않는 요청.
 * `/uploads`는 업로드 번호로 중복을 막고, `/shares`와 `/downloads`의 응답에는 토큰이 있어 저장하지 않는다.
 */
const NOT_SAVED =
  /(\/media:presign|\/media:confirm|\/calendar:sync|\/jobs\/[^/]+\/retry|\/v1\/shares|\/v1\/downloads)$|\/api\/v1\/(integrations|push|uploads)(\/|$)/

/** 헤더가 없으면 null이다. UUIDv7이 아니거나 같은 키로 다른 내용을 보내면 400이다 */
function idempotencySlot(
  req: IncomingMessage,
  path: string,
  user: string,
  raw: Buffer,
): IdempotencySlot | null {
  const key = String(req.headers['idempotency-key'] ?? '')
  if (!key || req.method === 'GET' || path.endsWith('/vouchers:parse')) return null
  if (!UUID_V7.test(key)) throw bad('Idempotency-Key는 UUIDv7이어야 합니다.')
  if (NOT_SAVED.test(path)) return null
  apiStats.idempotency.keyed++
  const id = `${user}:${key.toLowerCase()}`
  const fingerprint = createHash('sha256')
    .update(`${req.method} ${path}\n`)
    .update(raw)
    .digest('hex')
  const stored = saved.get(id)
  if (stored && stored.fingerprint !== fingerprint) {
    apiStats.idempotency.mismatched++
    throw new HttpError(400, 'IDEMPOTENCY_MISMATCH', '같은 키로 다른 내용을 보냈습니다.')
  }
  if (stored) apiStats.idempotency.replayed++
  return {
    stored,
    // 저장소의 객체는 나중에 바뀌므로 응답 시점의 값을 복사한다. 실패한 요청은 저장하지 않는다
    save: (r) => saved.set(id, { ...structuredClone(r), fingerprint }),
  }
}

// ───────── 디스패치 ─────────
export async function handleApi(
  spec: Spec,
  req: IncomingMessage,
  res: ServerResponse,
  url: URL,
  origin: string,
): Promise<boolean> {
  if (!url.pathname.startsWith('/api/')) return false
  const traceId = uuidv7()
  const fail = (e: HttpError) =>
    send(
      res,
      e.status,
      {
        error: {
          code: e.code,
          message: e.message,
          ...(e.currentVersion !== undefined ? { currentVersion: e.currentVersion } : {}),
          traceId,
        },
      },
      { ...matched?.headers, 'X-Request-Id': traceId },
    )

  let matched: Route | undefined
  let params: Record<string, string> = {}
  for (const r of routes) {
    if (r.method !== req.method) continue
    const m = r.re.exec(url.pathname)
    if (!m) continue
    matched = r
    params = Object.fromEntries(r.names.map((n, i) => [n, decodeURIComponent(m[i + 1]!)]))
    break
  }
  if (!matched) {
    fail(new HttpError(404, 'NOT_FOUND', `${req.method} ${url.pathname}는 정의에 없는 경로입니다.`))
    return true
  }
  apiStats.requests++

  const authz = String(req.headers.authorization ?? '')
  if (matched.noAuth && authz) apiStats.publicWithAuth++
  const payload = authz.startsWith('Bearer ') ? decodeJwt(authz.slice(7)) : null
  const expired = !payload || typeof payload.exp !== 'number' || payload.exp * 1000 < Date.now()
  if (!matched.noAuth && expired) {
    apiStats.unauthorized++
    fail(new HttpError(401, 'UNAUTHORIZED', '인증이 필요합니다.'))
    return true
  }
  const user = matched.noAuth ? '' : String(payload?.preferred_username ?? '')
  if (!matched.noAuth && user !== 'seon' && user !== 'kkogu') {
    fail(new HttpError(403, 'FORBIDDEN', '허용되지 않은 계정입니다.'))
    return true
  }

  const raw = await readBody(req)
  if (matched.opId === 'importVisits') apiStats.visitBatches.push(raw.toString('utf8'))
  const ctype = String(req.headers['content-type'] ?? '')
  let body: any
  if (ctype.includes('application/json') && raw.length > 0) {
    try {
      body = JSON.parse(raw.toString('utf8'))
    } catch {
      fail(bad('JSON 본문을 읽을 수 없습니다.'))
      return true
    }
  }

  const reqValidator = matched.reqSchema
    ? spec.custom(`req:${matched.opId}`, matched.reqSchema)
    : spec.request(matched.opId)
  if (reqValidator && !reqValidator(body)) {
    const msg = `요청이 정의와 다릅니다: ${spec.describeErrors(reqValidator)}`
    apiStats.validationFailures.push(`REQ ${matched.opId} ${msg}`)
    fail(bad(msg))
    return true
  }
  if (matched.strict) {
    const extra = [
      ...spec.undeclaredInRequest(matched.opId, body),
      ...spec.queryProblems(matched.opId, url.searchParams),
    ]
    if (extra.length > 0) {
      const msg = `요청이 정의와 다릅니다: ${extra.join('; ')}`
      apiStats.validationFailures.push(`REQ ${matched.opId} ${msg}`)
      fail(bad(msg))
      return true
    }
  }

  let slot: IdempotencySlot | null
  try {
    slot = idempotencySlot(req, url.pathname, user, raw)
  } catch (e) {
    fail(e as HttpError)
    return true
  }
  if (slot?.stored) {
    send(res, slot.stored.status, slot.stored.body, { 'X-Request-Id': traceId })
    return true
  }

  let result: Result
  try {
    result = await matched.handler({
      appOrigin: String(req.headers.origin ?? ''),
      params,
      query: url.searchParams,
      body,
      raw,
      user,
      origin,
    })
  } catch (e) {
    if (e instanceof HttpError) {
      fail(e)
      return true
    }
    throw e
  }

  const validator = matched.resSchema
    ? spec.schema(matched.resSchema)
    : spec.response(matched.opId, result.status)
  const problems: string[] = []
  if (result.body !== undefined && validator && !validator(result.body))
    problems.push(spec.describeErrors(validator))
  if (matched.strict && !spec.hasResponse(matched.opId, result.status))
    problems.push('정의에 없는 응답 코드')
  if (matched.strict && result.body !== undefined)
    problems.push(...spec.undeclaredInResponse(matched.opId, result.status, result.body))
  if (problems.length > 0) {
    const msg = `응답이 정의와 다릅니다(${matched.opId} ${result.status}): ${problems.join('; ')}`
    apiStats.validationFailures.push(`RES ${msg}`)
    send(res, 500, { error: { code: 'INTERNAL', message: msg, traceId } })
    return true
  }
  const headers = { ...matched.headers, ...result.headers, 'X-Request-Id': traceId }
  if (result.stream) {
    res.writeHead(result.status, { ...CORS, ...headers })
    // 받는 쪽이 먼저 끊으면 오류가 난다. 이미 보낸 응답을 바꿀 수 없으므로 넘어간다
    await pipeline(Readable.from(result.stream), res).catch(() => {})
    return true
  }
  slot?.save(result)
  send(res, result.status, result.body, headers)
  return true
}
