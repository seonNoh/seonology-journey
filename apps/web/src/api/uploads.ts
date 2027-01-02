import { api, unwrap } from './client'
import type { CompletedPart, MediaUploadCreateRequest } from './types'

/**
 * 조각 업로드의 요청. 순서와 이어 올리기는 `features/media/upload`가 맡는다.
 * 파일은 `target`이나 조각의 주소로 R2에 바로 보낸다. 그 요청에는 Authorization 헤더를 붙이지 않는다(서명 URL이 인증을 대신한다).
 */

export const MAX_PHOTO_BYTES = 200 * 1024 ** 2
export const MAX_VIDEO_BYTES = 4 * 1024 ** 3
/** 조각 주소를 한 번에 받는 수. 주소는 1시간 동안 유효하다 */
export const SIGN_BATCH = 20

const at = (id: string) => ({ path: { id } })

/**
 * 업로드를 시작한다. 같은 `id`로 다시 부르면 이어지고, 내용이 다르면 409 `CONFLICT`이다.
 * `existing_media_id`가 있으면 같은 사진이 이미 있다. `target`이 있으면 한 번에 보내고, 없으면 `part_size`씩 나눠 보낸다.
 */
export const createUpload = (body: MediaUploadCreateRequest, signal?: AbortSignal) =>
  unwrap(api.POST('/api/v1/uploads', { body, signal }))

/** `uploaded_parts`는 R2에 올라간 조각이다 */
export const getUpload = (id: string, signal?: AbortSignal) =>
  unwrap(api.GET('/api/v1/uploads/{id}', { params: at(id), signal }))

export const signParts = async (id: string, numbers: number[], signal?: AbortSignal) =>
  (
    await unwrap(
      api.POST('/api/v1/uploads/{id}/parts:sign', { params: at(id), body: { numbers }, signal }),
    )
  ).parts

/** 조각을 합치고 사진의 상세를 돌려준다. 한 번에 보낸 파일은 `parts`를 생략한다 */
export const completeUpload = (id: string, parts?: CompletedPart[], signal?: AbortSignal) =>
  unwrap(
    api.POST('/api/v1/uploads/{id}/complete', {
      params: at(id),
      body: parts ? { parts } : {},
      signal,
    }),
  )

/** 취소한다. 이미 완료한 업로드는 404이다 */
export const abortUpload = (id: string) =>
  unwrap(api.DELETE('/api/v1/uploads/{id}', { params: at(id) }))
