import { readdirSync, readFileSync, statSync } from 'node:fs'
import { join, resolve } from 'node:path'
import { describe, expect, it } from 'vitest'
import { ja } from './ja'
import { ko } from './ko'

function flatten(o: Record<string, unknown>, prefix = ''): string[] {
  return Object.entries(o).flatMap(([k, v]) =>
    typeof v === 'object' && v !== null
      ? flatten(v as Record<string, unknown>, `${prefix}${k}.`)
      : [`${prefix}${k}`],
  )
}

function walk(dir: string): string[] {
  return readdirSync(dir).flatMap((n) => {
    const p = join(dir, n)
    return statSync(p).isDirectory()
      ? walk(p)
      : /\.(ts|tsx)$/.test(n) && !/\.test\.|schema\.d\.ts|locales/.test(p)
        ? [p]
        : []
  })
}

const SRC = resolve(import.meta.dirname, '../..')
const get = (o: Record<string, unknown>, key: string) =>
  key.split('.').reduce<unknown>((cur, k) => (cur as Record<string, unknown> | undefined)?.[k], o)

describe('locales', () => {
  it('한국어와 일본어의 키가 같다', () => {
    expect(flatten(ja).sort()).toEqual(flatten(ko).sort())
  })

  it('빈 문구가 없다', () => {
    for (const l of [ko, ja]) for (const k of flatten(l)) expect(get(l, k), k).toMatch(/\S/)
  })

  it('보간 변수가 두 언어에서 같다', () => {
    const vars = (s: string) => [...s.matchAll(/\{\{(\w+)\}\}/g)].map((m) => m[1]).sort()
    for (const k of flatten(ko))
      expect(vars(String(get(ja, k))), k).toEqual(vars(String(get(ko, k))))
  })

  it('코드가 부르는 정적 키가 모두 정의되어 있다', () => {
    const missing: string[] = []
    for (const file of walk(SRC)) {
      const text = readFileSync(file, 'utf8')
      for (const m of text.matchAll(/\bt\(\s*'([a-zA-Z0-9_.]+)'/g))
        if (get(ko, m[1]!) === undefined) missing.push(`${file.replace(SRC, '')}: ${m[1]}`)
    }
    expect(missing).toEqual([])
  })

  it('동적으로 만드는 키의 열거값이 모두 정의되어 있다', () => {
    const enums: Record<string, string[]> = {
      'category.full': ['schedule', 'transit', 'lodging', 'dining', 'visit_candidate', 'etc'],
      'category.short': ['schedule', 'transit', 'lodging', 'dining', 'visit_candidate', 'etc'],
      'trip.status': ['planning', 'ongoing', 'completed'],
      country: ['KR', 'JP', 'OTHER'],
      'card.enum.status': ['candidate', 'planned', 'confirmed', 'completed', 'skipped'],
      'card.enum.mode': [
        'rail',
        'shinkansen',
        'subway',
        'bus',
        'flight',
        'ferry',
        'taxi',
        'car',
        'walk',
      ],
      'card.enum.hotel_type': ['hotel', 'ryokan', 'pension', 'airbnb'],
      'card.enum.meal_plan': ['breakfast', 'half_board', 'none'],
      'card.enum.meal_slot': ['breakfast', 'lunch', 'dinner', 'cafe'],
      'card.enum.priority': ['must', 'want', 'optional'],
      'card.enum.sub_type': ['luggage', 'sim_wifi', 'insurance', 'exchange', 'memo'],
      'card.error': ['title', 'day', 'range', 'alarm'],
      'checklist.group': ['packing', 'booking', 'todo', 'shopping'],
      'expense.cat': ['meal', 'transport', 'lodging', 'shopping', 'etc'],
      'expense.methods': ['card', 'cash', 'ic'],
      'gallery.axis': ['day', 'place', 'theme', 'best'],
      'gallery.theme': ['all', 'food', 'scenery', 'portrait', 'lodging'],
      'guide.geo': ['denied', 'unavailable', 'unsupported'],
      'upload.state': ['queued', 'hash', 'presign', 'put', 'confirm', 'done', 'duplicate', 'error'],
      'error.conflict': ['card', 'trip', 'day', 'media', 'expense', 'checklist'],
      error: [
        'VERSION_CONFLICT',
        'UNAUTHORIZED',
        'FORBIDDEN',
        'NOT_FOUND',
        'VALIDATION_FAILED',
        'PROVIDER_UNAVAILABLE',
        'RATE_LIMITED',
        'INTERNAL',
      ],
    }
    const missing: string[] = []
    for (const [prefix, values] of Object.entries(enums))
      for (const v of values)
        if (get(ko, `${prefix}.${v}`) === undefined) missing.push(`${prefix}.${v}`)
    expect(missing).toEqual([])
  })

  it('카드 상세 필드 이름이 모두 정의되어 있다', async () => {
    const { DETAIL_FIELDS } = await import('@/features/plan/cardForm')
    const missing: string[] = []
    for (const defs of Object.values(DETAIL_FIELDS))
      for (const d of defs) {
        if (get(ko, `card.field.${d.key}`) === undefined) missing.push(`card.field.${d.key}`)
        for (const o of d.options ?? [])
          if (get(ko, `card.enum.${d.key}.${o}`) === undefined)
            missing.push(`card.enum.${d.key}.${o}`)
      }
    expect(missing).toEqual([])
  })

  it('설계서 7.3 충돌 문구를 쓴다', () => {
    expect(ko.error.conflict.card).toBe('다른 기기에서 먼저 수정된 카드입니다.')
  })
})
