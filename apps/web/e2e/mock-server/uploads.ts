import { createHash } from 'node:crypto'
import type { IncomingMessage, ServerResponse } from 'node:http'
import { setTimeout as sleep } from 'node:timers/promises'
import { bad, HttpError, notFound, trip } from './http'
import { imageSize } from './image'
import { detailOut, restoreMedia, touchMedia } from './media'
import {
  dayIdFor,
  putPhoto,
  refreshVariants,
  store,
  type MediaRecord,
  type PartLogEntry,
  type Rec,
  type Upload,
} from './store'
import { readBody, send } from './util'
import { completeAi } from './ws'
import { isPhotoType, isVideoType } from './zip'

/** `/uploads`의 상태와 조각 저장소(R2). 경로는 `routes/uploads.ts`에 있다 */

const MIB = 1024 ** 2
const PART_SIZE = 8 * MIB
const MAX_PHOTO = 200 * MIB
const MAX_VIDEO = 4096 * MIB
const MAX_POSTER = 2 * MIB
const MAX_SIGN = 100
const HOUR = 3600_000
const PART_PATH = /^\/__mock\/upload-part\/([^/]+)\/(\d+)$/

// ───────── 시험 제어 ─────────
const OPS = ['create', 'get', 'sign', 'complete', 'abort'] as const
type Op = (typeof OPS)[number]

interface UploadControl {
  /** 조각마다 응답을 늦추는 시간 */
  delayMs: number
  /** 완료한 뒤 썸네일이 생길 때까지의 시간. 설명과 태그는 1.5초 뒤에 나온다 */
  processMs: number
  /** `number`번 조각을 `times`번 실패시킨다. `status`가 0이면 연결을 끊는다 */
  failPart: { number: number; status: number; times: number } | null
  /** 이 번호의 조각을 받는 순간 그때까지 서명한 주소를 모두 만료시킨다. 한 번만 적용한다 */
  expireAtPart: number | null
  /** 다음 요청 `times`건을 이 상태로 거절한다 */
  reject: { op: Op; status: 409 | 429 | 503; times: number } | null
}
const defaults = (): UploadControl => ({
  delayMs: 0,
  processMs: 300,
  failPart: null,
  expireAtPart: null,
  reject: null,
})
export let uploadControl = defaults()
/** 서명한 주소에 넣는 세대. 올리면 앞서 서명한 주소가 403이 된다 */
let generation = 1

export function resetUploads(): void {
  uploadControl = defaults()
  generation = 1
}

const isCount = (v: unknown, min: number): v is number => Number.isInteger(v) && Number(v) >= min

/** 잘못된 값이면 사유를 돌려준다. `expire: true`는 지금까지 서명한 주소를 바로 만료시킨다 */
export function setUploads(b: Rec): string | null {
  const next = { ...uploadControl }
  let expire = false
  for (const [k, v] of Object.entries(b)) {
    if ((k === 'delayMs' || k === 'processMs') && isCount(v, 0)) next[k] = v
    else if (k === 'expire' && v === true) expire = true
    else if (k === 'expireAtPart' && (v === null || isCount(v, 1))) next.expireAtPart = v
    else if (k === 'failPart' && v === null) next.failPart = null
    else if (k === 'failPart' && isCount(v?.number, 1)) {
      const { number, status = 500, times = 1 } = v
      if (!isCount(times, 1) || !(status === 0 || (isCount(status, 400) && status < 600)))
        return 'failPart의 status는 0 또는 400~599, times는 1 이상이어야 합니다.'
      next.failPart = { number, status, times }
    } else if (k === 'reject' && v === null) next.reject = null
    else if (k === 'reject' && OPS.includes(v?.op) && [409, 429, 503].includes(v.status)) {
      const { op, status, times = 1 } = v
      if (!isCount(times, 1)) return 'reject.times는 1 이상이어야 합니다.'
      if (status === 409 && op !== 'create' && op !== 'complete')
        return '409는 create와 complete에만 있습니다.'
      next.reject = { op, status, times }
    } else return `알 수 없는 값: ${k}`
  }
  if (expire) generation++
  uploadControl = next
  return null
}

