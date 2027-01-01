import { memo, useEffect, useMemo, useRef, useState, type PointerEvent } from 'react'
import { useTranslation } from 'react-i18next'
import type { VisitedArea } from '@/api/types'
import { Icon, type IconName } from '@/components/Icon'
import { localName } from '../placeMeta'
import { LEVEL_OPACITY, levelOf } from './areaModel'
import { unionBox, type Box, type Point, type Region } from './topo'

export type VisitedByCode = ReadonlyMap<string, VisitedArea>

/** 이만큼 움직이기 전에는 누른 것으로 본다(px) */
const DRAG_PX = 4
/** 횟수 글자 사이의 최소 거리(px). 더 가까우면 횟수가 적은 쪽을 숨기고 확대하면 다시 보인다 */
const LABEL_GAP_PX = 28
const ZOOM_STEP = 1.6

const overlaps = (a: Box, b: Box) =>
  a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h

const clamp = (v: number, min: number, max: number) => Math.min(Math.max(v, min), max)

/** 파일 하나의 경계. 지도를 옮기거나 지역을 골라도 다시 그리지 않는다 */
const Layer = memo(function Layer({
  regions,
  visited,
}: {
  regions: readonly Region[]
  visited: VisitedByCode
}) {
  const { t, i18n } = useTranslation()
  // 다녀온 지역의 진한 경계선이 이웃에 가려지지 않게 나중에 그린다
  const ordered = [
    ...regions.filter((r) => !visited.has(r.code)),
    ...regions.filter((r) => visited.has(r.code)),
  ]
  return ordered.map((r) => {
    if (r.unassigned)
      return (
        <path
          key={r.code}
          d={r.d}
          data-unassigned={r.code}
          className="pointer-events-none fill-bg-soft stroke-line-strong"
          opacity={0.5}
          strokeWidth={0.5}
          strokeDasharray="2 2"
          vectorEffect="non-scaling-stroke"
        />
      )
    const v = visited.get(r.code)
    return (
      <path
        key={r.code}
        d={r.d}
        data-code={r.code}
        data-level={v ? levelOf(v.visit_count) : 0}
        className={`cursor-pointer ${v ? 'fill-brand stroke-text' : 'fill-bg stroke-line-strong'}`}
        fillOpacity={v ? LEVEL_OPACITY[levelOf(v.visit_count)] : 1}
        strokeWidth={v ? 1 : 0.5}
        vectorEffect="non-scaling-stroke"
      >
        <title>
          {v
            ? `${localName(v.name, i18n.language)} · ${t('areas.times', { n: v.visit_count })}`
            : r.name}
        </title>
      </path>
    )
  })
})

function ZoomButton({
  icon,
  label,
  onClick,
  testId,
}: {
  icon: IconName
  label: string
  onClick: () => void
  testId: string
}) {
  return (
    <button
      type="button"
      aria-label={label}
      title={label}
      data-testid={testId}
      onClick={onClick}
      className="motion-press flex h-12 w-12 items-center justify-center rounded-input border border-line bg-bg-raised text-text hover:bg-bg-weak active:bg-bg-soft"
    >
      <Icon name={icon} size={20} />
    </button>
  )
}

/**
 * 시·군·구를 칠한 지도. Google 지도와 Google 좌표를 쓰지 않는다.
 * 끌어서 옮기고 두 손가락이나 버튼으로 확대한다. 자판으로는 옆의 목록에서 같은 지역을 고른다.
 */
