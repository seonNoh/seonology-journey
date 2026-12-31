import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, it } from 'vitest'

const css = readFileSync(resolve(import.meta.dirname, 'tokens.css'), 'utf8')

function colors(block: string): Record<string, string> {
  return Object.fromEntries(
    [...block.matchAll(/--color-([\w-]+):\s*([^;]+);/g)].map((m) => [m[1]!, m[2]!.trim()]),
  )
}
const light = colors(/@theme static \{([\s\S]*?)\n\}/.exec(css)![1]!)
const dark = { ...light, ...colors(/:root\[data-theme='dark'\] \{([\s\S]*?)\n\}/.exec(css)![1]!) }
const modes = { 밝은: light, 어두운: dark }

/** 다른 토큰을 가리키는 이름은 끝까지 따라간다 */
function hex(map: Record<string, string>, name: string): string {
  const v = map[name]
  if (!v) throw new Error(`토큰이 없다: ${name}`)
  const ref = /^var\(--color-([\w-]+)\)$/.exec(v)
  return ref ? hex(map, ref[1]!) : v
}

/** WCAG 2.2 상대 휘도 */
function luminance(color: string): number {
  expect(color).toMatch(/^#[0-9a-f]{6}$/i)
  const [r, g, b] = [1, 3, 5].map((i) => {
    const s = parseInt(color.slice(i, i + 2), 16) / 255
    return s <= 0.04045 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4
  }) as [number, number, number]
  return 0.2126 * r + 0.7152 * g + 0.0722 * b
}

export function contrast(a: string, b: string): number {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x) as [number, number]
  return (hi + 0.05) / (lo + 0.05)
}

const SURFACES = ['bg', 'bg-weak', 'bg-soft', 'bg-raised', 'brand-weak']
const TEXTS = ['text', 'text-sub', 'muted', 'brand-text', 'error', 'success-text']

const pairs: [string, string][] = [
  ...TEXTS.flatMap((t) => SURFACES.map((s): [string, string] => [t, s])),
  // 주요 버튼(기본, 올림), 고른 칩, 사진 위
  ['brand-on', 'brand'],
  ['brand-on', 'brand-text'],
  ['bg', 'text'],
  ['on-scrim', 'scrim'],
  ['on-scrim', 'scrim-hover'],
]

describe('WCAG 대비', () => {
  it('계산식이 기준값과 맞다', () => {
    expect(contrast('#000000', '#ffffff')).toBeCloseTo(21, 5)
    expect(contrast('#767676', '#ffffff')).toBeCloseTo(4.54, 2)
  })

  for (const [mode, map] of Object.entries(modes)) {
    it.each(pairs)(`${mode} 화면: %s 글자 / %s 바탕은 4.5:1 이상`, (fg, bg) => {
      expect(contrast(hex(map, fg), hex(map, bg))).toBeGreaterThanOrEqual(4.5)
    })

    it(`${mode} 화면: 입력 칸 테두리는 3:1 이상`, () => {
      expect(contrast(hex(map, 'line-strong'), hex(map, 'bg'))).toBeGreaterThanOrEqual(3)
    })
  }
})

describe('토큰', () => {
  it('문서 03의 색 값과 같다', () => {
    const doc: Record<string, [string, string]> = {
      bg: ['#FFFFFF', '#0E0E0F'],
      'bg-weak': ['#F4F5F5', '#242427'],
      'bg-soft': ['#E9E9EA', '#2F2F31'],
      'bg-raised': ['#FFFFFF', '#242427'],
      text: ['#0E0E0F', '#FFFFFF'],
      'text-sub': ['#48484A', '#C7C7CC'],
      'icon-soft': ['#8E8E93', '#AEAEB2'],
      line: ['#E9E9EA', '#2F2F31'],
      brand: ['#155DFC', '#2B7FFF'],
      'brand-weak': ['#EFF6FF', '#132150'],
      error: ['#C10007', '#FFA2A2'],
      warning: ['#FF6900', '#F54900'],
      success: ['#22C55E', '#16A34A'],
      'success-text': ['#09361B', '#86EFAC'],
      'chart-1': ['#155DFC', '#155DFC'],
      'chart-2': ['#7D52F4', '#7D52F4'],
      'chart-3': ['#22D3BB', '#22D3BB'],
      'chart-4': ['#FE9A00', '#FE9A00'],
      'chart-other': ['#D1D1D6', '#D1D1D6'],
    }
    for (const [name, [l, d]] of Object.entries(doc)) {
      expect(hex(light, name).toUpperCase(), name).toBe(l)
      expect(hex(dark, name).toUpperCase(), name).toBe(d)
    }
  })

  it('색과 글자 크기에 같은 이름을 쓰지 않는다', () => {
    const sizes = [...css.matchAll(/--text-([a-z0-9-]+?)(?:--[\w-]+)?:/g)].map((m) => m[1]!)
    expect(sizes).toContain('caption')
    expect(sizes.filter((s) => s in light)).toEqual([])
  })
})
