import { api, unwrap } from '@/api/client'
import type { MediaItem } from '@/api/types'
import { sha256Hex } from '@/lib/sha256'
import { makePoster, PosterError, type Poster } from './poster'

export type UploadStage = 'hash' | 'poster' | 'presign' | 'put' | 'confirm'

export interface UploadOutcome {
  media: MediaItem
  /** 같은 여정에 같은 SHA-256 파일이 이미 있어 재업로드하지 않았다 */
  duplicate: boolean
}

export function mediaTypeOf(file: File): 'photo' | 'video' {
  return file.type.startsWith('video/') ? 'video' : 'photo'
}

/** 올리기 실패. `reason`은 `upload`의 문구 키이다 */
export class UploadError extends Error {
  readonly reason: 'networkError' | 'storageError' | 'serverError'

  constructor(reason: UploadError['reason']) {
    super(reason)
    this.name = 'UploadError'
    this.reason = reason
  }
}

async function putObject(
  upload: { upload_url: string; headers: Record<string, string> },
  body: Blob,
): Promise<void> {
  let put: Response
  try {
    put = await fetch(upload.upload_url, { method: 'PUT', headers: upload.headers, body })
  } catch {
    throw new UploadError('networkError')
  }
  if (!put.ok) throw new UploadError('storageError')
}

/**
 * 설계서 6.6 즉시 업로드: SHA-256 계산 → presign → R2 Presigned PUT 직접 업로드 → confirm.
 * 동영상은 첫 프레임 포스터를 먼저 만들어 presign 요청의 `poster`로 알리고, 포스터를 올린 뒤
 * confirm에 `poster_object_key`를 보낸다. 이 브라우저가 포스터를 만들지 못하는 동영상은 막지 않고
 * `poster` 없이 presign·confirm 한다(썸네일이 없는 동영상으로 저장된다). R2로 가는 PUT에는 Authorization 헤더를 붙이지 않는다(서명 URL이 인증을 대신한다).
 */
export async function uploadMediaFile(
  tripId: string,
  file: File,
  onStage?: (s: UploadStage) => void,
): Promise<UploadOutcome> {
  onStage?.('hash')
  const sha256_hex = await sha256Hex(file)
  const media_type = mediaTypeOf(file)
  const mime_type = file.type || 'application/octet-stream'

  let poster: Poster | null = null
  if (media_type === 'video') {
    onStage?.('poster')
    try {
      poster = await makePoster(file)
    } catch (e) {
      if (!(e instanceof PosterError)) throw e
      poster = null
    }
  }

  onStage?.('presign')
  const presigned = await unwrap(
    api.POST('/api/v1/trips/{tripId}/media:presign', {
      params: { path: { tripId } },
      body: {
        media_type,
        sha256_hex,
        mime_type,
        byte_size: file.size,
        ...(poster ? { poster: { mime_type: poster.mime, byte_size: poster.blob.size } } : {}),
      },
    }),
  )
  if ('media' in presigned) return { media: presigned.media, duplicate: true }

  const { upload } = presigned
  onStage?.('put')
  if (poster) {
    if (!upload.poster_upload) throw new UploadError('serverError')
    await putObject(upload.poster_upload, poster.blob)
  }
  await putObject(upload, file)

  onStage?.('confirm')
  const media = await unwrap(
    api.POST('/api/v1/trips/{tripId}/media:confirm', {
      params: { path: { tripId } },
      body: {
        media_id: upload.media_id,
        object_key: upload.object_key,
        media_type,
        sha256_hex,
        mime_type,
        byte_size: file.size,
        ...(poster && upload.poster_upload
          ? { poster_object_key: upload.poster_upload.object_key }
          : {}),
      },
    }),
  )
  return { media, duplicate: false }
}
