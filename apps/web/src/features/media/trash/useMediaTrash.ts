import { useCallback } from 'react'
import { useTranslation } from 'react-i18next'
import { useMediaMutations } from '@/api/media'
import type { BatchResult, MediaBatchRequest, MediaItem } from '@/api/types'
import { useToast } from '@/components/Toast'
import { setHidden } from '@/features/trips/deletedIds'
import { useErrorReporter } from '@/hooks/useErrorReporter'

type Versioned = Pick<MediaItem, 'id' | 'version'>
type Send = (body: MediaBatchRequest) => Promise<BatchResult>

/**
 * 되살린 사진의 ID. 휴지통으로 옮기면 버전이 오르므로, 버전이 다르다는 답이 오면 함께 온 현재 버전으로 한 번 더 보낸다.
 * 되살리기는 다른 기기가 고친 값을 덮어쓰지 않아 최신 버전으로 보내도 안전하다.
 */
export async function restoreItems(send: Send, items: readonly Versioned[]): Promise<string[]> {
  const first = await send({
    action: 'restore',
    items: items.map(({ id, version }) => ({ id, version })),
  })
  const stale = first.conflicts.filter((c) => (c.conflict_reason ?? 'version') === 'version')
  if (stale.length === 0) return first.succeeded
  const again = await send({
    action: 'restore',
    items: stale.map(({ id, version }) => ({ id, version })),
  })
  return [...first.succeeded, ...again.succeeded]
}

/** 사진을 30일 휴지통으로 옮기고 5초 동안 되돌리기를 보인다. 먼저 수정된 사진은 옮기지 않고 알린다 */
export function useMediaTrash() {
  const { t } = useTranslation()
  const { notify } = useToast()
  const report = useErrorReporter()
  const { batch } = useMediaMutations()
  const send = batch.mutateAsync

  /** 되살린 사진의 ID를 돌려준다. 요청이 실패하면 빈 목록이다 */
  const restore = useCallback(
    async (items: readonly Versioned[]): Promise<string[]> => {
      try {
        const done = await restoreItems(send, items)
        // 이 화면에서 지운 사진은 ID로 숨겨져 있다. 풀지 않으면 새로 고칠 때까지 보이지 않는다
        for (const id of done) setHidden(id, false)
        if (done.length > 0) notify(t('cleanup.restored', { n: done.length }), 'ok')
        if (done.length < items.length)
          notify(t('cleanup.restoreFailed', { n: items.length - done.length }), 'error')
        return done
      } catch (e) {
        report(e, 'media')
        return []
      }
    },
    [send, notify, report, t],
  )

  /** 옮긴 사진의 ID를 돌려준다. 요청이 실패하면 빈 목록이다 */
  const trash = useCallback(
    async (items: readonly Versioned[]): Promise<string[]> => {
      try {
        const result = await send({
          action: 'trash',
          items: items.map(({ id, version }) => ({ id, version })),
        })
        const gone = items.filter((m) => result.succeeded.includes(m.id))
        if (result.conflicts.length > 0)
          notify(t('cleanup.conflicts', { n: result.conflicts.length }), 'error')
        if (gone.length > 0)
          notify(t('cleanup.trashed', { n: gone.length }), 'ok', {
            action: {
              label: t('common.undo'),
              onAction: () =>
                void restore(gone.map(({ id, version }) => ({ id, version: version + 1 }))),
            },
          })
        return gone.map((m) => m.id)
      } catch (e) {
        report(e, 'media')
        return []
      }
    },
    [send, notify, report, restore, t],
  )

  return { trash, restore, busy: batch.isPending }
}