const REJECTIONS = {
  409: ['CONFLICT', '다른 요청이 처리하고 있습니다.'],
  429: ['RATE_LIMITED', '요청이 너무 많습니다.'],
  503: ['PROVIDER_UNAVAILABLE', '저장소에 연결할 수 없습니다.'],
} as const

export function rejectIfAsked(op: Op): void {
  const r = uploadControl.reject
  if (r?.op !== op) return
  uploadControl.reject = r.times > 1 ? { ...r, times: r.times - 1 } : null
  const [code, message] = REJECTIONS[r.status]
  throw new HttpError(r.status, code, message)
}

// ───────── 업로드 ─────────
const partBytes = (u: Upload, n: number): number =>
  u.part_size && n < u.part_count ? u.part_size : u.byte_size - (u.part_size ?? 0) * (n - 1)

const target = (u: Upload, n: number): Rec => ({
  url: `${store.origin}/__mock/upload-part/${u.id}/${n}?g=${generation}`,
  method: 'PUT',
  headers: u.part_size ? {} : { 'Content-Type': u.mime_type },
  expires_at: new Date(Date.now() + HOUR).toISOString(),
})

export const uploadOut = (u: Upload): Rec => ({
  id: u.id,
  media_id: u.media_id,
  role: u.role,
  status: u.status,
  part_size: u.part_size,
  part_count: u.part_count,
  // 주소 하나로 보내는 파일은 R2의 조각 목록이 없다
  uploaded_parts: u.part_size
    ? [...u.parts]
        .sort(([a], [b]) => a - b)
        .map(([number, p]) => ({ number, etag: p.etag, byte_size: p.bytes.length }))
    : [],
  target: u.status === 'open' && !u.part_size ? target(u, 1) : null,
  existing_media_id: null,
  expires_at: u.expires_at,
})

/** 만든 사람만 볼 수 있다 */
export function findUpload(id: string, user: string): Upload {
  const u = store.uploads.get(id)
  if (!u || u.created_by !== user) throw notFound('업로드')
  return u
}

function checkFile(b: Rec): void {
  const photo = isPhotoType(b.mime_type)
  const video = isVideoType(b.mime_type)
  const limit = b.role === 'poster' ? MAX_POSTER : photo ? MAX_PHOTO : MAX_VIDEO
  const allowed =
    b.role === 'original'
      ? photo || video
      : b.role === 'poster'
        ? ['image/jpeg', 'image/webp'].includes(b.mime_type)
        : video
  if (!allowed) throw bad(`받지 않는 형식입니다: ${b.role} ${b.mime_type}`)
  if (b.byte_size < 1 || b.byte_size > limit) throw bad(`파일은 ${limit / MIB}MiB 이하여야 합니다.`)
  if (b.original_skipped && (b.role !== 'original' || !video))
    throw bad('original_skipped는 동영상 원본에만 씁니다.')
}

const IDENTITY = ['media_id', 'role', 'trip_id', 'mime_type', 'byte_size', 'sha256_hex'] as const