export function AreaMap({
  layers,
  visited,
  frame,
  selected,
  onSelect,
  label,
}: {
  /** 파일마다의 지역. 아직 받지 못한 파일은 undefined */
  layers: readonly (readonly Region[] | undefined)[]
  visited: VisitedByCode
  /** 처음 보일 범위. 바꾸려면 key를 함께 바꾼다 */
  frame: Box
  selected: string | null
  onSelect: (code: string) => void
  label: string
}) {
  const { t } = useTranslation()
  const svg = useRef<SVGSVGElement>(null)
  const [size, setSize] = useState({ w: 600, h: 480 })
  const [view, setView] = useState(frame)
  const pointers = useRef(new Map<number, Point>())
  const start = useRef<Point>([0, 0])
  const dragged = useRef(false)

  const regions = useMemo(() => layers.flatMap((l) => l ?? []), [layers])
  const bounds = useMemo(() => unionBox([frame, ...regions.map((r) => r.box)]), [frame, regions])
  const target = regions.find((r) => r.code === selected)

  /** 화면 1px의 지도 길이. viewBox는 비율을 지키며 가운데에 맞춰진다 */
  const unitOf = (v: Box) => Math.max(v.w / size.w, v.h / size.h)
  const unit = unitOf(view)

  const limit = (v: Box): Box => ({
    ...v,
    x: clamp(v.x + v.w / 2, bounds.x, bounds.x + bounds.w) - v.w / 2,
    y: clamp(v.y + v.h / 2, bounds.y, bounds.y + bounds.h) - v.h / 2,
  })

  /** `at`(지도 영역 안의 px)을 제자리에 두고 확대한다. ratio가 1보다 작으면 확대이다 */
  const zoom = (ratio: number, at: Point = [size.w / 2, size.h / 2]) =>
    setView((v) => {
      const max = (1.2 * Math.max(bounds.w, bounds.h)) / Math.min(v.w, v.h)
      const k = clamp(ratio, frame.w / 60 / v.w, Math.max(max, 1))
      const u = unitOf(v)
      const px = v.x + v.w / 2 + (at[0] - size.w / 2) * u
      const py = v.y + v.h / 2 + (at[1] - size.h / 2) * u
      return limit({
        x: px - (px - v.x) * k,
        y: py - (py - v.y) * k,
        w: v.w * k,
        h: v.h * k,
      })
    })

  useEffect(() => {
    const el = svg.current
    if (!el || typeof ResizeObserver === 'undefined') return
    const observer = new ResizeObserver(([entry]) => {
      const { width, height } = entry.contentRect
      if (width && height) setSize({ w: width, h: height })
    })
    observer.observe(el)
    return () => observer.disconnect()
  }, [])

  // 트랙패드의 두 손가락 확대는 ctrl+휠로 온다. 그냥 휠은 페이지를 스크롤하도록 둔다
  const zoomRef = useRef(zoom)
  useEffect(() => {
    zoomRef.current = zoom
  })
  useEffect(() => {
    const el = svg.current
    if (!el) return
    const onWheel = (e: WheelEvent) => {
      if (!e.ctrlKey) return
      e.preventDefault()
      const r = el.getBoundingClientRect()
      zoomRef.current(Math.exp(e.deltaY / 100), [e.clientX - r.left, e.clientY - r.top])
    }
    el.addEventListener('wheel', onWheel, { passive: false })
    return () => el.removeEventListener('wheel', onWheel)
  }, [])

  // 목록에서 고른 지역이 보이지 않으면 그곳으로 옮긴다
  useEffect(() => {
    if (!target) return
    setView((v) =>
      overlaps(v, target.box)
        ? v
        : { ...v, x: target.anchor[0] - v.w / 2, y: target.anchor[1] - v.h / 2 },
    )
  }, [target])

  const onPointerDown = (e: PointerEvent<SVGSVGElement>) => {
    if (pointers.current.size === 0) {
      dragged.current = false
      start.current = [e.clientX, e.clientY]
    }
    pointers.current.set(e.pointerId, [e.clientX, e.clientY])
  }

  const onPointerMove = (e: PointerEvent<SVGSVGElement>) => {
    const before = [...pointers.current.values()]
    if (!pointers.current.has(e.pointerId)) return
    if (!dragged.current) {
      const moved = Math.hypot(e.clientX - start.current[0], e.clientY - start.current[1])
      if (before.length < 2 && moved < DRAG_PX) return
      dragged.current = true
    }
    // 누르자마자 잡으면 click이 지역이 아니라 svg에서 일어난다
    if (!e.currentTarget.hasPointerCapture(e.pointerId))
      e.currentTarget.setPointerCapture(e.pointerId)
    pointers.current.set(e.pointerId, [e.clientX, e.clientY])
    const after = [...pointers.current.values()]

    const center = (p: Point[]): Point => [
      p.reduce((s, [x]) => s + x, 0) / p.length,
      p.reduce((s, [, y]) => s + y, 0) / p.length,
    ]
    const [from, to] = [center(before), center(after)]
    setView((v) =>
      limit({
        ...v,
        x: v.x - (to[0] - from[0]) * unitOf(v),
        y: v.y - (to[1] - from[1]) * unitOf(v),
      }),
    )
    if (after.length === 2) {
      const gap = ([a, b]: Point[]) => Math.hypot(a[0] - b[0], a[1] - b[1])
      const r = e.currentTarget.getBoundingClientRect()
      if (gap(after) > 0) zoom(gap(before) / gap(after), [to[0] - r.left, to[1] - r.top])
    }
  }

  const onPointerEnd = (e: PointerEvent<SVGSVGElement>) => {
    pointers.current.delete(e.pointerId)
  }

  /** 겹치지 않는 횟수 글자. 고른 지역과 횟수가 많은 지역을 먼저 놓는다 */
  const labels = useMemo(() => {
    const placed: { code: string; at: Point; n: number }[] = []
    const candidates = regions
      .filter((r) => visited.has(r.code))
      .map((r) => ({ code: r.code, at: r.anchor, n: visited.get(r.code)!.visit_count }))
      .sort((a, b) => Number(b.code === selected) - Number(a.code === selected) || b.n - a.n)
    for (const c of candidates) {
      const free = placed.every(
        (p) => Math.hypot(p.at[0] - c.at[0], p.at[1] - c.at[1]) >= LABEL_GAP_PX * unit,
      )
      if (free) placed.push(c)
    }
    return placed
  }, [regions, visited, selected, unit])

  return (
    <div className="relative">
      <svg
        ref={svg}
        role="img"
        aria-label={label}
        data-testid="area-map"
        viewBox={`${view.x} ${view.y} ${view.w} ${view.h}`}
        onPointerDown={onPointerDown}
        onPointerMove={onPointerMove}
        onPointerUp={onPointerEnd}
        onPointerCancel={onPointerEnd}
        // 지역을 누른 채 밖으로 나가면 pointerup이 오지 않는다
        onPointerLeave={onPointerEnd}
        onClick={(e) => {
          const code = (e.target as Element).closest('[data-code]')?.getAttribute('data-code')
          if (code && !dragged.current) onSelect(code)
        }}
        className="block h-[52dvh] w-full touch-none rounded-card border border-line bg-bg-weak select-none sm:h-[64dvh]"
      >
        {layers.map((l, i) =>
          l ? <Layer key={l[0]?.code ?? i} regions={l} visited={visited} /> : null,
        )}
        {target ? (
          <path
            d={target.d}
            data-testid="area-selected"
            className="pointer-events-none fill-none stroke-text"
            strokeWidth={3}
            vectorEffect="non-scaling-stroke"
          />
        ) : null}
        {/* 작은 지역은 글자에 가려 색이 보이지 않으므로 테두리가 있는 바탕에 적는다 */}
        {labels.map((l) => {
          const w = (10 + 8 * String(l.n).length) * unit
          const h = 20 * unit
          return (
            <g key={l.code} data-testid="area-count" className="pointer-events-none">
              <rect
                x={l.at[0] - w / 2}
                y={l.at[1] - h / 2}
                width={w}
                height={h}
                rx={h / 2}
                className="fill-bg stroke-text"
                strokeWidth={1}
                vectorEffect="non-scaling-stroke"
              />
              <text
                x={l.at[0]}
                y={l.at[1]}
                textAnchor="middle"
                dominantBaseline="central"
                fontSize={12 * unit}
                className="fill-text font-semibold"
              >
                {l.n}
              </text>
            </g>
          )
        })}
      </svg>
      {/* 오른쪽 아래는 떠 있는 기록 버튼이 가리고, 일본과 한국 모두 왼쪽 위가 바다이다 */}
      <div className="absolute top-3 left-3 flex gap-2">
        <ZoomButton
          icon="plus"
          label={t('areas.zoomIn')}
          testId="area-zoom-in"
          onClick={() => zoom(1 / ZOOM_STEP)}
        />
        <ZoomButton
          icon="minus"
          label={t('areas.zoomOut')}
          testId="area-zoom-out"
          onClick={() => zoom(ZOOM_STEP)}
        />
        <ZoomButton
          icon="locate-fixed"
          label={t('areas.zoomReset')}
          testId="area-zoom-reset"
          onClick={() => setView(frame)}
        />
      </div>
    </div>
  )
}
