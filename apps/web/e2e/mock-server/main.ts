import { createHash } from 'node:crypto'
import { createServer, type IncomingMessage, type ServerResponse } from 'node:http'
import { resolve } from 'node:path'
import { apiStats, handleApi, resetApi, VAPID_PUBLIC_KEY } from './api'
import { expireCursors, recordChange, resetChanges } from './changes'
import { imageSize } from './image'
import { anyMedia, originalFile } from './media'
import { cachedPng, imageCacheSize, parseSeedName, seedImage } from './media-files'
import { seedMedia } from './media-seed'
import { control, handleOidc, oidcStats, resetOidc } from './oidc'
import { discoverControl, resetDiscover, setDiscover } from './places'
import { receiptPng, sha256Hex } from './png'
import { recognition, resetRecognition } from './receipts'
import { Spec } from './spec'
import { resetShares, expireShares, shareControl } from './shares'
import { seed, store, type FileKind, type MediaRecord } from './store'
import { CORS, nowIso, readBody, send } from './util'
import {
  handlePart,
  isPartPath,
  PART_CORS,
  resetUploads,
  setUploads,
  uploadControl,
} from './uploads'
import { attachWebSocket, cardChanged, closeAllSockets, resetWs, wsControl, wsStats } from './ws'
import { attachment, downloadName, expireArchives, resetZip, zipControl } from './zip'

/**
 * Journey API 목 서버. `packages/api-schema/openapi.yaml`로 요청·응답을 검증하고,
 * Keycloak(OIDC Authorization Code + PKCE) 프로토콜과 WebSocket 방, 사진 저장소(R2 PUT)를 흉내 낸다.
 * 시험 전용이며 어떤 비밀 값도 쓰지 않는다.
 */
const PORT = Number(process.env.MOCK_PORT ?? 4010)
const ORIGIN = process.env.MOCK_ORIGIN ?? `http://localhost:${PORT}`
const SPEC_PATH =
  process.env.OPENAPI_PATH ??
  resolve(import.meta.dirname, '../../../../packages/api-schema/openapi.yaml')

export const spec = new Spec(SPEC_PATH)
store.origin = ORIGIN
seed()

/** 본문을 Range 요청에 맞춰 보낸다(`<video>`는 구간 요청을 보낸다) */
function sendBytes(
  req: IncomingMessage,
  res: ServerResponse,
  body: Buffer,
  type: string,
  headers: Record<string, string> = {},
): void {
  const range = /^bytes=(\d*)-(\d*)$/.exec(String(req.headers.range ?? ''))
  const base = {
    'Content-Type': type,
    'Accept-Ranges': 'bytes',
    'Cache-Control': 'no-store',
    ...headers,
  }
  if (!range) return send(res, 200, body, base)
  const start = range[1] ? Number(range[1]) : 0
  const end = range[2] ? Math.min(Number(range[2]), body.length - 1) : body.length - 1
  if (start > end || start >= body.length)
    return send(res, 416, undefined, { 'Content-Range': `bytes */${body.length}` })
  send(res, 206, body.subarray(start, end + 1), {
    ...base,
    'Content-Range': `bytes ${start}-${end}/${body.length}`,
  })
}

/** 올린 영수증은 원본을, 예시 영수증은 품목 줄을 그린 그림을 내보낸다 */
function receiptImage(name: string): { body: Buffer; type: string } | null {
  const m = /^receipt-(.+)-(\d+)$/.exec(name)
  const f = m && store.receiptFiles.get(m[1]!)?.find((x) => x.page === Number(m[2]))
  if (!f) return null
  if (f.bytes) return { body: f.bytes, type: f.mime_type }
  if (!f.lines) return null
  const { lines } = f
  const body = cachedPng(`receipt:${lines}`, () => receiptPng(600, 1200, lines))
  return { body, type: 'image/png' }
}

const readJson = async (req: IncomingMessage) =>
  JSON.parse((await readBody(req)).toString('utf8') || '{}')

/** 올린 사진의 파일. `s`가 없으면 원본이다 */
function uploadedFile(rec: MediaRecord, size: string | null): { body?: Buffer; type: string } {
  const mime = String(rec.item.mime_type)
  const file = rec.files?.[size as FileKind]
  if (file) return { body: file.bytes, type: file.mime }
  // 동영상의 썸네일 주소는 업로드한 포스터를 내보낸다
  if (size && rec.posterBytes)
    return { body: rec.posterBytes, type: rec.posterMime ?? 'image/webp' }
  return { body: rec.bytes, type: mime }
}

