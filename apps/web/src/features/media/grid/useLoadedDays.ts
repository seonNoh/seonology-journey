import { useMemo } from 'react'
import { useQueries, type UseQueryResult } from '@tanstack/react-query'
import { mediaRangeOptions, useMediaDates, type MediaDateFilters } from '@/api/media'
import type { MediaItem } from '@/api/types'
import type { DayCount } from './layout'

const isPhoto = (m: MediaItem) => m.media_type !== 'voucher'

/**
 * 날짜별 사진과 동영상의 수. 종류를 고르지 않은 조회에는 예약 바우처가 섞이므로 사진과 동영상을 따로 세어 더한다.
 * 최근 날짜부터이며 `oldestFirst`이면 거꾸로이다.
 */
export function useDayCounts(filters: MediaDateFilters, oldestFirst: boolean) {
  const all = !filters.mediaType
  const first = useMediaDates(all ? { ...filters, mediaType: 'photo' } : filters)
  const second = useMediaDates({ ...filters, mediaType: 'video' }, all)
  const counts = useMemo<DayCount[] | undefined>(() => {
    if (!first.data || (all && !second.data)) return undefined
    const sum = new Map(first.data.map((d) => [d.date, d.count]))
    if (all) for (const d of second.data!) sum.set(d.date, (sum.get(d.date) ?? 0) + d.count)
    const order = oldestFirst ? 1 : -1
    return [...sum]
      .map(([date, count]) => ({ date, count }))
      .sort((a, b) => order * a.date.localeCompare(b.date))
  }, [first.data, second.data, all, oldestFirst])
  return {
    counts,
    /** 다시 읽을 때마다 바뀐다 */
    version: `${first.dataUpdatedAt}:${second.dataUpdatedAt}`,
    failed: !counts && (first.isError || second.isError),
    retry: () => void Promise.all([first.refetch(), all ? second.refetch() : undefined]),
  }
}

const combine = (results: UseQueryResult<MediaItem[]>[]) => ({
  items: results.map((r) => r.data),
  failed: results.map((r) => r.isError && !r.data),
})

/** 지정한 날짜의 사진만 읽는다. 읽은 날짜만 들어 있고, 삭제를 기다리는 사진은 뺀다 */
export function useLoadedDays(
  filters: MediaDateFilters,
  dates: readonly string[],
  oldestFirst: boolean,
  hidden: ReadonlySet<string>,
) {
  const result = useQueries({
    queries: dates.map((d) => mediaRangeOptions({ ...filters, from: d, to: d })),
    combine,
  })
  const loaded = useMemo(() => {
    const map = new Map<string, MediaItem[]>()
    dates.forEach((date, i) => {
      const items = result.items[i]?.filter((m) => isPhoto(m) && !hidden.has(m.id))
      if (items) map.set(date, oldestFirst ? items.reverse() : items)
    })
    return map
  }, [dates, result.items, oldestFirst, hidden])
  const failed = useMemo(
    () => new Set(dates.filter((_, i) => result.failed[i])),
    [dates, result.failed],
  )
  return { loaded, failed }
}
