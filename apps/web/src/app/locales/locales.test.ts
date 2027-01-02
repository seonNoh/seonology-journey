import { existsSync, readdirSync, readFileSync, statSync } from 'node:fs'
import { join, resolve } from 'node:path'
import { describe, expect, it } from 'vitest'
import { ja } from './ja'
import { ko } from './ko'
import { first } from './ko/first'
import { LABELS } from '@/components/labels'
import * as shared from '@/share/locale'
import { PLACE_CATEGORIES } from '@/features/places/placeMeta'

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

/** 공유 화면은 본 앱의 문구 대신 share/locale.ts를 쓴다 */
const isSharePage = (file: string) =>
  /\/(share\/\w+|pages\/SharePage)\.tsx?$/.test(file) && !file.includes('/features/')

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

  it('일본어 문구에 한글이 없다. 언어 이름 「한국어」만 예외이다', () => {
    const hangul = flatten(ja).filter((k) =>
      /[\u1100-\u11ff\u3130-\u318f\uac00-\ud7af]/.test(String(get(ja, k))),
    )
    expect(hangul).toEqual(['settings.languages.ko'])
    expect(ja.settings.languages.ko).toBe('한국어')
  })

  it('첫 화면에 함께 들어가는 코드는 첫 화면 문구만 쓴다', () => {
    // App.tsx에서 정적으로 이어지는 파일을 따라간다. import()로 받는 화면은 문구를 모두 받은 뒤에 그린다
    const seen = new Set<string>()
    const visit = (file: string) => {
      if (seen.has(file)) return
      seen.add(file)
      const text = readFileSync(file, 'utf8')
      for (const [, spec] of text.matchAll(
        /^(?:import|export)\s(?!type\b)[^'"]*?from '([@.][^']+)'/gm,
      )) {
        const base = spec.startsWith('@/') ? join(SRC, spec.slice(2)) : resolve(file, '..', spec)
        const found = [`${base}.ts`, `${base}.tsx`].find((p) => existsSync(p))
        if (found) visit(found)
      }
    }
    visit(join(SRC, 'App.tsx'))
    expect([...seen].some((f) => f.endsWith('TodayPage.tsx'))).toBe(true)
    for (const later of [
      'SettingsPage.tsx',
      'MediaRoutes.tsx',
      'UploadManager.tsx',
      'UploadTripSheet.tsx',
      'upload.ts',
      'moreIcons.ts',
      'PlaceRoutes.tsx',
      'syncClient.ts',
      'places.ts',
      'discover.ts',
      'uploads.ts',
      'albums.ts',
      'shares.ts',
      'downloads.ts',
    ])
      expect(
        [...seen].filter((f) => f.endsWith(`/${later}`)),
        later,
      ).toEqual([])
    const missing: string[] = []
    for (const file of seen)
      for (const m of readFileSync(file, 'utf8').matchAll(
        /\b(?:t|label)\(\s*[`']([a-zA-Z0-9_.]+)/g,
      ))
        if (get(first, m[1].replace(/\.$/, '')) === undefined)
          missing.push(`${file.replace(SRC, '')}: ${m[1]}`)
    expect(missing).toEqual([])
  })

  it('공유 화면의 문구도 두 언어의 키와 보간 변수가 같고, 일본어 문구에 한글이 없다', () => {
    const vars = (s: string) => [...s.matchAll(/\{\{(\w+)\}\}/g)].map((m) => m[1]).sort()
    expect(flatten(shared.ja).sort()).toEqual(flatten(shared.ko).sort())
    for (const k of flatten(shared.ko)) {
      const [inKo, inJa] = [String(get(shared.ko, k)), String(get(shared.ja, k))]
      expect(inKo, k).toMatch(/\S/)
      expect(inJa, k).toMatch(/\S/)
      expect(inJa, k).not.toMatch(/[\u1100-\u11ff\u3130-\u318f\uac00-\ud7af]/)
      expect(vars(inJa), k).toEqual(vars(inKo))
    }
  })

  it('영역 파일끼리 같은 묶음을 정의하지 않는다', () => {
    for (const lang of ['ko', 'ja']) {
      const dir = join(import.meta.dirname, lang)
      const files = readdirSync(dir).filter((n) => !['index.ts', 'first.ts', 'rest.ts'].includes(n))
      const groups = files.flatMap((n) =>
        [...readFileSync(join(dir, n), 'utf8').matchAll(/^ {2}(\w+): \{$/gm)].map((m) => m[1]),
      )
      expect(new Set(groups).size, lang).toBe(groups.length)
      // 조합 파일에 빠진 영역이 있으면 개수가 달라진다
      expect(groups.sort(), lang).toEqual(Object.keys(lang === 'ko' ? ko : ja).sort())
    }
  })

  it('장소와 사진 영역의 문구는 첫 화면에 넣지 않는다', () => {
    for (const group of [
      'places',
      'discover',
      'areas',
      'timeline',
      'zones',
      'gallery',
      'uploadQueue',
      'albums',
      'cleanup',
      'share',
      'download',
    ]) {
      expect(Object.keys(ko), group).toContain(group)
      expect(Object.keys(first), group).not.toContain(group)
    }
  })

  it('공통 부품의 기본 문구와 같다', () => {
    for (const [k, v] of Object.entries(LABELS.ko)) expect(get(ko, k), k).toBe(v)
    for (const [k, v] of Object.entries(LABELS.ja)) expect(get(ja, k), k).toBe(v)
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
      // 부품의 기본 문구를 쓰는 label('…')도 함께 본다
      for (const m of text.matchAll(/\b(?:t|label)\(\s*'([a-zA-Z0-9_.]+)'/g))
        if (get(isSharePage(file) ? shared.ko : ko, m[1]!) === undefined)
          missing.push(`${file.replace(SRC, '')}: ${m[1]}`)
    }
    expect(missing).toEqual([])
  })

  it('동적으로 만드는 키의 열거값이 모두 정의되어 있다', () => {
    const enums: Record<string, string[]> = {
      'category.full': ['schedule', 'transit', 'lodging', 'dining', 'visit_candidate', 'etc'],
      'category.short': ['schedule', 'transit', 'lodging', 'dining', 'visit_candidate', 'etc'],
      'trip.status': ['planning', 'ongoing', 'completed'],
      country: ['KR', 'JP', 'OTHER'],
      'cleanup.kind': ['burst', 'duplicate', 'blurry', 'large_video'],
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
      'uploadQueue.state': [
        'queued',
        'hash',
        'poster',
        'presign',
        'put',
        'confirm',
        'paused',
        'done',
        'duplicate',
        'error',
      ],
      'uploadQueue.reason': [
        'network',
        'storage',
        'type',
        'photoSize',
        'videoSize',
        'empty',
        'unreadable',
      ],
      'download.failure': ['network', 'space', 'absent', 'expired', 'failed'],
      'gallery.originalState': ['pending', 'stored', 'skipped'],
      'gallery.processingState': ['pending', 'ready', 'failed'],
      'gallery.type': ['photo', 'video'],
      'error.conflict': [
        'card',
        'trip',
        'day',
        'media',
        'expense',
        'checklist',
        'settings',
        'transaction',
        'receipt',
        'budget',
        'account',
        'category',
        'rule',
        'household',
      ],
      'places.category': [...PLACE_CATEGORIES],
      'settings.notificationsKind': ['departure', 'nearby'],
      'settings.themes': ['system', 'light', 'dark'],
      'trip.tabs': ['label', 'plan', 'ledger', 'checklist', 'photos'],
      error: [
        'VERSION_CONFLICT',
        'CONFLICT',
        'UNAUTHORIZED',
        'FORBIDDEN',
        'NOT_FOUND',
        'VALIDATION_FAILED',
        'PROVIDER_UNAVAILABLE',
        'RATE_LIMITED',
        'INTERNAL',
        'NETWORK',
        'CURSOR_EXPIRED',
        'IDEMPOTENCY_MISMATCH',
        'NOT_IMPLEMENTED',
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
