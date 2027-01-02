import { memo, useCallback, useLayoutEffect, useRef, useState, type ReactNode } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { qk } from '@/api/keys'
import type { MediaDateFilters } from '@/api/media'
import type { MediaItem } from '@/api/types'
import { ErrorNotice, Skeleton } from '@/components/ui'
import { useDeletedIds } from '@/features/trips/deletedIds'
import { Lightbox } from '../Lightbox'
import type { PhotoSelection } from '../PhotoGrid'
import { DateScrubber } from './DateScrubber'
import { dayAtPosition, daysAround, HEADER, rowsOf, type DayBox, type GridLayout } from './layout'
import { PhotoTile } from './PhotoTile'
import { useDayCounts, useLoadedDays } from './useLoadedDays'
import { useLongPress } from './useLongPress'
import { useVirtualGrid } from './useVirtualGrid'

/** 크게 보기에서 앞뒤로 미리 읽는 사진의 수 */
const AHEAD = 8
const NO_DATES: readonly string[] = []
const NO_COUNTS: never[] = []

interface Props {
  filters: MediaDateFilters
  /** 여행의 사진은 일정처럼 첫날부터, 전체 사진은 최근 날짜부터 보인다 */
  oldestFirst: boolean
  /** 읽은 날짜이면 `items`가 있다 */
  dayTitle: (date: string, items: MediaItem[] | undefined) => string
  cardTitle: (m: MediaItem) => string | undefined
  tz: string
  selection: PhotoSelection
  /** 사진이 한 장도 없을 때 */
  empty: ReactNode
}

interface DayProps {
  day: DayBox
  cols: number
  pitch: number
  startRow: number
  endRow: number
  height: number
  title: string
  items: MediaItem[] | undefined
  failed: boolean
  onRetry: (date: string) => void
  onOpen: (m: MediaItem) => void
  cardTitle: Props['cardTitle']
  tz: string
  selection: PhotoSelection
}

/** 날짜 하나. 그릴 범위에 든 줄만 그리고, 아직 읽지 않은 사진은 같은 크기의 빈 칸으로 둔다 */
const Day = memo(function Day(p: DayProps) {
  const { t } = useTranslation()
  const { day, cols, pitch, startRow, endRow, items, selection } = p
  const from = startRow * cols
  const to = Math.min(day.count, (endRow + 1) * cols)
  return (
    <section
      data-testid="photo-group"
      data-date={day.date}
      className="absolute inset-x-0"
      style={{ top: day.top, height: p.height }}
    >
      <h2 className="sticky top-[calc(var(--bar-h)+var(--safe-top))] z-10 flex h-12 items-center gap-2 bg-bg text-body font-semibold">
        <span className="truncate">{p.title}</span>
        <span className="shrink-0 text-sub font-normal tabular-nums text-muted">
          {t('gallery.photos', { total: day.count })}
        </span>
      </h2>
      {p.failed ? (
        <ErrorNotice
          text={t('common.error')}
          onRetry={() => p.onRetry(day.date)}
          retryLabel={t('common.retry')}
        />
      ) : (
        <ul
          data-testid="photo-grid"
          className="absolute inset-x-0 grid gap-0.5"
          style={{
            top: HEADER + startRow * pitch,
            gridTemplateColumns: `repeat(${cols}, minmax(0, 1fr))`,
          }}
        >
          {items
            ? items
                .slice(from, to)
                .map((m) => (
                  <PhotoTile
                    key={m.id}
                    item={m}
                    onOpen={p.onOpen}
                    title={p.cardTitle(m)}
                    tz={p.tz}
                    selecting={!!selection.ids}
                    selected={selection.ids?.has(m.id)}
                    onToggle={selection.onToggle}
                  />
                ))
            : Array.from({ length: to - from }, (_, i) => (
                <li
                  key={i}
                  aria-hidden
                  data-testid="photo-placeholder"
                  className="aspect-square bg-bg-weak"
                />
              ))}
        </ul>
      )}
    </section>
  )
})

/** 지금 보는 사진. 앞쪽의 사진이 늘거나 줄어도 같은 사진을 보고, 그 사진이 사라지면 같은 자리의 다음 사진을 본다 */
interface Viewing {
  position: number
  id: string
}