export function createUpload(body: Rec, user: string): Rec {
  const { id, media_id, role, mime_type, byte_size, original_skipped, ...rest } = body
  const { trip_id = null, sha256_hex: sha, ...info } = rest
  const skipped = !!original_skipped
  const sha256_hex = sha.toLowerCase()
  checkFile(body)
  if (trip_id) trip(trip_id)
  const wanted = { media_id, role, trip_id, mime_type, byte_size, sha256_hex }

  const old = store.uploads.get(id)
  if (old) {
    if (old.created_by !== user || IDENTITY.some((k) => old[k] !== wanted[k]))
      throw new HttpError(409, 'CONFLICT', '같은 번호로 다른 파일을 올리고 있습니다.')
    // 취소한 업로드와, 원본을 보관하지 않기로 했다가 다시 올리는 동영상은 새로 연다
    const reopen = old.status === 'aborted' || (old.skipped && !skipped)
    if (!reopen) return uploadOut(old)
  }

  const existing = role === 'original' ? sameFile(wanted, skipped) : sameRole(media_id, role)
  const multipart = byte_size > PART_SIZE && !skipped
  const u: Upload = {
    id,
    ...wanted,
    info,
    skipped,
    status: existing || skipped ? 'done' : 'open',
    part_size: multipart ? PART_SIZE : null,
    part_count:
      existing || skipped ? 0 : Math.ceil(byte_size / (multipart ? PART_SIZE : byte_size)),
    parts: new Map(),
    created_by: user,
    expires_at: new Date(Date.now() + 72 * HOUR).toISOString(),
  }
  // 중복이면 업로드를 남기지 않는다
  if (existing) return { ...uploadOut(u), part_size: null, existing_media_id: existing }
  const current = store.media.get(media_id)
  if (role === 'original') {
    const { original_state, processing_status, sha256_hex: stored } = current?.item ?? {}
    if (
      stored &&
      stored !== sha256_hex &&
      original_state === 'stored' &&
      processing_status !== 'failed'
    )
      throw new HttpError(409, 'CONFLICT', '같은 사진 번호에 다른 원본이 있습니다.')
  } else if (!current && !originalOf(media_id)) throw bad('원본 정보를 먼저 등록해야 합니다.')
  store.uploads.set(id, u)
  if (skipped && current && current.item.original_state !== 'stored') {
    current.item.original_state = 'skipped'
    touchMedia(current)
  }
  return uploadOut(u)
}

const originalOf = (mediaId: string): Upload | undefined =>
  [...store.uploads.values()].find(
    (u) => u.media_id === mediaId && u.role === 'original' && u.status !== 'aborted',
  )

/** 같은 여행에 같은 파일이 있으면 그 사진의 번호이다. 휴지통에 있으면 되살린다 */
function sameFile(
  w: { media_id: string; trip_id: string | null; sha256_hex: string },
  skip: boolean,
) {
  const same = ({ item: m }: MediaRecord) =>
    (m.trip_id ?? null) === w.trip_id &&
    m.sha256_hex === w.sha256_hex &&
    m.processing_status !== 'failed'
  const live = [...store.media.values()].find(same)
  if (live) {
    // 재생본이 먼저 올라온 동영상의 원본은 같은 사진 번호로 받는다
    const waiting = live.item.id === w.media_id && live.item.original_state !== 'stored' && !skip
    return waiting ? null : (live.item.id as string)
  }
  const trashed = [...store.mediaTrash.values()].find(same)
  if (!trashed) return null
  restoreMedia(trashed)
  return trashed.item.id as string
}

function sameRole(mediaId: string, role: Exclude<Upload['role'], 'original'>): string | null {
  const rec = store.media.get(mediaId)
  const has = role === 'poster' ? rec?.posterBytes : rec?.files?.[role]
  return has && !rec?.corrupt ? mediaId : null
}

export function signParts(u: Upload, numbers: number[]): Rec {
  if (u.status !== 'open') throw notFound('업로드')
  if (!u.part_size) throw bad('주소 하나로 보내는 파일입니다.')
  if (numbers.length < 1 || numbers.length > MAX_SIGN)
    throw bad(`조각은 한 번에 1~${MAX_SIGN}개까지 서명합니다.`)
  if (numbers.some((n) => n < 1 || n > u.part_count) || new Set(numbers).size < numbers.length)
    throw bad(`조각 번호는 1~${u.part_count}이며 되풀이할 수 없습니다.`)
  return { parts: numbers.map((number) => ({ number, target: target(u, number) })) }
}

export function abortUpload(u: Upload): void {
  if (u.status === 'done') throw notFound('업로드')
  u.status = 'aborted'
  u.parts.clear()
  store.abortedUploads.push(u.id)
}

const bare = (etag: string) => etag.replaceAll('"', '')