/** 사진 저장소의 조회 주소. 원본에는 서버처럼 내려받을 이름을 붙인다 */
function sendFile(req: IncomingMessage, res: ServerResponse, url: URL): void {
  const name = decodeURIComponent(url.pathname.slice('/files/'.length))
  const q = url.searchParams
  const size = q.get('s')
  const missing = () => send(res, 404, { error: 'not found' })
  if (q.has('share') && Number(q.get('share')) !== shareControl.generation)
    return send(res, 403, { error: 'ExpiredRequest' })
  if (name.startsWith('receipt-')) {
    const image = receiptImage(name)
    return image ? sendBytes(req, res, image.body, image.type) : missing()
  }
  const named = (id: string | null): Record<string, string> => {
    const rec = id && !size ? anyMedia(id) : undefined
    return rec ? { 'Content-Disposition': attachment(downloadName(rec.item)) } : {}
  }
  if (name.startsWith('up-')) {
    const rec = anyMedia(name.slice(3))
    const file = rec && uploadedFile(rec, size)
    return file?.body ? sendBytes(req, res, file.body, file.type, named(rec!.item.id)) : missing()
  }
  if (name === 'seed-clip.webm')
    return sendBytes(req, res, originalFile(name, q)!, 'video/webm', named(q.get('id')))
  const image = parseSeedName(name)
  if (!image) return missing()
  send(res, 200, size ? seedImage(image, size) : originalFile(name, q)!, {
    'Content-Type': 'image/png',
    'Cache-Control': 'public, max-age=3600',
    ...named(image.id),
  })
}

const STYLE = {
  version: 8,
  sources: {},
  layers: [{ id: 'background', type: 'background', paint: { 'background-color': '#f5f5f5' } }],
}

