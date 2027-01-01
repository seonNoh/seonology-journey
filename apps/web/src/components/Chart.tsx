import { useId, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { formatLongDate, weekdayShort } from '@/lib/format'

/**
 * 차트. SVG로 직접 그리고 같은 값의 표를 항상 함께 둔다(문서 03 「접근성」).
 * 그림은 화면 읽기에서 빼고, 표는 접어 두어도 화면 읽기에 남는다.
 * 값은 최소 단위 정수로 받고 글자는 `format`이 만든다. 비율은 그림의 위치에만 쓴다.
 */

type Format = (value: number) => string

/** 다섯 번째부터는 「기타」 한 색으로 합친다 */
const MAX_COLORS = 4
const FILL = ['bg-chart-1', 'bg-chart-2', 'bg-chart-3', 'bg-chart-4'] as const
const STROKE = ['text-chart-1', 'text-chart-2', 'text-chart-3', 'text-chart-4'] as const
/** 색만으로 구분하지 않도록 선마다 모양을 달리한다 */
const DASH = [undefined, '6 4', '2 3', '10 3 2 3'] as const

interface FrameProps {
  title: string
  head: readonly string[]
  rows: readonly (readonly string[])[]
  children: ReactNode
  className?: string
}

function ChartFrame({ title, head, rows, children, className = '' }: FrameProps) {
  const { t } = useTranslation()
  const [table, setTable] = useState(false)
  const id = useId()
  return (
    <figure className={`m-0 flex flex-col gap-3 ${className}`}>
      <figcaption className="flex items-center justify-between gap-3">
        <span className="min-w-0 text-sub font-semibold text-text">{title}</span>
        <button
          type="button"
          aria-expanded={table}
          aria-controls={id}
          onClick={() => setTable((v) => !v)}
          className="hit-48 motion-press shrink-0 rounded-cell px-2 text-sub text-brand-text hover:bg-bg-weak"
        >
          {table ? t('parts.hideTable') : t('parts.showTable')}
        </button>
      </figcaption>
      {rows.length > 0 ? (
        children
      ) : (
        <p className="py-6 text-center text-sub text-muted">{t('parts.noData')}</p>
      )}
      {/* 표에 바로 sr-only를 주면 브라우저가 크기를 줄이지 않아 화면이 넓어진다 */}
      <div id={id} className={table ? 'overflow-x-auto' : 'sr-only'}>
        <table className="w-full border-collapse text-sub tabular-nums">
          <caption className="sr-only">{title}</caption>
          <thead>
            <tr className="border-b border-line text-left text-text-sub">
              {head.map((h, i) => (
                <th
                  key={h}
                  scope="col"
                  className={`py-2 font-medium ${i > 0 ? 'pl-3 text-right' : ''}`}
                >
                  {h}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {rows.map((row, r) => (
              <tr key={r} className="border-b border-line">
                {row.map((cell, i) =>
                  i === 0 ? (
                    <th key={i} scope="row" className="py-2 text-left font-normal text-text">
                      {cell}
                    </th>
                  ) : (
                    <td key={i} className="py-2 pl-3 text-right text-text">
                      {cell}
                    </td>
                  ),
                )}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </figure>
  )
}

/* ───────── 축 ───────── */

const W = 100
const H = 100

/** 0을 항상 넣은 위아래 끝. 환불이 많은 날은 0보다 작을 수 있다 */
function range(values: readonly number[]) {
  const top = Math.max(0, ...values)
  const bottom = Math.min(0, ...values)
  const span = top - bottom || 1
  return { top, bottom, y: (v: number) => ((top - v) / span) * H }
}

/** 겹치지 않게 처음과 끝을 넣어 최대 여섯 개의 이름만 보인다 */
function visibleTicks(count: number): number[] {
  if (count <= 6) return Array.from({ length: count }, (_, i) => i)
  return Array.from({ length: 6 }, (_, i) => Math.round((i * (count - 1)) / 5))
}

function Plot({
  labels,
  top,
  bottom,
  y,
  format,
  center,
  children,
}: {
  labels: readonly string[]
  top: number
  bottom: number
  y: (v: number) => number
  format: Format
  /** 막대는 칸의 가운데, 선은 양 끝까지 */
  center: boolean
  children: ReactNode
}) {
  const last = Math.max(1, labels.length - 1)
  const lines = [...new Set([top, 0, bottom])]
  return (
    <div aria-hidden className="flex flex-col gap-1">
      <p className="text-right text-caption tabular-nums text-text-sub">{format(top)}</p>
      <svg
        viewBox={`0 0 ${W} ${H}`}
        preserveAspectRatio="none"
        className="h-40 w-full overflow-visible"
      >
        {lines.map((v) => (
          <line
            key={v}
            x1={0}
            x2={W}
            y1={y(v)}
            y2={y(v)}
            stroke="currentColor"
            vectorEffect="non-scaling-stroke"
            className={v === 0 ? 'text-icon-soft' : 'text-line'}
          />
        ))}
        {children}
      </svg>
      {bottom < 0 ? (
        <p className="text-right text-caption tabular-nums text-text-sub">{format(bottom)}</p>
      ) : null}
      <div className="relative h-4 text-caption text-text-sub">
        {visibleTicks(labels.length).map((i) => {
          const edge = center ? null : i === 0 ? 'start' : i === labels.length - 1 ? 'end' : null
          return (
            <span
              key={i}
              className={`absolute whitespace-nowrap ${
                edge === 'start' ? '' : edge === 'end' ? '-translate-x-full' : '-translate-x-1/2'
              }`}
              style={{ left: `${center ? ((i + 0.5) / labels.length) * 100 : (i / last) * 100}%` }}
            >
              {labels[i]}
            </span>
          )
        })}
      </div>
    </div>
  )
}

/* ───────── 막대 ───────── */

export interface ChartPoint {
  label: string
  value: number
}

export function BarChart({
  title,
  points,
  format,
  itemLabel,
  className,
}: {
  title: string
  points: readonly ChartPoint[]
  format: Format
  /** 표의 첫 열 이름. 없으면 「항목」 */
  itemLabel?: string
  className?: string
}) {
  const { t } = useTranslation()
  const { top, bottom, y } = range(points.map((p) => p.value))
  const step = W / Math.max(1, points.length)
  return (
    <ChartFrame
      title={title}
      head={[itemLabel ?? t('parts.item'), t('parts.amount')]}
      rows={points.map((p) => [p.label, format(p.value)])}
      className={className}
    >
      <Plot
        labels={points.map((p) => p.label)}
        top={top}
        bottom={bottom}
        y={y}
        format={format}
        center
      >
        {points.map((p, i) => (
          <rect
            key={i}
            data-value={p.value}
            x={i * step + step * 0.2}
            width={step * 0.6}
            y={Math.min(y(p.value), y(0))}
            height={Math.abs(y(p.value) - y(0))}
            fill="currentColor"
            className="text-chart-1"
          >
            <title>{`${p.label} ${format(p.value)}`}</title>
          </rect>
        ))}
      </Plot>
    </ChartFrame>
  )
}

/* ───────── 선 ───────── */

export interface ChartSeries {
  key: string
  label: string
  /** 자료가 없는 곳은 null. 선을 끊는다 */
  values: readonly (number | null)[]
}

/** 이어진 구간마다 하나씩 나눈 점 목록 */
function segments(values: readonly (number | null)[]): [number, number][][] {
  const out: [number, number][][] = [[]]
  values.forEach((v, i) => {
    if (v === null) out.push([])
    else out[out.length - 1].push([i, v])
  })
  return out.filter((s) => s.length > 0)
}

/** 선은 네 개까지 그린다. 나머지는 표에만 있다 */
export function LineChart({
  title,
  labels,
  series,
  format,
  itemLabel,
  className,
}: {
  title: string
  labels: readonly string[]
  series: readonly ChartSeries[]
  format: Format
  itemLabel?: string
  className?: string
}) {
  const { t } = useTranslation()
  const drawn = series.slice(0, MAX_COLORS)
  const { top, bottom, y } = range(
    drawn.flatMap((s) => s.values.filter((v): v is number => v !== null)),
  )
  const x = (i: number) => (labels.length > 1 ? (i / (labels.length - 1)) * W : W / 2)
  return (
    <ChartFrame
      title={title}
      head={[itemLabel ?? t('parts.item'), ...series.map((s) => s.label)]}
      rows={labels.map((l, i) => [
        l,
        ...series.map((s) => {
          const v = s.values[i] ?? null
          return v === null ? '-' : format(v)
        }),
      ])}
      className={className}
    >
      <Plot labels={labels} top={top} bottom={bottom} y={y} format={format} center={false}>
        {drawn.map((s, n) =>
          segments(s.values).map((points) => (
            <polyline
              key={`${s.key}-${points[0][0]}`}
              data-series={s.key}
              // 점이 하나뿐이면 길이 0의 선을 둥근 끝으로 그려 점으로 보인다
              points={(points.length > 1 ? points : [points[0], points[0]])
                .map(([i, v]) => `${x(i)},${y(v)}`)
                .join(' ')}
              fill="none"
              stroke="currentColor"
              strokeWidth={points.length > 1 ? 2 : 6}
              strokeLinecap="round"
              strokeLinejoin="round"
              strokeDasharray={points.length > 1 ? DASH[n] : undefined}
              vectorEffect="non-scaling-stroke"
              className={STROKE[n]}
            />
          )),
        )}
      </Plot>
      {drawn.length > 1 ? (
        <ul aria-hidden className="flex flex-wrap gap-x-4 gap-y-1 text-caption text-text-sub">
          {drawn.map((s, n) => (
            <li key={s.key} className="flex items-center gap-2">
              <svg width="24" height="4" className={STROKE[n]}>
                <line
                  x1="1"
                  x2="23"
                  y1="2"
                  y2="2"
                  stroke="currentColor"
                  strokeWidth="2"
                  strokeDasharray={DASH[n]}
                />
              </svg>
              {s.label}
            </li>
          ))}
        </ul>
      ) : null}
    </ChartFrame>
  )
}

/* ───────── 비율 띠 ───────── */

export interface RatioItem {
  key: string
  label: string
  value: number
}

/** 0.1% 단위의 비율. 큰 금액에서도 정수로 나눈다 */
function percent(value: number, total: number): string {
  const tenths = (BigInt(value) * 2000n + BigInt(total)) / (2n * BigInt(total))
  return `${tenths / 10n}.${tenths % 10n}%`
}

/** 금액이 큰 순서로 네 개까지 색을 나누고 나머지는 「기타」로 합친다. 0 이하의 금액은 표에만 둔다 */
export function RatioBar({
  title,
  items,
  format,
  className,
}: {
  title: string
  items: readonly RatioItem[]
  format: Format
  className?: string
}) {
  const { t } = useTranslation()
  const sorted = [...items].sort((a, b) => b.value - a.value)
  const positive = sorted.filter((i) => i.value > 0)
  const total = positive.reduce((sum, i) => sum + i.value, 0)
  const rest = positive.slice(MAX_COLORS)
  const parts = [
    ...positive.slice(0, MAX_COLORS).map((i, n) => ({ ...i, color: FILL[n] as string })),
    ...(rest.length > 0
      ? [
          {
            key: 'chart-other',
            label: rest.length === 1 ? rest[0].label : t('parts.other'),
            value: rest.reduce((sum, i) => sum + i.value, 0),
            color: 'bg-chart-other',
          },
        ]
      : []),
  ]
  return (
    <ChartFrame
      title={title}
      head={[t('parts.item'), t('parts.amount'), t('parts.ratio')]}
      rows={sorted.map((i) => [
        i.label,
        format(i.value),
        i.value > 0 ? percent(i.value, total) : '-',
      ])}
      className={className}
    >
      <div aria-hidden className="flex flex-col gap-3">
        <div className="flex h-3 gap-0.5 overflow-hidden rounded-pill bg-bg-soft">
          {parts.map((p) => (
            <span
              key={p.key}
              data-part={p.key}
              className={`h-full min-w-1 ${p.color}`}
              style={{ flexGrow: p.value, flexBasis: 0 }}
              title={`${p.label} ${format(p.value)}`}
            />
          ))}
        </div>
        <ul className="flex flex-wrap gap-x-4 gap-y-1 text-caption text-text-sub">
          {parts.map((p) => (
            <li key={p.key} className="flex items-center gap-1.5">
              <span className={`h-2 w-2 shrink-0 rounded-pill ${p.color}`} />
              {p.label}
              <span className="tabular-nums">{percent(p.value, total)}</span>
            </li>
          ))}
        </ul>
      </div>
    </ChartFrame>
  )
}

/* ───────── 지출 달력 ───────── */

const DAY_MS = 86_400_000
const utc = (date: string) => Date.parse(`${date}T00:00:00Z`)

/** `from`부터 `to`까지의 모든 현지 날짜 */
function datesBetween(from: string, to: string): string[] {
  const out: string[] = []
  for (let at = utc(from); at <= utc(to); at += DAY_MS)
    out.push(new Date(at).toISOString().slice(0, 10))
  return out
}

/** 월 시작일이 1일이 아닐 수 있어 기간으로 받는다. 일요일부터 한 주를 시작한다 */
export function SpendCalendar({
  title,
  from,
  to,
  days,
  format,
  formatCell = format,
  selected,
  onSelect,
  className,
}: {
  title: string
  from: string
  to: string
  /** 지출이 없는 날은 빼도 된다 */
  days: readonly { date: string; value: number }[]
  format: Format
  /** 칸 안의 짧은 금액. 통화 이름을 빼면 좁은 화면에서도 잘리지 않는다 */
  formatCell?: Format
  selected?: string
  onSelect?: (date: string) => void
  className?: string
}) {
  const { t, i18n } = useTranslation()
  const values = new Map(days.map((d) => [d.date, d.value]))
  const dates = datesBetween(from, to)
  const top = Math.max(1, ...days.map((d) => d.value))
  const blanks = dates.length > 0 ? new Date(utc(dates[0])).getUTCDay() : 0
  // 2023-01-01은 일요일이다
  const week = datesBetween('2023-01-01', '2023-01-07').map((d) => weekdayShort(d, i18n.language))
  return (
    <ChartFrame
      title={title}
      head={[t('parts.date'), t('parts.amount')]}
      rows={dates.map((d) => [formatLongDate(d, i18n.language), format(values.get(d) ?? 0)])}
      className={className}
    >
      {/* 날짜를 고를 수 있으면 버튼이므로 화면 읽기에 남긴다 */}
      <div aria-hidden={onSelect ? undefined : true} className="grid grid-cols-7 gap-1">
        {week.map((w) => (
          <span key={w} aria-hidden className="text-center text-caption text-text-sub">
            {w}
          </span>
        ))}
        {dates.map((d, i) => {
          const value = values.get(d) ?? 0
          const cls = `flex min-h-14 min-w-0 flex-col items-center justify-between rounded-cell px-0.5 py-1 text-caption ${
            d === selected ? 'bg-brand-weak text-brand-text' : 'bg-bg-weak text-text'
          }`
          const style = i === 0 ? { gridColumnStart: blanks + 1 } : undefined
          const body = (
            <>
              <span>{Number(d.slice(8))}</span>
              <span className="max-w-full truncate tabular-nums">
                {value === 0 ? '' : formatCell(value)}
              </span>
              <span className="h-1 w-full overflow-hidden rounded-pill">
                {value > 0 ? (
                  <span
                    data-spend={d}
                    className="block h-full min-w-1 rounded-pill bg-chart-1"
                    style={{ width: `${(value / top) * 100}%` }}
                  />
                ) : null}
              </span>
            </>
          )
          return onSelect ? (
            <button
              key={d}
              type="button"
              aria-pressed={d === selected}
              aria-label={`${formatLongDate(d, i18n.language)}, ${format(value)}`}
              onClick={() => onSelect(d)}
              style={style}
              className={`motion-press hover:bg-bg-soft ${cls}`}
            >
              {body}
            </button>
          ) : (
            <div key={d} style={style} className={cls}>
              {body}
            </div>
          )
        })}
      </div>
    </ChartFrame>
  )
}