export function completeUpload(u: Upload, parts: Rec[], user: string): Rec {
  if (u.status === 'aborted') throw notFound('업로드')
  if (u.status === 'done') {
    const rec = store.media.get(u.media_id)
    if (!rec) throw notFound('사진')
    return detailOut(rec, user)
  }
  const numbers = Array.from({ length: u.part_count }, (_, i) => i + 1)
  const missing = numbers.filter((n) => !u.parts.has(n))
  if (missing.length) throw bad(`올라오지 않은 조각: ${missing.slice(0, 10).join(', ')}`)
  const wrong = parts.find((p) => bare(u.parts.get(p.number)?.etag ?? '') !== bare(p.etag))
  if (wrong) throw bad(`조각 ${wrong.number}의 ETag가 다릅니다.`)

  const hash = createHash('sha256')
  for (const n of numbers) hash.update(u.parts.get(n)!.bytes)
  const ok = hash.digest('hex') === u.sha256_hex
  const bytes = Buffer.concat(numbers.map((n) => u.parts.get(n)!.bytes))
  u.parts.clear()
  u.status = 'done'
  const size = u.mime_type.startsWith('image/') ? imageSize(bytes) : null
  store.uploadLog.push({
    mediaId: u.media_id,
    kind: u.role === 'original' ? 'media' : u.role,
    uploadId: u.id,
    sha256Matches: ok,
    size: bytes.length,
    mime: u.mime_type,
    width: size?.w,
    height: size?.h,
  })

  const rec = store.media.get(u.media_id) ?? registerMedia(originalOf(u.media_id) ?? u)
  attach(rec, u, bytes)
  // 서버처럼 SHA-256은 완료한 뒤의 작업이 대조한다. 다르면 processing_status가 failed로 바뀐다
  rec.corrupt = !ok
  rec.item.processing_status = 'pending'
  touchMedia(rec)
  setTimeout(() => processMedia(u.media_id), uploadControl.processMs)
  return detailOut(rec, user)
}

/** 원본 정보로 사진을 만든다. 재생본이 먼저 올라오면 원본은 `pending`이나 `skipped`이다 */
function registerMedia(u: Upload): MediaRecord {
  const { info } = u
  const { location, face_score, ...known } = info
  putPhoto(
    u.trip_id,
    u.media_id,
    {
      ...Object.fromEntries(Object.entries(known).filter(([, v]) => v !== null)),
      uploader_sub: `mock-sub-${u.created_by}`,
      media_type: isVideoType(u.mime_type) ? 'video' : 'photo',
      mime_type: u.mime_type,
      byte_size: u.byte_size,
      sha256_hex: u.sha256_hex,
      original_state: u.skipped ? 'skipped' : 'pending',
      original_url: undefined,
      thumb_sm_url: undefined,
      thumb_lg_url: undefined,
      ...(location ? { geom: location } : {}),
    },
    0,
  )
  const rec = store.media.get(u.media_id)!
  const m = rec.item
  m.original_name = info.original_name ?? undefined
  m.day_id = (u.trip_id && m.taken_on && dayIdFor(u.trip_id, m.taken_on)) || null
  rec.faceScore = face_score
  // 서버는 10초 간격으로 여섯 장면까지 임베딩한다
  if (m.media_type === 'video')
    rec.scenes = Array.from(
      { length: Math.min(6, Math.floor((m.duration_ms ?? 0) / 10_000) + 1) },
      (_, i) => ({ ms: i * 10_000, text: '' }),
    )
  return rec
}

function attach(rec: MediaRecord, u: Upload, bytes: Buffer): void {
  const m = rec.item
  const url = `/files/up-${u.media_id}`
  if (u.role === 'original') {
    const size = m.media_type === 'photo' ? imageSize(bytes) : null
    rec.bytes = bytes
    Object.assign(m, {
      original_state: 'stored',
      original_url: url,
      mime_type: u.mime_type,
      byte_size: u.byte_size,
      sha256_hex: u.sha256_hex,
      width_px: size?.w ?? m.width_px,
      height_px: size?.h ?? m.height_px,
    })
  } else if (u.role === 'poster') {
    rec.posterBytes = bytes
    rec.posterMime = u.mime_type
  } else {
    const file = { url: `${url}?s=${u.role}`, mime: u.mime_type, size: u.byte_size, bytes }
    rec.files = { ...rec.files, [u.role]: file }
  }
  refreshVariants(rec)
}

