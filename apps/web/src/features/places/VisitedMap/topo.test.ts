import { readdirSync, readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, it } from 'vitest'
import {
  decodeArcs,
  isUnassigned,
  joinRing,
  KOREA_GAP,
  mainBox,
  project,
  toRegions,
  unionBox,
  type Point,
  type Region,
  type Topology,
} from './topo'

const DIR = resolve(import.meta.dirname, '../../../../public/areas')
const load = (file: string) =>
  toRegions(JSON.parse(readFileSync(resolve(DIR, `${file}.topojson`), 'utf8')) as Topology)

const props = (code: string) => ({ code, name: code, prefecture: 'P' })

/** 변 하나를 함께 쓰는 네모 두 개. 오른쪽 네모는 그 변을 거꾸로 쓴다 */
const squares: Topology = {
  type: 'Topology',
  transform: { scale: [0.5, 0.5], translate: [100, 10] },
  arcs: [
    // 함께 쓰는 변: (101,10) → (101,11)
    [
      [2, 0],
      [0, 2],
    ],
    // 왼쪽 네모의 나머지: (101,11) → (100,11) → (100,10) → (101,10)
    [
      [2, 2],
      [-2, 0],
      [0, -2],
      [2, 0],
    ],
    // 오른쪽 네모의 나머지: (101,10) → (102,10) → (102,11) → (101,11)
    [
      [2, 0],
      [2, 0],
      [0, 2],
      [-2, 0],
    ],
  ],
  objects: {
    'any-name': {
      type: 'GeometryCollection',
      geometries: [
        { type: 'Polygon', arcs: [[0, 1]], properties: props('L') },
        { type: 'MultiPolygon', arcs: [[[2, -1]]], properties: props('R') },
      ],
    },
  },
}

const close = (a: Point, b: Point) => {
  expect(a[0]).toBeCloseTo(b[0], 6)
  expect(a[1]).toBeCloseTo(b[1], 6)
}

describe('메르카토르 투영', () => {
  it('적도와 본초 자오선은 원점이고, 1이 경도 0.01도이며 북쪽이 위이다', () => {
    close(project(0, 0), [0, 0])
    expect(project(139.7, 35)[0]).toBeCloseTo(13970)
    // 웹 메르카토르의 위쪽 끝(85.0511도)은 경도 180도와 같은 길이이다
    expect(project(0, 85.0511287798066)[1]).toBeCloseTo(-18000, 3)
    expect(project(0, 36)[1]).toBeLessThan(project(0, 35)[1])
  })
})

describe('TopoJSON', () => {
  const arcs = decodeArcs(squares)

  it('차분 좌표를 더하고 transform을 적용한다', () => {
    close(arcs[0][0], project(101, 10))
    close(arcs[0][1], project(101, 11))
    close(arcs[1][2], project(100, 10))
  })

  it('transform이 없으면 좌표를 그대로 쓴다', () => {
    close(decodeArcs({ arcs: [[[135, 35]]] })[0][0], project(135, 35))
  })

  it('이어지는 호의 겹치는 점을 한 번만 쓰고 고리를 닫는다', () => {
    const ring = joinRing([0, 1], arcs)
    expect(ring).toHaveLength(5)
    close(ring[0], ring[4])
  })

  it('음수 호는 거꾸로 잇고 원래 호를 바꾸지 않는다', () => {
    const before = structuredClone(arcs[0])
    const ring = joinRing([2, -1], arcs)
    expect(ring).toHaveLength(5)
    close(ring[3], project(101, 11))
    close(ring[4], project(101, 10))
    expect(arcs[0]).toEqual(before)
  })

  it('objects의 이름과 관계없이 Polygon과 MultiPolygon을 읽는다', () => {
    const [left, right] = toRegions(squares)
    expect([left.code, right.code]).toEqual(['L', 'R'])
    expect(left.d.match(/M/g)).toHaveLength(1)
    expect(left.d.endsWith('Z')).toBe(true)
    expect(right.box.x).toBeCloseTo(10100)
    expect(right.box.w).toBeCloseTo(100)
    expect(left.anchor[0]).toBeCloseTo(10050, 0)
  })
})

describe('경계 파일 48개', () => {
  const all = readdirSync(DIR).filter((f) => f.endsWith('.topojson'))
  const regions = all.flatMap((f) => load(f.replace('.topojson', '')))

  it('2,155개 지역을 모두 읽고 미정 지역은 7개이다', () => {
    expect(all).toHaveLength(48)
    expect(regions).toHaveLength(2155)
    expect(new Set(regions.map((r) => r.code)).size).toBe(2155)
    expect(
      regions
        .filter((r) => r.unassigned)
        .map((r) => [r.code, r.name])
        .sort(),
    ).toEqual(
      ['12000', '13000', '23000', '30000', '40000', '46000', '47000'].map((c) => [c, '所属未定地']),
    )
    // 이름으로 찾은 미정 지역과 코드 목록이 어긋나지 않는다
    expect(regions.every((r) => (r.name === '所属未定地') === isUnassigned(r.code))).toBe(true)
  })

  it('모든 경로의 좌표가 숫자이고 넓이가 있다', () => {
    expect(regions.filter((r) => /NaN|Infinity|undefined/.test(r.d))).toEqual([])
    expect(regions.filter((r) => !r.parts.some((p) => p.area > 0))).toEqual([])
  })
})

describe('처음 범위', () => {
  const inside = (code: string, regions: Region[], gap?: number) => {
    const b = mainBox(regions, gap)
    const [x, y] = regions.find((r) => r.code === code)!.anchor
    return x >= b.x && x <= b.x + b.w && y >= b.y && y <= b.y + b.h
  }

  it('도쿄도는 본토에 맞추고 오가사와라와 이즈 제도를 뺀다', () => {
    const tokyo = load('jp-13')
    const main = mainBox(tokyo)
    const full = unionBox(tokyo.map((r) => r.box))
    expect(full.h / main.h).toBeGreaterThan(10)
    expect(main.w).toBeGreaterThan(80)
    expect(main.w).toBeLessThan(130)
    for (const code of ['13101', '13104', '13308']) expect(inside(code, tokyo), code).toBe(true)
    for (const code of ['13361', '13421']) expect(inside(code, tokyo), code).toBe(false)
  })

  it('오키나와는 가장 큰 섬(이리오모테)이 아니라 본섬의 묶음을, 한국은 제주까지 담는다', () => {
    expect(inside('47201', load('jp-47'))).toBe(true)
    const korea = load('kr')
    expect(inside('KR-50110', korea, KOREA_GAP)).toBe(true)
    expect(inside('KR-50130', korea, KOREA_GAP)).toBe(true)
  })

  it('미정 지역은 범위를 정할 때 쓰지 않는다', () => {
    const [left, right] = toRegions(squares)
    expect(mainBox([left, { ...right, unassigned: true }])).toEqual(left.box)
  })
})
