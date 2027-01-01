import { randomBytes } from 'node:crypto'
import type { IncomingMessage, ServerResponse } from 'node:http'

export function uuidv7(): string {
  const ts = BigInt(Date.now())
  const b = randomBytes(16)
  b[0] = Number((ts >> 40n) & 0xffn)
  b[1] = Number((ts >> 32n) & 0xffn)
  b[2] = Number((ts >> 24n) & 0xffn)
  b[3] = Number((ts >> 16n) & 0xffn)
  b[4] = Number((ts >> 8n) & 0xffn)
  b[5] = Number(ts & 0xffn)
  b[6] = (b[6]! & 0x0f) | 0x70
  b[8] = (b[8]! & 0x3f) | 0x80
  const h = b.toString('hex')
  return `${h.slice(0, 8)}-${h.slice(8, 12)}-${h.slice(12, 16)}-${h.slice(16, 20)}-${h.slice(20)}`
}

export const subOf = (user: string): string => `mock-sub-${user}`

export const nowIso = (): string => new Date().toISOString()

/** Allow-Origin은 요청 Origin을 되돌려 주는 쪽(main.ts)에서 붙인다. keycloak-js는 토큰 요청에 쿠키를 싣는다. */
export const CORS: Record<string, string> = {
  'Access-Control-Allow-Credentials': 'true',
  'Access-Control-Allow-Methods': 'GET,POST,PATCH,PUT,DELETE,OPTIONS',
  // 운영 인그레스의 `api-cors`와 같은 목록이다. Accept는 keycloak-js의 토큰 요청에 쓴다
  'Access-Control-Allow-Headers':
    'Accept,Accept-Language,Authorization,Content-Type,Idempotency-Key,If-None-Match,X-Request-Id',
  'Access-Control-Expose-Headers': 'ETag,X-Request-Id',
  'Access-Control-Max-Age': '600',
}

export function send(
  res: ServerResponse,
  status: number,
  body?: unknown,
  headers: Record<string, string> = {},
): void {
  const payload =
    body === undefined
      ? undefined
      : Buffer.isBuffer(body)
        ? body
        : Buffer.from(JSON.stringify(body))
  res.writeHead(status, {
    ...CORS,
    ...(payload && !Buffer.isBuffer(body)
      ? { 'Content-Type': 'application/json; charset=utf-8' }
      : {}),
    ...headers,
  })
  res.end(payload)
}

export function readBody(req: IncomingMessage): Promise<Buffer> {
  return new Promise((resolve, reject) => {
    const parts: Buffer[] = []
    req.on('data', (c: Buffer) => parts.push(c))
    req.on('end', () => resolve(Buffer.concat(parts)))
    req.on('error', reject)
  })
}

export function b64url(buf: Buffer | string): string {
  return Buffer.from(buf).toString('base64url')
}

export function jwt(payload: Record<string, unknown>): string {
  // 시험용 무서명 토큰. 웹 앱은 토큰 서명을 검증하지 않고 API 서버가 검증한다.
  return `${b64url(JSON.stringify({ alg: 'none', typ: 'JWT' }))}.${b64url(JSON.stringify(payload))}.`
}

export function decodeJwt(token: string): Record<string, any> | null {
  const p = token.split('.')[1]
  if (!p) return null
  try {
    return JSON.parse(Buffer.from(p, 'base64url').toString('utf8'))
  } catch {
    return null
  }
}

export function haversineM(
  a: { lat: number; lng: number },
  b: { lat: number; lng: number },
): number {
  const R = 6371000
  const rad = (d: number) => (d * Math.PI) / 180
  const dLat = rad(b.lat - a.lat)
  const dLng = rad(b.lng - a.lng)
  const s =
    Math.sin(dLat / 2) ** 2 + Math.cos(rad(a.lat)) * Math.cos(rad(b.lat)) * Math.sin(dLng / 2) ** 2
  return 2 * R * Math.asin(Math.sqrt(s))
}
