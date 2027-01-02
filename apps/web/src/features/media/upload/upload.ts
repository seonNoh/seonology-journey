import { ApiError } from '@/api/client'
import type { CompletedPart, MediaItem, MediaUpload } from '@/api/types'
import { abortUpload, completeUpload, createUpload, getUpload } from '@/api/uploads'
import { uuid7 } from '@/api/uuid7'
import { sha256Hex } from '@/lib/sha256'
import { UploadError } from './errors'
import { isVideo } from './fileType'
import { hashFile } from './hash'
import { makePoster, PosterError, type Poster } from './poster'
import { findRecord, removeRecord, saveRecord, type UploadRecord } from './records'
import { retrying } from './retry'
import { LostUploadError, putParts, putWhole } from './transfer'

export type UploadStage = 'hash' | 'presign' | 'poster' | 'put' | 'confirm'

/** 올리는 파일 하나. 멈추거나 실패한 뒤에도 남겨 두고 이어서 쓴다 */
export interface UploadJob {
  file: File
  mime: string
  tripId: string
  sha256?: string
  record?: UploadRecord
  /** 이 브라우저가 만들지 못하면 null이다 */
  poster?: Poster | null
  posterSent?: boolean
}

export interface UploadHooks {
  onStage: (stage: UploadStage) => void
  /** `hash`에서는 읽은 양, `put`에서는 보낸 양 */
  onProgress: (bytes: number) => void
  /** 같은 파일을 이 화면에서 이미 올리고 있으면 false */
  claim: (sha256: string) => boolean
  signal: AbortSignal
}

/** 같은 여행에 같은 파일이 있으면 전송하지 않는다. 이때 서버는 휴지통의 사진을 되살린다 */
export type UploadOutcome = { media: MediaItem } | { existingId: string | null }

/** 저장소에서 업로드가 사라졌을 때 처음부터 다시 하는 횟수 */
const MAX_RESTARTS = 2

const isStatus = (e: unknown, ...statuses: number[]) =>
  e instanceof ApiError && statuses.includes(e.status)

function newRecord({ file, tripId, sha256 }: UploadJob): UploadRecord {
  const { name, size, lastModified } = file
  const ids = { id: uuid7(), media_id: uuid7(), createdAt: Date.now() }
  return { ...ids, tripId, name, size, lastModified, sha256: sha256! }
}

async function updateRecord(job: UploadJob, patch: Partial<UploadRecord>): Promise<void> {
  job.record = { ...job.record!, ...patch }
  await saveRecord(job.record)
}

async function forget(job: UploadJob): Promise<void> {
  const { record } = job
  job.record = undefined
  if (record) await removeRecord(record.id)
}

/** 이 번호로 올리던 상태. 서버에 없거나 취소되었으면 undefined */
async function current(id: string, signal: AbortSignal): Promise<MediaUpload | undefined> {
  try {
    const upload = await retrying(() => getUpload(id, signal), signal)
    return upload.status === 'aborted' ? undefined : upload
  } catch (e) {
    if (isStatus(e, 404)) return undefined
    throw e
  }
}

/** 기록이 있으면 이어 가고, 없으면 기록을 먼저 남긴 뒤 시작한다 */
async function open(job: UploadJob, restart: boolean, signal: AbortSignal): Promise<MediaUpload> {
  if (!job.record) await updateRecord(job, newRecord(job))
  else if (!restart) {
    const upload = await current(job.record.id, signal)
    if (upload) return upload
  }
  const create = () =>
    createUpload(
      {
        id: job.record!.id,
        media_id: job.record!.media_id,
        role: 'original',
        trip_id: job.tripId,
        mime_type: job.mime,
        byte_size: job.file.size,
        sha256_hex: job.sha256!,
        original_name: job.file.name,
      },
      signal,
    )
  try {
    return await retrying(create, signal)
  } catch (e) {
    if (!isStatus(e, 409)) throw e
    // 다른 계정의 기록처럼 쓸 수 없는 번호이면 새 번호로 시작한다
    await forget(job)
    await updateRecord(job, newRecord(job))
    return retrying(create, signal)
  }
}

/**
 * 서버에는 ffmpeg가 없어 브라우저가 첫 프레임을 함께 보낸다. 만들지 못하거나 서버가 거절하면 없이 올린다.
 * 완료는 원본 뒤에 한다. 먼저 완료하면 원본을 취소해도 재생할 수 없는 동영상이 남는다.
 */
