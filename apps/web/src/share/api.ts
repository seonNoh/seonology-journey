import createClient from 'openapi-fetch'
import type { components, paths } from '@/api/schema'

/**
 * 공유 화면의 조회. 로그인 코드가 섞이지 않도록 `api/client.ts`와 `lib/env.ts`를 가져오지 않는다.
 * 섞이면 `vite.share.config.ts`가 빌드를 실패시킨다.
 */
export type PublicShare = components['schemas']['PublicShare']
export type PublicShareItem = components['schemas']['PublicShareItem']
export type PublicShareDay = components['schemas']['PublicShareDay']

const api = createClient<paths>({
  baseUrl: (import.meta.env.VITE_API_BASE ?? 'https://journey-api.seonology.com').replace(
    /\/$/,
    '',
  ),
  credentials: 'omit',
  referrerPolicy: 'no-referrer',
  // 부를 때의 fetch를 쓴다. 정하지 않으면 이 파일을 받은 때의 fetch가 고정된다
  fetch: (request) => globalThis.fetch(request),
})

/** 없는 링크, 기간이 지난 링크, 중지한 링크는 모두 같은 404이다 */
export class ShareEndedError extends Error {}

/** 1분에 받을 수 있는 요청 수를 넘긴 429이다 */
export class ShareBusyError extends Error {}

/** `/s/{토큰}`의 토큰 */
export const shareToken = (pathname: string): string => pathname.split('/')[2] ?? ''

/** 사진 주소는 15분 뒤 만료되므로 이미지 오류가 나면 같은 쪽을 다시 읽는다 */
export async function fetchShare(
  token: string,
  cursor?: string,
  signal?: AbortSignal,
): Promise<PublicShare> {
  const { data, response } = await api.GET('/api/v1/public/shares/{token}', {
    params: { path: { token }, query: { cursor, limit: 100 } },
    signal,
  })
  if (data) return data
  if (response.status === 404 || response.status === 400) throw new ShareEndedError()
  if (response.status === 429) throw new ShareBusyError()
  throw new Error(`HTTP ${response.status}`)
}
