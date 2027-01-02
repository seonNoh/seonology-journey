import {
  useEffect,
  useRef,
  useState,
  type KeyboardEvent,
  type PointerEvent,
  type RefObject,
} from 'react'
import { useTranslation } from 'react-i18next'
import { formatLongDate } from '@/lib/format'
import { dayAtOffset, type GridLayout } from './layout'

interface Props {
  grid: RefObject<HTMLDivElement | null>
  layout: GridLayout
  /** 끄는 동안 true. 지나가는 날짜의 사진을 읽지 않게 한다 */
  onScrub: (active: boolean) => void
}

/** 격자의 맨 위가 화면 맨 위에 올 때의 스크롤 위치와, 거기서 페이지 끝까지의 거리 */
function measure(el: HTMLElement) {
  const start = el.getBoundingClientRect().top + window.scrollY
  const end = document.documentElement.scrollHeight - window.innerHeight
  return { start, span: Math.max(1, end - start) }
}

const clamp = (n: number, max: number) => Math.min(max, Math.max(0, n))

/** 지금 스크롤 위치의 비율과 날짜 */
function locate(el: HTMLElement, layout: GridLayout) {
  const { start, span } = measure(el)
  const top = window.scrollY - start
  const fraction = clamp(top / span, 1)
  // 마지막 날짜의 제목은 화면 맨 위까지 올라오지 못하므로 막대의 위치에 맞춰 화면 안의 기준을 내린다
  return { fraction, day: dayAtOffset(layout, top + fraction * window.innerHeight) }
}

/** 화면 오른쪽 끝의 빠른 스크롤 막대. 끌거나 누르면 그 날짜로 바로 옮긴다 */
export function DateScrubber({ grid, layout, onScrub }: Props) {
  const { t, i18n } = useTranslation()
  const [at, setAt] = useState({ fraction: 0, day: 0 })
  const [dragging, setDragging] = useState(false)
  const grab = useRef(0)

  useEffect(() => {
    let frame = 0
    const read = () => {
      frame = 0
      if (!grid.current) return
      const next = locate(grid.current, layout)
      setAt((old) => (old.fraction === next.fraction && old.day === next.day ? old : next))
    }
    const schedule = () => {
      if (!frame) frame = window.requestAnimationFrame(read)
    }
    schedule()
    window.addEventListener('scroll', schedule, { passive: true })
    window.addEventListener('resize', schedule)
    return () => {
      window.cancelAnimationFrame(frame)
      window.removeEventListener('scroll', schedule)
      window.removeEventListener('resize', schedule)
    }
  }, [grid, layout])

  const last = layout.days.length - 1
  if (last < 1 || layout.height < window.innerHeight * 2) return null

  const scrollTo = (fraction: number) => {
    const { start, span } = measure(grid.current!)
    window.scrollTo(0, fraction <= 0 ? 0 : start + fraction * span)
  }
  const scrub = (e: PointerEvent<HTMLDivElement>) => {
    const box = e.currentTarget.getBoundingClientRect()
    scrollTo(clamp((e.clientY - grab.current - box.top) / box.height, 1))
  }
  const onPointerDown = (e: PointerEvent<HTMLDivElement>) => {
    if (e.button !== 0) return
    e.currentTarget.setPointerCapture(e.pointerId)
    const box = e.currentTarget.getBoundingClientRect()
    const onThumb = (e.target as Element).closest('[data-thumb]') !== null
    grab.current = onThumb ? e.clientY - (box.top + at.fraction * box.height) : 0
    setDragging(true)
    onScrub(true)
    scrub(e)
  }
  const end = () => {
    if (!dragging) return
    setDragging(false)
    onScrub(false)
  }
  const onKeyDown = (e: KeyboardEvent) => {
    // 이어서 누르면 화면을 다시 그리기 전일 수 있으므로 그때의 위치를 다시 잰다
    const from = locate(grid.current!, layout).day
    const to = {
      ArrowDown: from + 1,
      ArrowUp: from - 1,
      PageDown: from + 10,
      PageUp: from - 10,
      Home: 0,
      End: last,
    }[e.key]
    if (to === undefined) return
    e.preventDefault()
    const day = clamp(to, last)
    if (day === 0) scrollTo(0)
    else if (day === last) scrollTo(1)
    else {
      const { start, span } = measure(grid.current!)
      // 위에서 날짜를 정하는 기준을 거꾸로 푼 위치. 제목이 기준선 바로 위에 온다
      const top = ((layout.days[day]!.top + 1) * span) / (span + window.innerHeight)
      window.scrollTo(0, start + top)
    }
  }

  const date = layout.days[Math.min(at.day, last)]!.date
  const text = formatLongDate(date, i18n.language)
  return (
    <div
      role="slider"
      tabIndex={0}
      aria-orientation="vertical"
      aria-label={t('gallery.scrubber')}
      aria-valuemin={0}
      aria-valuemax={last}
      aria-valuenow={Math.min(at.day, last)}
      aria-valuetext={text}
      data-testid="date-scrubber"
      onPointerDown={onPointerDown}
      onPointerMove={dragging ? scrub : undefined}
      onPointerUp={end}
      onPointerCancel={end}
      onLostPointerCapture={end}
      onKeyDown={onKeyDown}
      className="group fixed bottom-[calc(var(--float-bottom)+96px)] right-0 top-[calc(var(--bar-h)+var(--safe-top)+24px)] z-[997] w-4 touch-none select-none lg:bottom-12 lg:w-6"
    >
      <div
        data-thumb
        data-testid="scrubber-thumb"
        className="absolute right-0 flex h-12 w-12 -translate-y-1/2 cursor-grab items-center justify-end pr-1"
        style={{ top: `${at.fraction * 100}%` }}
      >
        <span
          className={`h-10 w-1.5 rounded-pill ${dragging ? 'bg-brand' : 'bg-icon-soft group-hover:bg-brand'}`}
        />
        <span
          aria-hidden
          data-testid="scrubber-date"
          className={`elevation-float pointer-events-none absolute right-12 whitespace-nowrap rounded-pill border border-line bg-bg-raised px-3 py-2 text-sub font-medium text-text ${
            dragging ? '' : 'hidden group-hover:block group-focus-visible:block'
          }`}
        >
          {text}
        </span>
      </div>
    </div>
  )
}
