import createClient from 'openapi-fetch'
import type { paths } from './schema'
import { getAccessToken } from './auth'
import { env } from '@/lib/env'

export type ApiErrorCode =
  | 'VERSION_CONFLICT'
  | 'UNAUTHORIZED'
  | 'FORBIDDEN'
  | 'NOT_FOUND'
  | 'VALIDATION_FAILED'
  | 'PROVIDER_UNAVAILABLE'
  | 'RATE_LIMITED'
  | 'INTERNAL'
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

export const api = createClient<paths>({ baseUrl: env.apiBase })

api.use({
  async onRequest({ request }) {
    const token = await getAccessToken()
    if (token) request.headers.set('Authorization', `Bearer ${token}`)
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
