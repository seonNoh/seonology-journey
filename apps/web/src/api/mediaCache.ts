import {
  notifyManager,
  type InfiniteData,
  type Query,
  type QueryClient,
  type QueryKey,
} from '@tanstack/react-query'
import type { Page } from './client'
import { qk, qkAll } from './keys'
import type { MediaFilters } from './media'
import type { MediaItem } from './types'

/**
 * 사진 조회의 캐시를 부분만 고친다. 휴대폰이 사진을 올리는 동안 신호가 올 때마다 불러온 목록을 모두 다시 읽지 않기 위해서이다.
 * 첫 화면에 들어가지 않도록 `hooks.ts`에서 다시 내보내지 않는다.
 */

/** 바뀐 사진. 휴지통으로 옮기거나 지운 사진은 null이다 */
export type MediaChanges = ReadonlyMap<string, MediaItem | null>

/** `useTripCovers`의 조회 조건 */
export const COVER_FILTERS: MediaFilters = { mediaType: 'photo', collapseBursts: true }

const isObject = (v: unknown): v is object => typeof v === 'object' && v !== null

/** 사진 목록이면 조회 조건, 그 밖의 조회(날짜별 수, 상세, 지도, 정리)이면 undefined */
function filtersOf([, kind, range]: QueryKey): MediaFilters | undefined {
  if (kind === 'covers') return COVER_FILTERS
  if (kind === 'range') return range as MediaFilters
  return isObject(kind) ? kind : undefined
}

type MediaData = MediaItem[] | InfiniteData<Page<MediaItem>, string | undefined>

function editData(data: MediaData, edit: (items: MediaItem[]) => MediaItem[]): MediaData {
  if (Array.isArray(data)) return edit(data)
  return { ...data, pages: data.pages.map((p) => ({ ...p, items: edit(p.items) })) }
}

/** 조회한 시각과 다시 읽기 표시를 그대로 두고 값만 바꾼다. 그냥 바꾸면 방금 읽은 조회로 취급된다 */
function write(qc: QueryClient, query: Query, data: unknown) {
  const { dataUpdatedAt, isInvalidated } = query.state
  qc.setQueryData(query.queryKey, data, { updatedAt: dataUpdatedAt })
  if (isInvalidated) query.invalidate()
}

/**
 * 사진이 이 조건의 목록에 나오는지. 브라우저가 판단할 수 없으면 undefined이다.
 * `listed`는 지금 목록에 있는지이다. 문장 검색의 결과는 그대로 두고, 앨범의 사진은 `album` 변경이 따로 온다.
 */
function shownIn(m: MediaItem, f: MediaFilters, listed: boolean): boolean | undefined {
  // 휴지통의 사진은 바뀐 사진이 아니라 지운 사진으로 온다
  if (f.deleted) return false
  const exact: [string | undefined, unknown][] = [
    [f.tripId, m.trip_id],
    [f.dayId, m.day_id],
    [f.cardId, m.card_id],
    [f.visitId, m.visit_id],
    [f.mediaType, m.media_type],
    [f.scene, m.ai_scene],
  ]
  if (exact.some(([want, value]) => want !== undefined && want !== value)) return false
  if (f.favorite && !m.is_favorite) return false
  if (f.aiTag && !m.ai_tags.includes(f.aiTag)) return false
  if (m.taken_on && ((f.from && m.taken_on < f.from) || (f.to && m.taken_on > f.to))) return false
  if (f.q || f.albumId) return listed
  // 촬영 날짜가 없는 사진은 서버가 등록한 날짜로 비교한다
  if ((f.from || f.to) && !m.taken_on) return undefined
  return f.place || f.collapseBursts || f.needs_playback ? undefined : true
}

/** 서버는 값이 없는 칸을 보내지 않으므로 지워질 수 있는 칸은 비운 뒤에 덮어쓴다 */
const merge = (old: MediaItem, next: MediaItem): MediaItem => ({
  ...old,
  burst_group_id: undefined,
  place_label: undefined,
  geom: undefined,
  ...next,
})

