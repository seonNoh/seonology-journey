import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

const getAccessToken = vi.hoisted(() => vi.fn<(force?: boolean) => Promise<string | undefined>>())
vi.mock('./auth', () => ({ getAccessToken }))

import { api, ApiError, unwrap, withIdempotencyKey } from './client'

const V7 = /^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/
const TRIP = '01900000-0000-7000-8000-000000000001'

interface Sent {
  method: string
  path: string
  auth: string | null
  key: string | null
  body: string
}
let sent: Sent[]
let respond: (s: Sent) => Response | Promise<Response>
const json = (status: number, body: unknown) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
const unauthorized = () =>
  json(401, { error: { code: 'UNAUTHORIZED', message: 'x', traceId: 't' } })

let token: string | undefined
beforeEach(() => {
  sent = []
  token = 'old'
  respond = () => json(200, {})
  getAccessToken.mockReset().mockImplementation(async (force) => {
    if (force) token = 'new'
    return token
  })
  vi.stubGlobal('fetch', async (request: Request) => {
    const s = {
      method: request.method,
      path: new URL(request.url).pathname,
      auth: request.headers.get('Authorization'),
      key: request.headers.get('Idempotency-Key'),
      body: await request.text(),
    }
    sent.push(s)
    return respond(s)
  })
})
afterEach(() => vi.unstubAllGlobals())

const patchCard = () =>
  unwrap(
    api.PATCH('/api/v1/cards/{cardId}', {
      params: { path: { cardId: TRIP } },
      body: { version: 1, title: '제목' },
    }),
  )

describe('401 응답', () => {
  it('토큰을 갱신해 본문과 Idempotency-Key가 같은 요청을 한 번 다시 보낸다', async () => {
    respond = (s) => (s.auth === 'Bearer new' ? json(200, { ok: 1 }) : unauthorized())
    await expect(patchCard()).resolves.toEqual({ ok: 1 })
    expect(sent.map((s) => s.auth)).toEqual(['Bearer old', 'Bearer new'])
    expect(sent[1].key).toMatch(V7)
    expect(sent[1].key).toBe(sent[0].key)
    expect(sent[1].body).toBe('{"version":1,"title":"제목"}')
    expect(sent[1].body).toBe(sent[0].body)
  })

  it('다시 보낸 요청도 401이면 더 보내지 않고 오류를 돌려준다', async () => {
    respond = unauthorized
    await expect(patchCard()).rejects.toMatchObject({ status: 401, code: 'UNAUTHORIZED' })
    expect(sent).toHaveLength(2)
  })

  it('동시에 401을 받아도 이미 갱신한 토큰이 있으면 강제로 갱신하지 않는다', async () => {
    respond = (s) => (s.auth === 'Bearer new' ? json(200, {}) : unauthorized())
    const slow = respond
    let release = () => {}
    const gate = new Promise<void>((r) => (release = r))
    respond = async (s) => {
      if (s.path.endsWith('/me') && s.auth === 'Bearer old') await gate
      return slow(s)
    }
    const me = unwrap(api.GET('/api/v1/me'))
    await unwrap(api.GET('/api/v1/trips'))
    release()
    await me
    expect(getAccessToken.mock.calls.filter(([force]) => force)).toHaveLength(1)
    expect(sent).toHaveLength(4)
  })

  it('토큰이 거부되어 갱신하지 못하면 처음 401을 돌려준다', async () => {
    respond = unauthorized
    getAccessToken.mockImplementation(async (force) => (force ? undefined : 'old'))
    await expect(patchCard()).rejects.toMatchObject({ status: 401 })
    expect(sent).toHaveLength(1)
  })

  it('토큰 갱신이 네트워크 오류이면 NETWORK 오류이다', async () => {
    getAccessToken.mockRejectedValue(new TypeError('Failed to fetch'))
    await expect(patchCard()).rejects.toMatchObject({ status: 0, code: 'NETWORK' })
    expect(sent).toHaveLength(0)
  })

  it('401이 아닌 오류는 다시 보내지 않는다', async () => {
    respond = () =>
      json(409, { error: { code: 'VERSION_CONFLICT', message: 'x', currentVersion: 3 } })
    const err = await patchCard().catch((e: unknown) => e)
    expect(err).toBeInstanceOf(ApiError)
    expect(err).toMatchObject({ code: 'VERSION_CONFLICT', currentVersion: 3 })
    expect(sent).toHaveLength(1)
  })
})

describe('Idempotency-Key', () => {
  it('변경 요청마다 새 UUIDv7을 붙인다', async () => {
    await patchCard()
    await patchCard()
    await unwrap(api.DELETE('/api/v1/cards/{cardId}', { params: { path: { cardId: TRIP } } }))
    await unwrap(api.POST('/api/v1/trips/{tripId}/restore', { params: { path: { tripId: TRIP } } }))
    for (const s of sent) expect(s.key).toMatch(V7)
    expect(new Set(sent.map((s) => s.key)).size).toBe(4)
  })

  it('영수증 다시 인식에는 붙인다. 실패 작업 재시도와 주소 끝이 같다', async () => {
    await unwrap(api.POST('/api/v1/receipt-scans/{id}/retry', { params: { path: { id: TRIP } } }))
    expect(sent[0].key).toMatch(V7)
  })

  it('여러 사진의 일괄 처리에는 붙인다', async () => {
    await unwrap(api.POST('/api/v1/media:batch', { body: { action: 'trash', items: [] } }))
    expect(sent[0].key).toMatch(V7)
  })

  it('직접 정한 키를 그대로 보낸다', async () => {
    await unwrap(
      api.PATCH('/api/v1/me/settings', {
        ...withIdempotencyKey('01900000-0000-7000-8000-00000000abcd'),
        body: { version: 1 },
      }),
    )
    expect(sent[0].key).toBe('01900000-0000-7000-8000-00000000abcd')
  })

  it('조회와 서버가 저장하지 않는 요청에는 붙이지 않는다', async () => {
    const path = { tripId: TRIP }
    await unwrap(api.GET('/api/v1/trips'))
    await unwrap(api.POST('/api/v1/trips/{tripId}/calendar:sync', { params: { path } }))
    await unwrap(
      api.POST('/api/v1/trips/{tripId}/jobs/{jobId}/retry', {
        params: { path: { ...path, jobId: TRIP } },
      }),
    )
    await unwrap(
      api.POST('/api/v1/uploads/{id}/parts:sign', {
        params: { path: { id: TRIP } },
        body: { numbers: [1] },
      }),
    )
    await unwrap(api.DELETE('/api/v1/uploads/{id}', { params: { path: { id: TRIP } } }))
    await unwrap(api.POST('/api/v1/downloads', { body: { trip_id: TRIP } }))
    await unwrap(api.DELETE('/api/v1/integrations/google-calendar'))
    await unwrap(api.POST('/api/v1/integrations/google-calendar:authorize'))
    await unwrap(
      api.DELETE('/api/v1/push/devices/{deviceId}', { params: { path: { deviceId: TRIP } } }),
    )
    expect(sent.map((s) => s.key)).toEqual(sent.map(() => null))
  })
})
