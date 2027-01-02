import { api, unwrap } from './client'
import type { DownloadCreateRequest } from './types'

/**
 * 서버가 만드는 원본 zip의 주소를 받는다. 2GB마다 파일이 하나이고, 주소는 로그인 없이 1시간 동안 받을 수 있다.
 * `trip_id`, `album_id`, `media_ids` 가운데 하나만 보낸다. 브라우저에서 zip을 만들 때는 `fetchMediaDetail`로 원본 주소를 받는다.
 */
export const createDownload = (body: DownloadCreateRequest, signal?: AbortSignal) =>
  unwrap(api.POST('/api/v1/downloads', { body, signal }))
