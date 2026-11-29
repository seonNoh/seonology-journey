import { api, ApiError, unwrap } from '@/api/client'
import type { MediaItem } from '@/api/types'
import { sha256Hex } from '@/lib/sha256'

export type UploadStage = 'hash' | 'presign' | 'put' | 'confirm'

export interface UploadOutcome {
  media: MediaItem
  /** 같은 여정에 같은 SHA-256 파일이 이미 있어 재업로드하지 않았다 */
  duplicate: boolean
}

export function mediaTypeOf(file: File): 'photo' | 'video' {
  return file.type.startsWith('video/') ? 'video' : 'photo'
}

/**
 * 설계서 6.6 즉시 업로드: SHA-256 계산 → presign → R2 Presigned PUT 직접 업로드 → confirm.
 * R2로 가는 PUT에는 Authorization 헤더를 붙이지 않는다(서명 URL이 인증을 대신한다).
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

  onStage?.('presign')
  const presigned = await unwrap(
    api.POST('/api/v1/trips/{tripId}/media:presign', {
      params: { path: { tripId } },
      body: { media_type, sha256_hex, mime_type, byte_size: file.size },
    }),
  )
  if ('media' in presigned) return { media: presigned.media, duplicate: true }

  const { upload } = presigned
  onStage?.('put')
  let put: Response
  try {
    put = await fetch(upload.upload_url, { method: 'PUT', headers: upload.headers, body: file })
  } catch (e) {
    throw new ApiError(0, 'NETWORK', e instanceof Error ? e.message : 'upload failed')
  }
  if (!put.ok) throw new ApiError(put.status, 'PROVIDER_UNAVAILABLE', `storage PUT ${put.status}`)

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
      },
    }),
  )
  return { media, duplicate: false }
}
