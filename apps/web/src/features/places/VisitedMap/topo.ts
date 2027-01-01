/**
 * 경계 파일(TopoJSON)을 SVG 경로로 바꾼다. 화면의 좌표는 메르카토르 투영이며 1이 경도 0.01도이다.
 * 형식: https://github.com/topojson/topojson-specification
 */

export type Point = readonly [number, number]

export interface Box {
  x: number
  y: number
  w: number
  h: number
}

interface AreaProperties {
  code: string
  name: string
  prefecture: string
}

type Geometry =
  | { type: 'Polygon'; arcs: number[][]; properties: AreaProperties }
  | { type: 'MultiPolygon'; arcs: number[][][]; properties: AreaProperties }

export interface Topology {
  type: 'Topology'
  transform?: { scale: Point; translate: Point }
  arcs: Point[][]
  /** 이름이 파일마다 다르므로(`N03-20260101_01`, `admdong`) 첫 값을 쓴다 */
  objects: Record<string, { type: 'GeometryCollection'; geometries: Geometry[] }>
}

export interface Region {
  code: string
  /** 원어 이름 */
  name: string
  prefecture: string
  /** 소속이 정해지지 않은 지역(`所属未定地`). 옅게 그리고 누를 수 없다 */
  unassigned: boolean
  /** SVG path의 `d` */
  d: string
  box: Box
  /** 가장 큰 폴리곤의 무게중심. 횟수를 적는 자리 */
  anchor: Point
  /** 폴리곤마다의 범위와 넓이 */
  parts: { box: Box; area: number }[]
}

const UNASSIGNED = new Set(['12000', '13000', '23000', '30000', '40000', '46000', '47000'])
export const isUnassigned = (code: string) => UNASSIGNED.has(code)

export function project(lng: number, lat: number): Point {
  const y = Math.atanh(Math.sin((lat * Math.PI) / 180))
  return [lng * 100, (-y * 180 * 100) / Math.PI]
}

/** 차분 좌표를 풀고 투영한다 */
export function decodeArcs({ arcs, transform }: Pick<Topology, 'arcs' | 'transform'>): Point[][] {
  if (!transform) return arcs.map((arc) => arc.map(([lng, lat]) => project(lng, lat)))
  const { scale, translate } = transform
  return arcs.map((arc) => {
    let x = 0
    let y = 0
    return arc.map(([dx, dy]) => {
      x += dx
      y += dy
      return project(x * scale[0] + translate[0], y * scale[1] + translate[1])
    })
  })
}

/** 호를 이어 고리를 만든다. 음수 `~i`는 i번 호를 거꾸로 쓴다는 뜻이고, 이어지는 호의 첫 점은 앞 호의 끝 점과 같다 */
export function joinRing(indexes: readonly number[], arcs: readonly Point[][]): Point[] {
  const ring: Point[] = []
  for (const i of indexes) {
    const arc = i < 0 ? arcs[~i].toReversed() : arcs[i]
    ring.push(...(ring.length ? arc.slice(1) : arc))
  }
  return ring
}

function boxOf(points: readonly Point[]): Box {
  let [x0, y0, x1, y1] = [Infinity, Infinity, -Infinity, -Infinity]
  for (const [x, y] of points) {
    x0 = Math.min(x0, x)
    y0 = Math.min(y0, y)
    x1 = Math.max(x1, x)
    y1 = Math.max(y1, y)
  }
  return { x: x0, y: y0, w: x1 - x0, h: y1 - y0 }
}

export const unionBox = (boxes: readonly Box[]): Box =>
  boxOf(
    boxes.flatMap((b): Point[] => [
      [b.x, b.y],
      [b.x + b.w, b.y + b.h],
    ]),
  )

