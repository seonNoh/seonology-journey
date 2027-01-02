import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api, fetchAllPages, PAGE_LIMIT, unwrap } from './client'
import { qk } from './keys'
import type { ShareLink, ShareLinkCreateRequest } from './types'
import { uuid7 } from './uuid7'

/**
 * 공유 링크를 만들고 중지한다. 로그인 없이 여는 공유 화면은 `src/share/api.ts`를 쓴다.
 * 첫 화면에 들어가지 않도록 `hooks.ts`에서 다시 내보내지 않는다.
 */

export const SHARE_DEFAULT_DAYS = 14
export const SHARE_MAX_DAYS = 90

/** 내가 볼 수 있는 모든 링크. 주소(`url`)는 만든 직후에만 오므로 목록에는 없다 */
export function useShares(enabled = true) {
  return useQuery({
    queryKey: qk.shares,
    enabled,
    queryFn: () =>
      fetchAllPages<ShareLink>((cursor) =>
        unwrap(api.GET('/api/v1/shares', { params: { query: { cursor, limit: PAGE_LIMIT } } })),
      ),
  })
}

export function useShareMutations() {
  const qc = useQueryClient()
  const onSuccess = () => qc.invalidateQueries({ queryKey: qk.shares })
  return {
    /** 응답의 `url`은 다시 받을 수 없다. 조회 캐시에도 넣지 않는다 */
    create: useMutation({
      mutationFn: ({
        id = uuid7(),
        ...body
      }: Omit<ShareLinkCreateRequest, 'id'> & { id?: string }) =>
        unwrap(api.POST('/api/v1/shares', { body: { id, ...body } })),
      onSuccess,
    }),
    revoke: useMutation({
      mutationFn: (id: string) =>
        unwrap(api.DELETE('/api/v1/shares/{id}', { params: { path: { id } } })),
      onSuccess,
    }),
  }
}
