import { describe, expect, it } from 'vitest'
import type { CleanupGroup, MediaItem } from '@/api/types'
import { ko } from '@/app/locales/ko'
import { bytesOf, formatBytes, trashOf } from './model'

const item = (id: string, extra: Partial<MediaItem> = {}) =>
  ({ id, byte_size: 1000, is_favorite: false, version: 1, ...extra }) as MediaItem
const group = (kind: CleanupGroup['kind'], items: MediaItem[], keep: string[]): CleanupGroup => ({
  kind,
  items,
  media_ids: items.map((m) => m.id),
  keep_ids: keep,
  byte_size: 0,
})
const NONE = new Map<string, boolean>()
const ids = (items: MediaItem[]) => items.map((m) => m.id)

describe('정리할 사진', () => {
  it('묶음의 종류마다 이름이 있다', () => {
    const kinds: CleanupGroup['kind'][] = ['burst', 'duplicate', 'blurry', 'large_video']
    expect(Object.keys(ko.cleanup.kind)).toEqual(kinds)
  })

  it('대표만 남기고, 즐겨찾기와 고른 대표는 골라도 지우지 않는다', () => {
    const items = [
      item('a'),
      item('b'),
      item('fav', { is_favorite: true }),
      item('own', { primary_locked: true }),
    ]
    // 서버의 keep_ids에 즐겨찾기가 빠져 있어도 지우지 않는다
    const g = group('burst', items, ['a'])
    expect(ids(trashOf(g, items, NONE))).toEqual(['b'])
    const picked = new Map(items.map((m) => [m.id, true]))
    expect(ids(trashOf(g, items, picked))).toEqual(['a', 'b'])
    expect(ids(trashOf(g, items, new Map([['b', false]])))).toEqual([])
  })

  it('흔들린 사진과 큰 동영상은 고르기 전에는 지우지 않는다', () => {
    const items = [item('a'), item('b')]
    for (const kind of ['blurry', 'large_video'] as const) {
      const g = group(kind, items, [])
      expect(trashOf(g, items, NONE)).toEqual([])
      expect(ids(trashOf(g, items, new Map([['b', true]])))).toEqual(['b'])
    }
  })

  it('용량을 더하고 읽기 쉬운 단위로 적는다', () => {
    expect(bytesOf([item('a'), item('b')])).toBe(2000)
    expect(bytesOf([item('a'), item('b', { original_state: 'skipped' })])).toBe(1000)
    expect([12_400, 3_460_000, 340_000_000, 1_240_000_000].map(formatBytes)).toEqual([
      '12KB',
      '3.5MB',
      '340MB',
      '1.2GB',
    ])
  })
})