/** 신발끈 공식. 첫 점을 원점으로 옮겨 큰 좌표의 오차를 줄인다 */
function measure(ring: readonly Point[]): { area: number; center: Point } {
  const [ox, oy] = ring[0]
  let [sum, cx, cy] = [0, 0, 0]
  for (let i = 1; i < ring.length; i++) {
    const [ax, ay] = [ring[i - 1][0] - ox, ring[i - 1][1] - oy]
    const [bx, by] = [ring[i][0] - ox, ring[i][1] - oy]
    const cross = ax * by - bx * ay
    sum += cross
    cx += (ax + bx) * cross
    cy += (ay + by) * cross
  }
  return {
    area: Math.abs(sum) / 2,
    center: sum ? [ox + cx / (3 * sum), oy + cy / (3 * sum)] : [ox, oy],
  }
}

/** 닫는 점은 Z가 대신한다 */
const ringPath = (ring: readonly Point[]) =>
  `M${ring
    .slice(0, -1)
    .map(([x, y]) => `${x.toFixed(2)},${y.toFixed(2)}`)
    .join('L')}Z`

export function toRegions(topology: Topology): Region[] {
  const arcs = decodeArcs(topology)
  const [collection] = Object.values(topology.objects)
  return collection.geometries.map((g) => {
    const polygons = (g.type === 'Polygon' ? [g.arcs] : g.arcs).map((rings) =>
      rings.map((ring) => joinRing(ring, arcs)),
    )
    const outer = polygons.map(([ring]) => ({ box: boxOf(ring), ...measure(ring) }))
    const largest = outer.reduce((a, b) => (b.area > a.area ? b : a))
    const { code, name, prefecture } = g.properties
    return {
      code,
      name,
      prefecture,
      unassigned: isUnassigned(code),
      d: polygons.flat().map(ringPath).join(''),
      box: unionBox(outer.map((p) => p.box)),
      anchor: largest.center,
      parts: outer.map(({ box, area }) => ({ box, area })),
    }
  })
}

/** 이 거리 안의 폴리곤은 한 묶음으로 본다. 경도 0.3도(약 30km)이다 */
const CLUSTER_GAP = 30
/** 한국은 제주도까지 담기도록 넓힌다. 울릉도는 그보다 멀어 빠진다 */
export const KOREA_GAP = 60

const near = (a: Box, b: Box, gap: number) =>
  a.x - (b.x + b.w) <= gap &&
  b.x - (a.x + a.w) <= gap &&
  a.y - (b.y + b.h) <= gap &&
  b.y - (a.y + a.h) <= gap

/**
 * 처음 보일 범위: 서로 가까운 폴리곤의 묶음 가운데 넓이의 합이 가장 큰 것.
 * 도쿄도를 전부 담으면 1,000km 떨어진 오가사와라 때문에 본토가 점처럼 작아진다.
 */
export function mainBox(regions: readonly Region[], gap = CLUSTER_GAP): Box {
  const rest = new Set(regions.filter((r) => !r.unassigned).flatMap((r) => r.parts))
  let best = { area: -1, box: { x: 0, y: 0, w: 1, h: 1 } }
  for (const seed of rest) {
    rest.delete(seed)
    const cluster = [seed]
    // 반복하는 동안 늘어난 원소도 이어서 방문한다
    for (const part of cluster)
      for (const other of rest)
        if (near(part.box, other.box, gap)) {
          rest.delete(other)
          cluster.push(other)
        }
    const area = cluster.reduce((sum, p) => sum + p.area, 0)
    if (area > best.area) best = { area, box: unionBox(cluster.map((p) => p.box)) }
  }
  return best.box
}

/** 경계가 지도의 테두리에 붙지 않게 여백을 둔다 */
export const pad = (b: Box, ratio = 0.04): Box => ({
  x: b.x - b.w * ratio,
  y: b.y - b.h * ratio,
  w: b.w * (1 + 2 * ratio),
  h: b.h * (1 + 2 * ratio),
})

/** 전국의 처음 범위. 규슈와 오키나와 본섬부터 홋카이도까지이며 파일을 받는 동안 바뀌지 않는다 */
export const JAPAN_BOX: Box = boxOf([project(127.4, 45.7), project(146, 26)])
