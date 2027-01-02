import { useMutation, useQuery, useQueryClient, type QueryKey } from '@tanstack/react-query'
import { api, fetchAllPages, PAGE_LIMIT, unwrap } from './client'
import { qk } from './keys'
import { albumMediaKeys } from './mediaCache'
import type { Album, AlbumCreateRequest, AlbumItemsRequest, AlbumPatchRequest } from './types'
import { uuid7 } from './uuid7'

/** 앨범의 조회와 저장. 첫 화면에 들어가지 않도록 `hooks.ts`에서 다시 내보내지 않는다 */

const albumsOptions = (tripId?: string) => ({
  queryKey: qk.albumList(tripId),
  queryFn: () =>
    fetchAllPages<Album>((cursor) =>
      unwrap(
        api.GET('/api/v1/albums', {
          params: { query: { trip: tripId, cursor, limit: PAGE_LIMIT } },
        }),
      ),
    ),
})

/** `tripId`가 없으면 모든 앨범. 앨범의 사진은 `useMediaInfinite({ albumId })`가 앨범 순서로 읽는다 */
export function useAlbums(tripId?: string, enabled = true) {
  return useQuery({ ...albumsOptions(tripId), enabled })
}

/** 앨범 하나. 한 건을 읽는 경로가 없어 목록에서 찾는다. 없는 앨범이면 `data`가 null이다 */
export function useAlbum(id: string | undefined) {
  return useQuery({
    ...albumsOptions(),
    enabled: !!id,
    select: (albums) => albums.find((a) => a.id === id) ?? null,
  })
}

export function useAlbumMutations() {
  const qc = useQueryClient()
  const refresh = (keys: readonly QueryKey[]) =>
    Promise.all([qk.albums, ...keys].map((queryKey) => qc.invalidateQueries({ queryKey })))
  return {
    /** 같은 저장을 다시 누를 때 앨범이 두 개 생기지 않게 하려면 `id`를 정해 둔다 */
    create: useMutation({
      mutationFn: ({ id = uuid7(), ...body }: Omit<AlbumCreateRequest, 'id'> & { id?: string }) =>
        unwrap(api.POST('/api/v1/albums', { body: { id, ...body } })),
      onSuccess: () => refresh([]),
    }),
    patch: useMutation({
      mutationFn: ({ id, body }: { id: string; body: AlbumPatchRequest }) =>
        unwrap(api.PATCH('/api/v1/albums/{id}', { params: { path: { id } }, body })),
      onSuccess: () => refresh([]),
    }),
    /** 사진은 남는다 */
    remove: useMutation({
      mutationFn: (id: string) =>
        unwrap(api.DELETE('/api/v1/albums/{id}', { params: { path: { id } } })),
      onSuccess: () => refresh([]),
    }),
    /** 사진을 넣고 빼거나 순서를 바꾼다 */
    items: useMutation({
      mutationFn: ({ id, body }: { id: string; body: AlbumItemsRequest }) =>
        unwrap(api.PUT('/api/v1/albums/{id}/items', { params: { path: { id } }, body })),
      onSuccess: (_d, { id }) => refresh(albumMediaKeys(qc, id)),
    }),
  }
}
