import { useCallback, useMemo, useState } from 'react'
import { useQueryClient, type InfiniteData, type QueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import type { Page } from '@/api/client'
import { qk } from '@/api/keys'
import { useMediaMutations } from '@/api/media'
import type { BatchResult, MediaItem } from '@/api/types'
import { useToast } from '@/components/Toast'
import { setHidden } from '@/features/trips/deletedIds'
import { useErrorReporter } from '@/hooks/useErrorReporter'

/** 여러 장 선택. `key`(주소의 조회 조건)가 바뀌면 선택이 풀린다 */
export function useMediaSelection(key: string) {
  const [state, setState] = useState<{ key: string; items: ReadonlyMap<string, MediaItem> }>()
  const items = state?.key === key ? state.items : null
  const ids = useMemo(() => (items ? new Set(items.keys()) : null), [items])
  const onToggle = useCallback(
    (m: MediaItem) =>
      setState((old) => {
        const next = new Map(old?.key === key ? old.items : [])
        if (!next.delete(m.id)) next.set(m.id, m)
        return { key, items: next }
      }),
    [key],
  )
  const grid = useMemo(() => ({ ids, onToggle }), [ids, onToggle])
  return {
    grid,
    items,
    start: () => setState({ key, items: new Map() }),
    clear: () => setState(undefined),
  }
}

/** 고른 뒤에 동기화로 바뀐 사진은 캐시의 새 버전을 쓴다 */
function latest(qc: QueryClient, items: readonly MediaItem[]): MediaItem[] {
  const newest = new Map(items.map((m) => [m.id, m]))
  const see = (list: readonly MediaItem[]) => {
    for (const m of list) {
      const old = newest.get(m.id)
      if (old && m.version > old.version) newest.set(m.id, m)
    }
  }
  for (const [[, kind], data] of qc.getQueriesData<unknown>({ queryKey: qk.media })) {
    if (kind === 'range' && Array.isArray(data)) see(data as MediaItem[])
    else if (typeof kind === 'object' && data)
      (data as InfiniteData<Page<MediaItem>>).pages.forEach((p) => see(p.items))
  }
  return [...newest.values()]
}

/** 여러 장의 즐겨찾기와 휴지통. 바뀌거나 없어진 사진은 건너뛰고 그 수를 알린다 */
export function useBatchActions() {
  const { t } = useTranslation()
  const { notify } = useToast()
  const report = useErrorReporter()
  const qc = useQueryClient()
  const { mutateAsync } = useMediaMutations().batch

  const summary = (done: string, r: BatchResult) =>
    [
      r.succeeded.length > 0 ? done : '',
      r.conflicts.length > 0 ? t('gallery.batch.conflicts', { total: r.conflicts.length }) : '',
      r.missing.length > 0 ? t('gallery.batch.missing', { total: r.missing.length }) : '',
    ]
      .filter(Boolean)
      .join(' ')
  const kind = (r: BatchResult) => (r.conflicts.length + r.missing.length > 0 ? 'info' : 'ok')

  /** 되살린다. 휴지통으로 옮기면서 바뀐 버전은 응답에 없으므로, 다르면 서버가 알려 준 버전으로 한 번 더 보낸다 */
  const restore = async (items: readonly { id: string; version: number }[]): Promise<boolean> => {
    try {
      const send = (list: typeof items) =>
        mutateAsync({
          action: 'restore',
          items: list.map(({ id, version }) => ({ id, version })),
        })
      const r = await send(items)
      if (r.conflicts.length > 0) {
        const again = await send(r.conflicts)
        r.succeeded.push(...again.succeeded)
        r.conflicts = again.conflicts
        r.missing.push(...again.missing)
      }
      r.succeeded.forEach((id) => setHidden(id, false))
      notify(summary(t('gallery.batch.restored', { total: r.succeeded.length }), r), kind(r))
      return r.succeeded.length > 0
    } catch (e) {
      report(e, 'media')
      return false
    }
  }

  return {
    restore,
    /** 성공하면 true. 실패하면 선택을 그대로 두고 다시 누를 수 있게 한다 */
    favorite: async (items: readonly MediaItem[], on: boolean): Promise<boolean> => {
      try {
        const r = await mutateAsync({
          action: on ? 'favorite' : 'unfavorite',
          items: latest(qc, items).map(({ id, version }) => ({ id, version })),
        })
        const done = { total: r.succeeded.length }
        notify(
          summary(t(on ? 'gallery.batch.favorited' : 'gallery.batch.unfavorited', done), r),
          kind(r),
        )
        return true
      } catch (e) {
        report(e, 'media')
        return false
      }
    },
    trash: async (items: readonly MediaItem[]): Promise<boolean> => {
      try {
        const sent = latest(qc, items).map(({ id, version }) => ({ id, version }))
        const r = await mutateAsync({ action: 'trash', items: sent })
        const moved = new Set(r.succeeded)
        const undo = sent
          .filter((m) => moved.has(m.id))
          .map((m) => ({ id: m.id, version: m.version + 1 }))
        notify(
          summary(t('gallery.batch.trashed', { total: undo.length }), r),
          kind(r),
          undo.length > 0
            ? { action: { label: t('common.undo'), onAction: () => void restore(undo) } }
            : undefined,
        )
        return true
      } catch (e) {
        report(e, 'media')
        return false
      }
    },
  }
}