/** 불러온 목록에서 바뀐 사진만 고치고, 다시 읽어야 하는 목록의 키를 돌려준다 */
export function applyMediaChanges(qc: QueryClient, changes: MediaChanges): QueryKey[] {
  const keys: QueryKey[] = []
  if (changes.size === 0) return keys
  notifyManager.batch(() => {
    for (const query of qc.getQueryCache().findAll({ queryKey: qk.media })) {
      const filters = filtersOf(query.queryKey)
      if (!filters) continue
      const fetching = query.state.fetchStatus === 'fetching'
      const rest = new Map(changes)
      let edited = false
      let stale = false
      const edit = (items: MediaItem[]) =>
        items.flatMap((old) => {
          const next = changes.get(old.id)
          if (next === undefined) return [old]
          rest.delete(old.id)
          // 이 화면이 저장한 값이 더 새것이면 늦게 온 변경을 버린다
          if (next && next.version < old.version) return [old]
          if (!next && filters.deleted) {
            stale = true
            return [old]
          }
          edited = true
          if (!next) return []
          const item = merge(old, next)
          const shown = shownIn(item, filters, true)
          // 촬영 시각이 바뀌면 순서도 바뀐다
          if (shown === undefined || item.taken_at !== old.taken_at) stale = true
          return shown === false ? [] : [item]
        })
      const data = query.state.data as MediaData | undefined
      const next = data && editData(data, edit)
      if (edited) write(qc, query, next)
      for (const item of rest.values())
        if (item ? shownIn(item, filters, false) !== false : filters.deleted || fetching)
          stale = true
      // 읽는 중이던 응답에는 이번 변경이 없을 수 있다
      if (stale || (edited && fetching)) keys.push(query.queryKey)
    }
  })
  return keys
}

/** 사진이 바뀌면 목록과 함께 바뀌는 조회. 사진의 상세는 ID를 아는 쪽이 따로 넣는다 */
export const mediaRelatedKeys = (tripId?: string): QueryKey[] => [
  qkAll.mediaDates,
  qkAll.mediaMap,
  qkAll.mediaCleanup,
  qk.albums,
  tripId ? [...qkAll.vouchers, tripId] : qkAll.vouchers,
  tripId ? qk.highlights(tripId) : qkAll.highlights,
]

/** 저장한 사진을 목록에 반영하고 함께 바뀌는 조회를 다시 읽는다 */
export function refreshMedia(qc: QueryClient, changes: MediaChanges): Promise<unknown> {
  const keys = [...applyMediaChanges(qc, changes), ...mediaRelatedKeys()]
  return Promise.all([
    ...keys.map((queryKey) => qc.invalidateQueries({ queryKey })),
    // 지운 사진의 상세를 다시 읽으면 404일 수 있으므로 표시만 해 두고 다음에 열 때 읽는다
    ...[...changes].map(([id, item]) =>
      qc.invalidateQueries({
        queryKey: qk.mediaDetail(id),
        refetchType: item ? 'active' : 'none',
      }),
    ),
  ])
}

/** 이 앨범의 사진 목록과 날짜별 수 */
export const albumMediaKeys = (qc: QueryClient, albumId: string): QueryKey[] =>
  qc
    .getQueryCache()
    .findAll({
      queryKey: qk.media,
      predicate: ({ queryKey }) =>
        queryKey.some((part) => isObject(part) && (part as MediaFilters).albumId === albumId),
    })
    .map((query) => query.queryKey)

/** 여행 방의 `media.updated`. 바뀐 칸만 오므로 불러온 사진에 덮어쓴다 */
export function patchCachedMedia(
  qc: QueryClient,
  id: string,
  change: (old: MediaItem) => MediaItem,
): void {
  notifyManager.batch(() => {
    for (const query of qc.getQueryCache().findAll({ queryKey: qk.media })) {
      const data = query.state.data as MediaData | undefined
      if (!data || !filtersOf(query.queryKey)) continue
      let edited = false
      const next = editData(data, (items) =>
        items.map((m) => {
          if (m.id !== id) return m
          edited = true
          return change(m)
        }),
      )
      if (edited) write(qc, query, next)
    }
  })
}
