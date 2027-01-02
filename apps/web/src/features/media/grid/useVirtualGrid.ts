import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react'
import {
  anchorAt,
  anchorOffset,
  buildLayout,
  columnsFor,
  EMPTY_RANGE,
  OVERSCAN,
  rangeBetween,
  sameRange,
  type Anchor,
  type DayCount,
  type GridRange,
} from './layout'

/** 빠르게 지나가는 동안에는 읽지 않고, 이만큼 멈춰 있으면 보이는 날짜를 읽는다 */
const SETTLE_MS = 120
/** 한 번에 화면 높이의 이 비율보다 많이 움직이면 빠르게 지나가는 것으로 본다 */
const FAST = 0.25

const sameCounts = (a: readonly DayCount[], b: readonly DayCount[]) =>
  a.length === b.length && a.every((d, i) => d.date === b[i]!.date && d.count === b[i]!.count)

const sameDates = (a: readonly string[], b: readonly string[]) =>
  a.length === b.length && a.every((d, i) => d === b[i])

/**
 * 페이지 스크롤로 움직이는 가상 격자. 그릴 범위는 스크롤마다 바뀌고, 읽을 날짜는 천천히 움직이거나 멈췄을 때만 바뀐다.
 * 장수나 열 수가 바뀌면 화면 위쪽의 사진이 제자리에 있도록 스크롤을 맞춘다.
 */
export function useVirtualGrid(
  counts: readonly DayCount[],
  /** 날짜별 수를 읽어 격자가 화면에 있는지. 그때부터 폭을 잰다 */
  ready: boolean,
  wanted: readonly string[],
  setWanted: (dates: readonly string[]) => void,
) {
  const ref = useRef<HTMLDivElement>(null)
  // 사진을 읽을 때마다 배열은 새로 생기지만 장수는 대부분 그대로이다. 그대로이면 배치를 다시 계산하지 않는다
  const [stable, setStable] = useState(counts)
  if (stable !== counts && !sameCounts(stable, counts)) setStable(counts)
  const [size, setSize] = useState({ width: 0, cols: columnsFor(window.innerWidth) })
  const layout = useMemo(() => buildLayout(stable, size.width, size.cols), [stable, size])
  const [range, setRange] = useState<GridRange>(EMPTY_RANGE)
  const anchor = useRef<Anchor | null>(null)
  const lastTop = useRef(0)
  const scrubbing = useRef(false)
  const timer = useRef<number | undefined>(undefined)

  const wantedNow = useRef(wanted)
  useLayoutEffect(() => {
    wantedNow.current = wanted
  })
  const load = useCallback(
    (r: GridRange) => {
      timer.current = undefined
      const dates = layout.days.slice(r.startDay, r.endDay + 1).map((d) => d.date)
      if (!sameDates(dates, wantedNow.current)) setWanted(dates)
    },
    [layout, setWanted],
  )

  /** `now`이면 속도를 보지 않고 바로 읽는다 */
  const measure = useCallback(
    (now: boolean) => {
      const el = ref.current
      if (!el) return
      const view = window.innerHeight
      const top = -el.getBoundingClientRect().top
      const next = rangeBetween(layout, top - OVERSCAN * view, top + (1 + OVERSCAN) * view)
      setRange((old) => (sameRange(old, next) ? old : next))
      anchor.current = top > 0 ? anchorAt(layout, top) : null
      const fast = Math.abs(top - lastTop.current) > view * FAST
      lastTop.current = top
      window.clearTimeout(timer.current)
      timer.current = undefined
      if (scrubbing.current) return
      if (now || !fast) load(next)
      else timer.current = window.setTimeout(() => load(next), SETTLE_MS)
    },
    [layout, load],
  )

  // 배치가 바뀌면 그리기 전에 스크롤을 맞추고 범위를 다시 계산한다
  const laidOut = useRef(layout)
  useLayoutEffect(() => {
    const el = ref.current
    if (el && laidOut.current !== layout && anchor.current) {
      const to = anchorOffset(layout, anchor.current)
      const by = to === null ? 0 : to + el.getBoundingClientRect().top
      if (Math.abs(by) >= 1) window.scrollBy(0, by)
    }
    laidOut.current = layout
    // 빠르게 지나가는 중에 배치가 바뀌면 새 배치로 범위만 다시 잡고 멈출 때까지 읽지 않는다
    const passing = timer.current !== undefined
    if (passing) lastTop.current = Infinity
    measure(!passing)
  }, [layout, measure])

  useLayoutEffect(() => {
    const el = ref.current
    if (!el) return
    const resize = () => {
      const next = { width: el.clientWidth, cols: columnsFor(window.innerWidth) }
      setSize((old) => (old.width === next.width && old.cols === next.cols ? old : next))
    }
    resize()
    window.addEventListener('resize', resize)
    const observer = typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(resize)
    observer?.observe(el)
    return () => {
      window.removeEventListener('resize', resize)
      observer?.disconnect()
    }
  }, [ready])

  useEffect(() => {
    let frame = 0
    const onMove = () => {
      if (frame) return
      frame = window.requestAnimationFrame(() => {
        frame = 0
        measure(false)
      })
    }
    window.addEventListener('scroll', onMove, { passive: true })
    window.addEventListener('resize', onMove)
    return () => {
      window.cancelAnimationFrame(frame)
      window.removeEventListener('scroll', onMove)
      window.removeEventListener('resize', onMove)
    }
  }, [measure])
  useEffect(() => () => window.clearTimeout(timer.current), [])

  const onScrub = useCallback(
    (active: boolean) => {
      scrubbing.current = active
      if (!active) measure(true)
    },
    [measure],
  )

  return { ref, layout, range, onScrub }
}
