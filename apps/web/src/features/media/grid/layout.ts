/** 가상 격자의 배치 계산. 칸이 정사각형이고 날짜 제목의 높이가 같아 날짜별 장수만으로 모든 위치가 정해진다 */

/** 사진 사이의 간격. `gap-0.5`와 같다 */
export const GAP = 2
/** 날짜 제목의 높이. `h-12`와 같다 */
export const HEADER = 48
/** 날짜 묶음 사이의 간격 */
export const SECTION_GAP = 16
/** 화면 위아래로 미리 그리는 화면 수 */
export const OVERSCAN = 2

export interface DayCount {
  date: string
  count: number
}

export interface DayBox extends DayCount {
  /** 격자 맨 위에서 이 날짜의 제목까지 */
  top: number
  /** 이 날짜 앞에 있는 사진의 수 */
  first: number
}

export interface GridLayout {
  days: DayBox[]
  cols: number
  /** 한 줄의 높이. 아래 간격을 포함한다 */
  pitch: number
  height: number
  total: number
}

/** 사진 격자와 같은 열 수: 휴대폰 3, 640px 이상 4, 1024px 이상 6 */
export const columnsFor = (viewport: number) => (viewport >= 1024 ? 6 : viewport >= 640 ? 4 : 3)

export function buildLayout(counts: readonly DayCount[], width: number, cols: number): GridLayout {
  const pitch = Math.max(1, (width - GAP * (cols - 1)) / cols) + GAP
  const days: DayBox[] = []
  let top = 0
  let first = 0
  for (const { date, count } of counts) {
    if (count <= 0) continue
    days.push({ date, count, top, first })
    top += HEADER + Math.ceil(count / cols) * pitch - GAP + SECTION_GAP
    first += count
  }
  return { days, cols, pitch, height: Math.max(0, top - SECTION_GAP), total: first }
}

/** `key(days[i]) <= value`인 마지막 날짜. 없으면 0 */
function lastAtMost(days: readonly DayBox[], value: number, key: 'top' | 'first'): number {
  let lo = 0
  let hi = days.length - 1
  while (lo < hi) {
    const mid = (lo + hi + 1) >> 1
    if (days[mid]![key] <= value) lo = mid
    else hi = mid - 1
  }
  return lo
}

export const dayAtOffset = (l: GridLayout, y: number) => lastAtMost(l.days, y, 'top')
/** `position`번째 사진이 있는 날짜 */
export const dayAtPosition = (l: GridLayout, position: number) =>
  lastAtMost(l.days, position, 'first')

export const rowsOf = (l: GridLayout, day: DayBox) => Math.ceil(day.count / l.cols)

/** 그 날짜에서 y가 들어 있는 줄. 제목이나 아래 간격이면 가장 가까운 줄이다 */
const rowAt = (l: GridLayout, day: DayBox, y: number) =>
  Math.min(rowsOf(l, day) - 1, Math.max(0, Math.floor((y - day.top - HEADER) / l.pitch)))

/** 그릴 범위. 양 끝을 포함한다 */
export interface GridRange {
  startDay: number
  startRow: number
  endDay: number
  endRow: number
}

export const EMPTY_RANGE: GridRange = { startDay: 0, startRow: 0, endDay: -1, endRow: -1 }

export function rangeBetween(l: GridLayout, from: number, to: number): GridRange {
  if (l.days.length === 0 || to < 0 || from > l.height) return EMPTY_RANGE
  const startDay = dayAtOffset(l, from)
  const endDay = dayAtOffset(l, to)
  return {
    startDay,
    startRow: rowAt(l, l.days[startDay]!, from),
    endDay,
    endRow: rowAt(l, l.days[endDay]!, to),
  }
}

export const sameRange = (a: GridRange, b: GridRange) =>
  a.startDay === b.startDay &&
  a.startRow === b.startRow &&
  a.endDay === b.endDay &&
  a.endRow === b.endRow

/** 화면 위쪽에 있는 줄. 장수나 열 수가 바뀌어도 같은 사진이 같은 높이에 있도록 스크롤을 맞추는 데 쓴다 */
export interface Anchor {
  date: string
  /** 그 줄 첫 사진의 날짜 안 순서 */
  item: number
  /** 줄의 위쪽이 화면 위쪽보다 얼마나 위에 있는지 */
  offset: number
}

export function anchorAt(l: GridLayout, y: number): Anchor | null {
  const day = l.days[dayAtOffset(l, y)]
  if (!day) return null
  const row = rowAt(l, day, y)
  return { date: day.date, item: row * l.cols, offset: y - rowTop(l, day, row) }
}

const rowTop = (l: GridLayout, day: DayBox, row: number) => day.top + HEADER + row * l.pitch

/** 기준 줄의 새 위치. 날짜가 사라졌으면 null */
export function anchorOffset(l: GridLayout, a: Anchor): number | null {
  const day = l.days.find((d) => d.date === a.date)
  if (!day) return null
  return rowTop(l, day, Math.floor(Math.min(a.item, day.count - 1) / l.cols)) + a.offset
}

/** 한 번에 이어서 볼 날짜의 범위. `position` 앞뒤로 `margin`장 이상이 들어가게 넓힌다 */
export function daysAround(l: GridLayout, position: number, margin: number): [number, number] {
  const at = dayAtPosition(l, position)
  let start = at
  let end = at
  while (start > 0 && position - l.days[start]!.first < margin) start--
  while (end < l.days.length - 1 && l.days[end]!.first + l.days[end]!.count - position <= margin)
    end++
  return [start, end]
}
