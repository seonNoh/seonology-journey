import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { useAlbumMutations, useAlbums } from '@/api/albums'
import { ApiError } from '@/api/client'
import { qk } from '@/api/keys'
import type { Album } from '@/api/types'
import { useToast } from '@/components/Toast'
import { useErrorReporter } from '@/hooks/useErrorReporter'

const isConflict = (e: unknown) => e instanceof ApiError && e.code === 'VERSION_CONFLICT'

/** 앨범의 저장과 실패 알림. 실패하면 null이나 false를 돌려준다 */
export function useAlbumActions() {
  const { t } = useTranslation()
  const { notify } = useToast()
  const report = useErrorReporter()
  const qc = useQueryClient()
  const all = useAlbums(undefined, false)
  const { create, patch, remove, items } = useAlbumMutations()

  const failed = (e: unknown) => {
    if (isConflict(e)) {
      notify(t('albums.conflict'), 'error')
      void qc.invalidateQueries({ queryKey: qk.albums })
    } else report(e, 'media')
  }

  /**
   * 넣기와 빼기는 순서와 관계없이 같은 결과이므로, 다른 기기가 먼저 고쳤으면 최신 버전으로 한 번 더 보낸다.
   * 사진을 휴지통으로 옮기기만 해도 앨범의 버전이 오른다.
   */
  const change = async (album: Album, body: { add?: string[]; remove?: string[] }) => {
    const send = (version: number) =>
      items.mutateAsync({ id: album.id, body: { version, ...body } })
    try {
      return await send(album.version)
    } catch (e) {
      const latest = isConflict(e)
        ? (await all.refetch()).data?.find((a) => a.id === album.id)
        : undefined
      if (latest)
        try {
          return await send(latest.version)
        } catch (again) {
          failed(again)
          return null
        }
      failed(e)
      return null
    }
  }

  return {
    busy: create.isPending || patch.isPending || remove.isPending || items.isPending,
    change,
    /** 순서, 이름, 표지는 상대가 고친 값을 덮어쓸 수 있으므로 다시 보내지 않는다 */
    reorder: async (album: Album, order: string[]) => {
      try {
        return await items.mutateAsync({ id: album.id, body: { version: album.version, order } })
      } catch (e) {
        failed(e)
        return null
      }
    },
    edit: async (album: Album, body: { title?: string; cover_media_id?: string | null }) => {
      try {
        return await patch.mutateAsync({
          id: album.id,
          body: { version: album.version, ...body },
        })
      } catch (e) {
        failed(e)
        return null
      }
    },
    create: async (body: Parameters<typeof create.mutateAsync>[0]) => {
      try {
        return await create.mutateAsync(body)
      } catch (e) {
        failed(e)
        return null
      }
    },
    remove: async (id: string) => {
      try {
        await remove.mutateAsync(id)
        return true
      } catch (e) {
        // 다른 기기가 먼저 지웠다
        if (e instanceof ApiError && e.status === 404) return true
        failed(e)
        return false
      }
    },
  }
}
