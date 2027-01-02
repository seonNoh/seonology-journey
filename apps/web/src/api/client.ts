import createClient from 'openapi-fetch'
import type { paths } from './schema'
import { getAccessToken } from './auth'
import { uuid7 } from './uuid7'
import { env } from '@/lib/env'

export type ApiErrorCode =
  | 'VERSION_CONFLICT'
  | 'CONFLICT'
  | 'UNAUTHORIZED'
  | 'FORBIDDEN'
  | 'NOT_FOUND'
  | 'VALIDATION_FAILED'
  | 'PROVIDER_UNAVAILABLE'
  | 'RATE_LIMITED'
  | 'INTERNAL'
  | 'CURSOR_EXPIRED'
  | 'IDEMPOTENCY_MISMATCH'
  | 'NOT_IMPLEMENTED'
  | 'NETWORK'

export class ApiError extends Error {
  readonly status: number
  readonly code: ApiErrorCode
  readonly currentVersion?: number
  readonly traceId?: string

  constructor(
    status: number,
    code: ApiErrorCode,
    message: string,
    currentVersion?: number,
    traceId?: string,
  ) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
    this.currentVersion = currentVersion
    this.traceId = traceId
  }
}

const IDEMPOTENCY_HEADER = 'Idempotency-Key'

/**
 * 서버가 `Idempotency-Key`를 저장하지 않는 변경 요청. 헤더를 보내도 효과가 없다.
 * 사진 올리기, 바우처 해석, 외부 연동, 푸시 등록, 실패 작업 재시도가 해당한다. 영수증 다시 인식(`/receipt-scans/{id}/retry`)은 키를 저장한다.
 * `/uploads`는 본문의 업로드 번호로 중복을 막고, `/downloads`는 부를 때마다 새 주소를 만든다.
 */
const NOT_IDEMPOTENT =
  /(\/vouchers:parse|\/media:presign|\/media:confirm|\/calendar:sync|\/jobs\/[^/]+\/retry)$|\/api\/v1\/((integrations|push)\/|(uploads|downloads)(\/|$))/

function acceptsIdempotencyKey(method: string, schemaPath: string): boolean {
  return /^(POST|PUT|PATCH|DELETE)$/.test(method) && !NOT_IDEMPOTENT.test(schemaPath)
}

/**
 * 사용자가 같은 저장을 다시 누르는 경우처럼 여러 번의 호출이 같은 요청일 때 키를 직접 정한다.
 * `api.POST(path, { ...withIdempotencyKey(key), body })`. 정하지 않으면 호출마다 새 키를 붙인다.
 */
export function withIdempotencyKey(key: string): { headers: Record<string, string> } {
  return { headers: { [IDEMPOTENCY_HEADER]: key } }
}

/**
 * 401이면 토큰을 갱신해 같은 요청을 한 번만 다시 보낸다. 헤더를 복사하므로 `Idempotency-Key`도 같다.
 * 갱신은 `auth.ts`가 하나로 합친다. 다른 요청이 이미 갱신했으면 그 토큰을 그대로 쓴다.
 */
async function fetchWithRefresh(request: Request): Promise<Response> {
  const sent = request.headers.get('Authorization')
  // 본문은 한 번만 읽을 수 있으므로 보내기 전에 복사한다
  const retry = sent ? request.clone() : null
  const response = await globalThis.fetch(request)
  if (response.status !== 401 || !retry) return response
  let token = await getAccessToken()
  if (token && `Bearer ${token}` === sent) token = await getAccessToken(true)
  if (!token) return response
  retry.headers.set('Authorization', `Bearer ${token}`)
  return globalThis.fetch(retry)
}

export const api = createClient<paths>({ baseUrl: env.apiBase, fetch: fetchWithRefresh })

api.use({
  async onRequest({ request, schemaPath }) {
    const token = await getAccessToken()
    if (token) request.headers.set('Authorization', `Bearer ${token}`)
    if (
      acceptsIdempotencyKey(request.method, schemaPath) &&
      !request.headers.has(IDEMPOTENCY_HEADER)
    )
      request.headers.set(IDEMPOTENCY_HEADER, uuid7())
    return request
  },
})

interface Result<D> {
  data?: D
  error?: unknown
  response: Response
}

function toApiError(status: number, body: unknown): ApiError {
  const e = (
    body as
      | {
          error?: {
            code?: ApiErrorCode
            message?: string
            currentVersion?: number
            traceId?: string
          }
        }
      | undefined
  )?.error
  return new ApiError(
    status,
    e?.code ?? 'INTERNAL',
    e?.message ?? `HTTP ${status}`,
    e?.currentVersion,
    e?.traceId,
  )
}

/** openapi-fetch 결과를 풀어 본문을 돌려주고, 오류 응답이면 ApiError를 던진다. */
export async function unwrap<D>(promise: Promise<Result<D>>): Promise<D> {
  let res: Result<D>
  try {
    res = await promise
  } catch (e) {
    if (e instanceof ApiError) throw e
    throw new ApiError(0, 'NETWORK', e instanceof Error ? e.message : 'network error')
  }
  if (!res.response.ok) throw toApiError(res.response.status, res.error)
  return res.data as D
}

export interface Page<T> {
  items: T[]
  nextCursor: string | null
}

export const PAGE_LIMIT = 100

/** nextCursor가 null이 될 때까지 모든 쪽을 모은다 */
export async function fetchAllPages<T>(
  load: (cursor: string | undefined) => Promise<Page<T>>,
): Promise<T[]> {
  const items: T[] = []
  let cursor: string | undefined
  for (let i = 0; i < 100; i++) {
    const page = await load(cursor)
    items.push(...page.items)
    if (!page.nextCursor) break
    cursor = page.nextCursor
  }
  return items
}