async function sendPoster(job: UploadJob, { onStage, signal }: UploadHooks): Promise<void> {
  if (job.posterSent || !isVideo(job.mime)) return
  onStage('poster')
  if (job.poster === undefined)
    job.poster = await makePoster(job.file).catch((e: unknown) => {
      if (e instanceof PosterError) return null
      throw e
    })
  signal.throwIfAborted()
  const { poster } = job
  if (!poster) return
  // 새로고침하기 전에 보내던 포스터이다. 남겨 두면 같은 사진의 포스터를 새로 시작할 수 없다
  if (job.record!.posterId) await abortUpload(job.record!.posterId).catch(() => {})
  const id = uuid7()
  await updateRecord(job, { posterId: id })
  const sha256_hex = await sha256Hex(poster.blob)
  try {
    const upload = await retrying(
      () =>
        createUpload(
          {
            id,
            media_id: job.record!.media_id,
            role: 'poster',
            trip_id: job.tripId,
            mime_type: poster.mime,
            byte_size: poster.blob.size,
            sha256_hex,
            width_px: poster.width,
            height_px: poster.height,
          },
          signal,
        ),
      signal,
    )
    if (upload.existing_media_id) await updateRecord(job, { posterId: undefined })
    else await putWhole(upload, poster.blob, () => {}, signal)
    job.posterSent = true
  } catch (e) {
    signal.throwIfAborted()
    const refused =
      e instanceof LostUploadError ||
      (e instanceof UploadError && e.reason === 'storage') ||
      isStatus(e, 400, 404, 409)
    if (!refused) throw e
    job.poster = null
  }
}

/** 조각을 합치고 사진의 정보를 받는다 */
async function complete(
  job: UploadJob,
  etags: Map<number, string>,
  signal: AbortSignal,
): Promise<MediaItem> {
  const { id } = job.record!
  // 서버는 저장소의 조각 목록으로 합치고 ETag는 대조만 한다. 읽지 못한 값을 보내면 다른 조각으로 본다
  const parts: CompletedPart[] = [...etags]
    .filter(([, etag]) => etag)
    .sort(([a], [b]) => a - b)
    .map(([number, etag]) => ({ number, etag }))
  try {
    const send = () => completeUpload(id, parts.length > 0 ? parts : undefined, signal)
    return (await retrying(send, signal, true)).media
  } catch (e) {
    if (isStatus(e, 404)) throw new LostUploadError()
    if (!isStatus(e, 400)) throw e
    // 내용이 형식과 다르면 서버가 업로드를 끝낸다. 그 밖의 400은 모자란 조각을 다시 보낸다
    if (await current(id, signal)) throw new LostUploadError()
    await forget(job)
    throw new UploadError('type')
  }
}

async function attempt(
  job: UploadJob,
  restart: boolean,
  hooks: UploadHooks,
): Promise<UploadOutcome> {
  const { onStage, onProgress, signal } = hooks
  onStage('presign')
  const upload = await open(job, restart, signal)
  if (upload.existing_media_id) {
    await forget(job)
    return { existingId: upload.existing_media_id }
  }
  // 처리에 실패했던 같은 사진이 있으면 서버가 그 사진의 번호로 바꾼다
  if (upload.media_id !== job.record!.media_id)
    await updateRecord(job, { media_id: upload.media_id })

  // 원본만 완료하고 화면을 닫았던 동영상도 포스터를 다시 보낸다
  await sendPoster(job, hooks)
  let etags = new Map<number, string>()
  if (upload.status === 'open') {
    onStage('put')
    if (upload.part_size) etags = await putParts(upload, job.file, onProgress, signal)
    else await putWhole(upload, job.file, onProgress, signal)
  }
  onStage('confirm')
  const media = await complete(job, etags, signal)
  const { posterId } = job.record!
  // 포스터가 없어도 동영상은 볼 수 있다
  if (posterId && job.posterSent)
    await retrying(() => completeUpload(posterId, undefined, signal), signal).catch(() => {})
  await forget(job)
  return { media }
}

/**
 * 파일 하나를 올린다. SHA-256 계산, 시작, 포스터, 조각 전송, 완료의 순서이다.
 * 멈추거나 실패한 `job`으로 다시 부르면 남은 일만 한다.
 */
export async function uploadFile(job: UploadJob, hooks: UploadHooks): Promise<UploadOutcome> {
  const { signal } = hooks
  if (!job.sha256) {
    hooks.onStage('hash')
    job.sha256 = await hashFile(job.file, hooks.onProgress, signal)
  }
  if (!hooks.claim(job.sha256)) return { existingId: null }
  const { name, size, lastModified } = job.file
  job.record ??= await findRecord({
    tripId: job.tripId,
    sha256: job.sha256,
    name,
    size,
    lastModified,
  })
  for (let restarts = 0; ; restarts++) {
    signal.throwIfAborted()
    try {
      return await attempt(job, restarts > 0, hooks)
    } catch (e) {
      // 주소를 서명받을 때의 404도 저장소에 업로드가 없다는 뜻이다
      if (!(e instanceof LostUploadError) && !isStatus(e, 404)) throw e
      if (restarts === MAX_RESTARTS) throw new UploadError('storage')
    }
  }
}

/** 올리던 파일을 서버와 저장소에서 지운다. 지우지 못해도 서버가 3일 뒤에 정리한다 */
export async function discardUpload(job: UploadJob): Promise<void> {
  const { record } = job
  if (!record) return
  await forget(job)
  const signal = new AbortController().signal
  await Promise.allSettled(
    [record.id, record.posterId].map((id) => id && retrying(() => abortUpload(id), signal)),
  )
}