/** 날짜별 가상 격자. 보이는 날짜의 사진만 읽고 화면 크기만큼만 그린다 */
export function DayGrid(props: Props) {
  const { filters, oldestFirst, dayTitle, cardTitle, tz, selection, empty } = props
  const { t } = useTranslation()
  const qc = useQueryClient()
  const hidden = useDeletedIds()
  const dayCounts = useDayCounts(filters, oldestFirst)
  const [wanted, setWanted] = useState(NO_DATES)
  const [viewing, setViewing] = useState<Viewing | null>(null)
  const [viewDates, setViewDates] = useState(NO_DATES)

  const dates =
    viewDates.length === 0 ? wanted : [...wanted, ...viewDates.filter((d) => !wanted.includes(d))]
  const key = dates.join()
  const [stableDates, setStableDates] = useState({ key, dates })
  if (stableDates.key !== key) setStableDates({ key, dates })
  const { loaded, failed } = useLoadedDays(filters, stableDates.dates, oldestFirst, hidden)

  // 읽은 날짜는 실제 장수를 쓴다. 삭제를 기다리는 사진이 바로 빠진다.
  // 화면에서 벗어난 뒤에도 기억해야 한다. 한 장뿐인 날짜가 빠지자마자 서버의 장수로 되돌아와 다시 나타나기를 되풀이한다
  const [known] = useState(
    () => new Map<string, { version: string; hidden: ReadonlySet<string>; count: number }>(),
  )
  const { version } = dayCounts
  const counts = (dayCounts.counts ?? NO_COUNTS).map((d) => {
    const items = loaded.get(d.date)
    if (items) known.set(d.date, { version, hidden, count: items.length })
    const actual = known.get(d.date)
    return actual?.version === version && actual.hidden === hidden && actual.count !== d.count
      ? { date: d.date, count: actual.count }
      : d
  })
  const { ref, layout, range, onScrub } = useVirtualGrid(
    counts,
    dayCounts.counts !== undefined,
    wanted,
    setWanted,
  )

  const now = useRef({ loaded, layout, selection })
  useLayoutEffect(() => {
    now.current = { loaded, layout, selection }
  })
  const view = useCallback((l: GridLayout, position: number, id: string) => {
    const [start, end] = daysAround(l, position, AHEAD)
    setViewing({ position, id })
    setViewDates(l.days.slice(start, end + 1).map((d) => d.date))
  }, [])
  const close = () => {
    setViewing(null)
    setViewDates(NO_DATES)
  }
  const onOpen = useCallback(
    (m: MediaItem) => {
      const { loaded: days, layout: l } = now.current
      for (const day of l.days) {
        const at = days.get(day.date)?.indexOf(m) ?? -1
        if (at >= 0) return view(l, day.first + at, m.id)
      }
    },
    [view],
  )
  const onRetry = useCallback(
    (date: string) =>
      void qc.refetchQueries({ queryKey: qk.mediaRange({ ...filters, from: date, to: date }) }),
    [qc, filters],
  )
  const onLongPress = useCallback((id: string) => {
    const { loaded: days, selection: s } = now.current
    if (s.ids?.has(id)) return
    for (const items of days.values()) {
      const m = items.find((x) => x.id === id)
      if (m) return s.onToggle(m)
    }
  }, [])
  const press = useLongPress(onLongPress)

  if (dayCounts.failed)
    return (
      <ErrorNotice
        text={t('common.error')}
        onRetry={dayCounts.retry}
        retryLabel={t('common.retry')}
      />
    )
  if (!dayCounts.counts)
    return (
      <div className="grid grid-cols-3 gap-0.5 sm:grid-cols-4 lg:grid-cols-6" aria-busy>
        {Array.from({ length: 12 }, (_, i) => (
          <Skeleton key={i} className="aspect-square rounded-none" />
        ))}
      </div>
    )

  return (
    <>
      {layout.total === 0 ? empty : null}
      <div
        ref={ref}
        data-testid="day-grid"
        data-total={layout.total}
        className="relative [overflow-anchor:none]"
        style={{ height: layout.height }}
        {...press}
      >
        {layout.days.slice(range.startDay, range.endDay + 1).map((day, i) => {
          const index = range.startDay + i
          const rows = rowsOf(layout, day)
          const items = loaded.get(day.date)
          return (
            <Day
              key={day.date}
              day={day}
              cols={layout.cols}
              pitch={layout.pitch}
              height={HEADER + rows * layout.pitch}
              startRow={index === range.startDay ? Math.min(range.startRow, rows - 1) : 0}
              endRow={index === range.endDay ? Math.min(range.endRow, rows - 1) : rows - 1}
              title={dayTitle(day.date, items)}
              items={items}
              failed={failed.has(day.date)}
              onRetry={onRetry}
              onOpen={onOpen}
              cardTitle={cardTitle}
              tz={tz}
              selection={selection}
            />
          )
        })}
      </div>
      <DateScrubber grid={ref} layout={layout} onScrub={onScrub} />
      {viewing ? (
        <Viewer
          viewing={viewing}
          layout={layout}
          loaded={loaded}
          onView={view}
          onClose={close}
          cardTitle={cardTitle}
          tz={tz}
        />
      ) : null}
    </>
  )
}

/** 지금 보는 날짜의 앞뒤로 이어서 읽은 날짜까지를 한 목록으로 넘긴다 */
function Viewer({
  viewing,
  layout,
  loaded,
  onView,
  onClose,
  cardTitle,
  tz,
}: {
  viewing: Viewing
  layout: GridLayout
  loaded: ReadonlyMap<string, MediaItem[]>
  onView: (l: GridLayout, position: number, id: string) => void
  onClose: () => void
  cardTitle: Props['cardTitle']
  tz: string
}) {
  const { days } = layout
  if (days.length === 0) return null
  const position = Math.min(viewing.position, layout.total - 1)
  let start = dayAtPosition(layout, position)
  let end = start
  const has = (i: number) => i >= 0 && i < days.length && loaded.has(days[i]!.date)
  while (has(start - 1)) start--
  while (has(end + 1)) end++
  const items = days.slice(start, end + 1).flatMap((d) => loaded.get(d.date) ?? [])
  const first = days[start]!.first
  const found = items.findIndex((m) => m.id === viewing.id)
  return (
    <Lightbox
      items={items}
      index={found >= 0 ? found : position - first}
      onIndex={(i) => onView(layout, first + i, items[i]!.id)}
      onClose={onClose}
      cardTitle={cardTitle}
      tz={tz}
      offset={first}
      total={layout.total}
    />
  )
}
