/**
 * Google 캘린더 연결·설정 변경 호출.
 * 공통 규칙에 따라 서버 정의는 `POST …/google-calendar:connect`(code, state, redirectUri)와
 * `PATCH …/google-calendar`(targetCalendarId, syncEnabled)로 바뀐다. 이 작업 트리의 생성 타입
 * (`schema.d.ts`)에는 아직 반영되지 않았으므로(S1 재생성본이 합쳐지면 사라질 차이) 요청 형식을 여기서 직접 정의한다.
 */
import { ApiError } from './client'
import { getAccessToken } from './auth'
import { env } from '@/lib/env'
import type { CalendarConnection } from './types'

export interface CalendarConnectRequest {
  code: string
  state: string
  redirectUri: string
}

export interface CalendarPatchRequest {
  targetCalendarId?: string
  syncEnabled?: boolean
}

async function send<T>(method: string, path: string, body: unknown): Promise<T> {
  const token = await getAccessToken()
  let res: Response
  try {
    res = await fetch(`${env.apiBase}${path}`, {
      method,
      headers: {
        'Content-Type': 'application/json',
        ...(token ? { Authorization: `Bearer ${token}` } : {}),
      },
      body: JSON.stringify(body),
    })
  } catch (e) {
    throw new ApiError(0, 'NETWORK', e instanceof Error ? e.message : 'network error')
  }
  const text = await res.text()
  const json = text ? (JSON.parse(text) as unknown) : undefined
  if (!res.ok) {
    const err = (
      json as
        | { error?: { code?: ApiError['code']; message?: string; traceId?: string } }
        | undefined
    )?.error
    throw new ApiError(
      res.status,
      err?.code ?? 'INTERNAL',
      err?.message ?? `HTTP ${res.status}`,
      undefined,
      err?.traceId,
    )
  }
  return json as T
}

export function connectGoogleCalendar(req: CalendarConnectRequest) {
  return send<CalendarConnection>('POST', '/api/v1/integrations/google-calendar:connect', req)
}

export function patchGoogleCalendar(req: CalendarPatchRequest) {
  return send<CalendarConnection>('PATCH', '/api/v1/integrations/google-calendar', req)
}