const server = createServer(async (req, res) => {
  const url = new URL(req.url ?? '/', ORIGIN)
  res.setHeader('Access-Control-Allow-Origin', String(req.headers.origin ?? '*'))
  res.setHeader('Vary', 'Origin')
  try {
    if (req.method === 'OPTIONS')
      return send(res, 204, undefined, isPartPath(url.pathname) ? PART_CORS : {})
    if (url.pathname === '/__mock/health') return send(res, 200, { ok: true })

    if (url.pathname === '/__mock/reset' && req.method === 'POST') {
      seed()
      resetOidc()
      resetApi()
      resetChanges()
      resetRecognition()
      resetDiscover()
      resetUploads()
      resetShares()
      resetZip()
      resetWs()
      return send(res, 200, { ok: true })
    }
    if (url.pathname === '/__mock/config' && req.method === 'POST') {
      const b = JSON.parse((await readBody(req)).toString('utf8') || '{}')
      if (typeof b.accessTtlSec === 'number') control.accessTtlSec = b.accessTtlSec
      if (typeof b.loginUser === 'string') control.loginUser = b.loginUser
      if ('partnerBattery' in b) wsControl.partnerBattery = b.partnerBattery
      return send(res, 200, control)
    }
    // 다음에 올리는 영수증의 인식 결과와 걸리는 시간을 정한다(receipts.ts의 Outcome)
    if (url.pathname === '/__mock/receipts' && req.method === 'POST') {
      const b = JSON.parse((await readBody(req)).toString('utf8') || '{}')
      if (Array.isArray(b.next)) recognition.next = b.next
      if (typeof b.delayMs === 'number') recognition.delayMs = b.delayMs
      return send(res, 200, recognition)
    }
    // 추천의 상태를 정한다: Google 한도 초과, 빈 결과, 지역별 강설량(places.ts의 DiscoverControl)
    if (url.pathname === '/__mock/discover' && req.method === 'POST') {
      const problem = setDiscover(JSON.parse((await readBody(req)).toString('utf8') || '{}'))
      return problem ? send(res, 400, { error: problem }) : send(res, 200, discoverControl)
    }
    // 사진을 여러 장 만든다(media-seed.ts). 본문을 비우면 5,000장이다
    if (url.pathname === '/__mock/media-seed' && req.method === 'POST') {
      const made = seedMedia(await readJson(req))
      return typeof made === 'string' ? send(res, 400, { error: made }) : send(res, 200, made)
    }
    // 조각 실패, 403, 지연, 요청 거절(uploads.ts의 UploadControl)
    if (url.pathname === '/__mock/uploads') {
      const problem = req.method === 'POST' ? setUploads(await readJson(req)) : null
      return problem ? send(res, 400, { error: problem }) : send(res, 200, uploadControl)
    }
    // 공유 링크를 만료시킨다. `urls: true`이면 링크는 두고 이미 받은 사진 주소만 403으로 만든다
    if (url.pathname === '/__mock/share-expire' && req.method === 'POST') {
      const b = await readJson(req)
      if (b.urls) shareControl.generation++
      return send(res, 200, { expired: b.urls ? 0 : expireShares(b.id) })
    }
    // 로그인 없는 경로가 429를 돌려주기 전까지 받을 요청 수. null이면 제한을 없앤다
    if (url.pathname === '/__mock/share-limit' && req.method === 'POST') {
      const { remaining } = await readJson(req)
      if (remaining !== null && !(Number.isInteger(remaining) && remaining >= 0))
        return send(res, 400, { error: 'remaining은 0 이상의 정수나 null입니다.' })
      shareControl.remaining = remaining
      return send(res, 200, shareControl)
    }
    // 서버 zip을 나누는 크기와 주소의 만료
    if (url.pathname === '/__mock/downloads' && req.method === 'POST') {
      const b = await readJson(req)
      if (b.maxBytes !== undefined && !(Number.isInteger(b.maxBytes) && b.maxBytes > 0))
        return send(res, 400, { error: 'maxBytes는 1 이상의 정수입니다.' })
      if (b.maxBytes) zipControl.maxBytes = b.maxBytes
      return send(res, 200, { ...zipControl, expired: b.expire ? expireArchives() : 0 })
    }
    if (url.pathname === '/__mock/stats') {
      return send(res, 200, {
        oidc: oidcStats,
        api: apiStats,
        ws: wsStats,
        visitBatches: apiStats.visitBatches,
        uploads: store.uploadLog,
        parts: [...store.partLog.values()],
        aborted: store.abortedUploads,
        downloads: store.downloadLog,
        imageCache: imageCacheSize(),
        pushDevices: [...store.pushDevices.values()],
        retriedJobs: store.retriedJobs,
        counts: { trips: store.trips.size, cards: store.cards.size, media: store.media.size },
      })
    }
    if (url.pathname === '/__mock/ids') {
      return send(res, 200, {
        trips: [...store.trips.values()].map((t) => ({
          id: t.id,
          title: t.title,
          status: t.status,
          countries: t.countries,
          timezone: t.timezone,
        })),
        vapidPublicKey: VAPID_PUBLIC_KEY,
        /** 여정별 하이라이트의 캡션(서버가 정한 순서) */
        highlights: Object.fromEntries(
          [...store.highlights].map(([trip, ids]) => [
            trip,
            ids.map((id) => store.media.get(id)?.item.ai_caption ?? ''),
          ]),
        ),
        /** 저장한 장소만 넣는다 */
        places: [...store.places.values()]
          .filter((p) => p._in_use)
          .map((p) => ({ id: p.id, name: p.name.original, source: p.source, area: p.area_code })),
        visits: [...store.visits.values()].map((v) => ({
          id: v.id,
          place_id: v.place_id,
          state: v.state,
          source: v.source,
          version: v.version,
        })),
        cards: [...store.cards.values()].map((c) => ({
          id: c.id,
          trip_id: c.trip_id,
          title: c.title,
          category: c.category,
          version: c.version,
        })),
      })
    }
    if (url.pathname === '/__mock/partner-edit' && req.method === 'POST') {
      const b = JSON.parse((await readBody(req)).toString('utf8'))
      const c = store.cards.get(b.cardId)
      if (!c) return send(res, 404, { ok: false })
      c.title = b.title
      c.version += 1
      c.updated_by = 'kkogu'
      c.updated_at = nowIso()
      recordChange('plan_card', c.id)
      cardChanged(c.trip_id, 'updated', c, 'kkogu')
      return send(res, 200, c)
    }
    if (url.pathname === '/__mock/bump-version' && req.method === 'POST') {
      const b = JSON.parse((await readBody(req)).toString('utf8'))
      const c = store.cards.get(b.cardId)
      if (!c) return send(res, 404, { ok: false })
      c.version += 1
      return send(res, 200, { version: c.version })
    }

    // 모든 동기화 커서를 만료시킨다. 다음 /sync/changes는 410 CURSOR_EXPIRED이다
    if (url.pathname === '/__mock/sync-expire' && req.method === 'POST')
      return send(res, 200, { seq: expireCursors() })

    if (url.pathname === '/__mock/ws-close' && req.method === 'POST') {
      const b = JSON.parse((await readBody(req)).toString('utf8') || '{}')
      return send(res, 200, { closed: closeAllSockets(Number(b.code ?? 1011)) })
    }

    if (url.pathname === '/style.json') return send(res, 200, STYLE)

    if (url.pathname.startsWith('/files/')) return sendFile(req, res, url)

    if (await handlePart(req, res, url)) return

    // R2 직접 PUT 흉내: presign이 돌려준 주소로 본문을 받고 SHA-256을 대조한다
    const posterUp = /^\/__upload\/([^/]+)\/poster$/.exec(url.pathname)
    if (posterUp && req.method === 'PUT') {
      const p = store.pending.get(posterUp[1]!)
      const body = await readBody(req)
      if (!p?.poster) return send(res, 404, { error: 'unknown poster upload' })
      const dims = imageSize(body)
      const ok =
        body.length === p.poster.size &&
        String(req.headers['content-type'] ?? '') === p.poster.mime &&
        body.length <= 2 * 1024 * 1024 &&
        !!dims &&
        Math.max(dims.w, dims.h) <= 1600
      store.uploadLog.push({
        mediaId: p.mediaId,
        kind: 'poster',
        sha256Matches: ok,
        size: body.length,
        mime: String(req.headers['content-type'] ?? ''),
        width: dims?.w,
        height: dims?.h,
      })
      if (!ok) return send(res, 400, { error: 'poster size, type or dimensions mismatch' })
      p.poster.bytes = body
      return send(res, 200, undefined, { ETag: `"${sha256Hex(body).slice(0, 16)}"` })
    }

    const up = /^\/__upload\/([^/]+)$/.exec(url.pathname)
    if (up && req.method === 'PUT') {
      const p = store.pending.get(up[1]!)
      const body = await readBody(req)
      if (!p) return send(res, 404, { error: 'unknown upload' })
      const ok =
        createHash('sha256').update(body).digest('hex') === p.sha256 &&
        body.length === p.size &&
        String(req.headers['content-type'] ?? '') === p.mime
      store.uploadLog.push({
        mediaId: p.mediaId,
        kind: 'media',
        sha256Matches: ok,
        size: body.length,
      })
      if (!ok) return send(res, 400, { error: 'checksum or size mismatch' })
      p.bytes = body
      return send(res, 200, undefined, { ETag: `"${sha256Hex(body).slice(0, 16)}"` })
    }

    // 영수증의 서명 주소. 쪽마다 따로 받는다
    const receiptUp = /^\/__upload-receipt\/([^/]+)\/(\d+)$/.exec(url.pathname)
    if (receiptUp && req.method === 'PUT') {
      const files = store.receiptFiles.get(receiptUp[1]!)
      const f = files?.find((x) => x.page === Number(receiptUp[2]))
      const body = await readBody(req)
      if (!f) return send(res, 404, { error: 'unknown receipt upload' })
      const ok =
        sha256Hex(body) === f.sha256_hex &&
        body.length === f.byte_size &&
        String(req.headers['content-type'] ?? '') === f.mime_type
      if (!ok) return send(res, 400, { error: 'checksum, size or type mismatch' })
      f.bytes = body
      const dims = imageSize(body)
      f.width_px ??= dims?.w
      f.height_px ??= dims?.h
      return send(res, 200, undefined, { ETag: `"${f.sha256_hex.slice(0, 16)}"` })
    }

    if (await handleOidc(req, res, url, ORIGIN)) return
    if (await handleApi(spec, req, res, url, ORIGIN)) return
    if (url.pathname === '/healthz')
      return send(res, 200, Buffer.from('ok\n'), { 'Content-Type': 'text/plain' })
    send(res, 404, { error: { code: 'NOT_FOUND', message: `${url.pathname}`, traceId: '-' } })
  } catch (e) {
    console.error('[mock] unhandled', e)
    res.writeHead(500, { ...CORS, 'Content-Type': 'application/json' })
    res.end(JSON.stringify({ error: { code: 'INTERNAL', message: String(e), traceId: '-' } }))
  }
})

// 기본값 5초이면 시험이 다시 쓰려는 연결을 서버가 먼저 닫아 ECONNRESET이 날 수 있다. 시험 한 건의 제한 시간보다 길게 둔다
server.keepAliveTimeout = 600_000
attachWebSocket(server, spec)
server.listen(PORT, () =>
  console.log(`[mock] Journey mock server on ${ORIGIN} (spec: ${SPEC_PATH})`),
)