/** `media.process`: 대조와 썸네일. 동영상의 썸네일은 포스터가 있을 때만 생긴다 */
function processMedia(id: string): void {
  const rec = store.media.get(id)
  if (!rec) return
  const m = rec.item
  m.processing_status = rec.corrupt ? 'failed' : 'ready'
  if (!rec.corrupt && (m.media_type === 'photo' || rec.posterBytes)) {
    m.thumb_sm_url = `/files/up-${id}?s=sm`
    m.thumb_lg_url = `/files/up-${id}?s=lg`
    refreshVariants(rec)
  }
  touchMedia(rec)
  if (!rec.corrupt) setTimeout(() => completeAi(m.trip_id ?? '', id), 1500)
}

// ───────── 조각 저장소 ─────────
/** 운영 R2의 CORS가 허용하는 헤더. `Authorization`이 없으므로 토큰을 보내면 사전 요청에서 막힌다 */
export const PART_CORS = {
  'Access-Control-Allow-Methods': 'PUT,GET,HEAD',
  'Access-Control-Allow-Headers':
    'content-type,x-amz-checksum-sha256,x-amz-meta-sha256,x-amz-content-sha256',
  'Access-Control-Expose-Headers': 'ETag',
}
export const isPartPath = (path: string): boolean => PART_PATH.test(path)

function partLog(u: Upload, number: number): PartLogEntry {
  const key = `${u.id}:${number}`
  const entry = store.partLog.get(key) ?? {
    uploadId: u.id,
    mediaId: u.media_id,
    role: u.role,
    number,
    received: 0,
    rejected: 0,
  }
  store.partLog.set(key, entry)
  return entry
}

export async function handlePart(
  req: IncomingMessage,
  res: ServerResponse,
  url: URL,
): Promise<boolean> {
  const m = PART_PATH.exec(url.pathname)
  if (!m || req.method !== 'PUT') return false
  const number = Number(m[2])
  const body = await readBody(req)
  if (uploadControl.delayMs) await sleep(uploadControl.delayMs)
  const reply = (status: number, error?: string, headers = {}) => {
    send(res, status, error && { error }, { ...PART_CORS, ...headers })
    return true
  }
  const u = store.uploads.get(m[1]!)
  // 취소하면 R2에도 업로드가 없다. 늦게 도착한 조각은 404이다
  if (u?.status !== 'open' || number < 1 || number > u.part_count) return reply(404, 'NoSuchUpload')
  const log = partLog(u, number)
  const refuse = (status: number, error: string) => {
    log.rejected++
    return reply(status, error)
  }

  const fail = uploadControl.failPart
  if (fail?.number === number) {
    uploadControl.failPart = fail.times > 1 ? { ...fail, times: fail.times - 1 } : null
    if (fail.status) return refuse(fail.status, 'InjectedFailure')
    log.rejected++
    req.socket.destroy()
    return true
  }
  if (uploadControl.expireAtPart === number) {
    uploadControl.expireAtPart = null
    generation++
  }
  if (Number(url.searchParams.get('g')) !== generation) return refuse(403, 'ExpiredRequest')
  if (req.headers.authorization) return refuse(400, '서명 주소에 Authorization을 보낼 수 없습니다.')
  if (!u.part_size && String(req.headers['content-type'] ?? '') !== u.mime_type)
    return refuse(400, 'Content-Type이 서명한 값과 다릅니다.')
  if (body.length !== partBytes(u, number))
    return refuse(400, `조각 크기 ${body.length}, 필요한 크기 ${partBytes(u, number)}`)

  const etag = `"${createHash('md5').update(body).digest('hex')}"`
  u.parts.set(number, { etag, bytes: body })
  log.received++
  return reply(200, undefined, { ETag: etag })
}
