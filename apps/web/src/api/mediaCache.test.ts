import { QueryClient, type QueryKey } from '@tanstack/react-query'
import { beforeEach, describe, expect, it } from 'vitest'
import { applyMediaUpdated, type MediaFilters } from './media'
import { applyMediaChanges, refreshMedia } from './mediaCache'
import { invalidateForChanges } from './syncClient'
import type { MediaItem, MediaUpdatedData, SyncChange } from './types'

const photo = (id: string, extra: Partial<MediaItem> = {}) =>
  ({
    id,
    trip_id: 'T',
    media_type: 'photo',
    is_favorite: false,
    ai_tags: [],
    taken_at: '2026-12-03T03:00:00Z',
    taken_on: '2026-12-03',
    version: 1,
    ...extra,
  }) as unknown as MediaItem

let qc: QueryClient
const list = (filters: MediaFilters, ...items: MediaItem[]): QueryKey => {
  const key = ['media', filters, 48]
  qc.setQueryData(key, { pages: [{ items, nextCursor: 'c' }], pageParams: [undefined] })
  return key
}
const range = (day: string, ...items: MediaItem[]): QueryKey => {
  const key = ['media', 'range', { from: day, to: day }]
  qc.setQueryData(key, items)
  return key
}
const ids = (key: QueryKey) => {
  const data = qc.getQueryData<MediaItem[] | { pages: { items: MediaItem[] }[] }>(key)!
  return (Array.isArray(data) ? data : data.pages.flatMap((p) => p.items)).map((m) => m.id)
}
const apply = (...items: MediaItem[]) => applyMediaChanges(qc, new Map(items.map((m) => [m.id, m])))
const trash = (...gone: string[]) => applyMediaChanges(qc, new Map(gone.map((id) => [id, null])))

beforeEach(() => {
  qc = new QueryClient()
})

describe('사진 목록의 부분 갱신', () => {
  it('목록에 있는 사진은 그 자리에서 고치고 다시 읽지 않는다', () => {
    const all = list({}, photo('a'), photo('b'))
    const day = range('2026-12-03', photo('b'))
    expect(apply(photo('b', { version: 2, ai_caption: '바다' }))).toEqual([])
    expect(ids(all)).toEqual(['a', 'b'])
    expect(qc.getQueryData<MediaItem[]>(day)?.[0]).toMatchObject({ version: 2, ai_caption: '바다' })
  })

  it('새 사진은 조건이 맞는 목록만 다시 읽는다', () => {
    const all = list({})
    list({ tripId: 'other' })
    list({ favorite: true })
    list({ mediaType: 'video' })
    list({ q: '바다' })
    list({ albumId: 'A' })
    const day = range('2026-12-03')
    range('2026-12-04')
    expect(apply(photo('new'))).toEqual([all, day])
  })

  it('조건에서 벗어난 사진은 빼고, 옮겨 간 날짜는 다시 읽는다', () => {
    const favorites = list({ favorite: true }, photo('a', { is_favorite: true }))
    const old = range('2026-12-03', photo('a', { is_favorite: true }))
    const next = range('2026-12-04')
    expect(apply(photo('a', { version: 2, taken_on: '2026-12-04' }))).toEqual([next])
    expect([ids(favorites), ids(old)]).toEqual([[], []])
  })

  it('촬영 시각이 바뀌거나 브라우저가 판단할 수 없는 조건이면 고친 뒤 다시 읽는다', () => {
    const all = list({}, photo('a'))
    const best = list({ collapseBursts: true }, photo('a'))
    const undated = photo('b', { taken_on: undefined, taken_at: undefined })
    const day = range('2026-12-03', undated)
    expect(apply(photo('a', { version: 2, taken_at: '2026-12-03T04:00:00Z' }))).toEqual([
      all,
      best,
      day,
    ])
    expect(apply({ ...undated, version: 2 })).toEqual([all, best, day])
  })

  it('문장 검색과 앨범의 사진은 고치기만 한다', () => {
    const search = list({ q: '바다' }, photo('a', { match_ms: 1200 }))
    list({ albumId: 'A' }, photo('a'))
    expect(apply(photo('a', { version: 2 }))).toEqual([])
    const [page] = qc.getQueryData<{ pages: { items: MediaItem[] }[] }>(search)!.pages
    expect(page.items[0]).toMatchObject({ version: 2, match_ms: 1200 })
  })

  it('늦게 온 옛 변경은 버리고, 서버가 보내지 않은 칸은 비운다', () => {
    const key = range(
      '2026-12-03',
      photo('a', { version: 3, burst_group_id: 'G', duration_ms: 10 }),
    )
    apply(photo('a', { version: 2, ai_caption: '옛값' }))
    expect(qc.getQueryData<MediaItem[]>(key)?.[0].ai_caption).toBeUndefined()
    apply(photo('a', { version: 4 }))
    const [item] = qc.getQueryData<MediaItem[]>(key)!
    expect(item.burst_group_id).toBeUndefined()
    expect(item.duration_ms).toBe(10)
  })

  it('지운 사진은 목록에서 빼고 휴지통을 다시 읽는다. 되살리면 반대이다', () => {
    const all = list({}, photo('a'), photo('b'))
    const bin = list({ deleted: true }, photo('c'))
    expect(trash('a')).toEqual([bin])
    expect([ids(all), ids(bin)]).toEqual([['b'], ['c']])
    expect(apply(photo('c', { version: 2 }))).toEqual([all])
    expect(ids(bin)).toEqual([])
  })

  it('고쳐도 조회한 시각과 다시 읽기 표시가 남는다', async () => {
    const key = list({}, photo('a'))
    qc.setQueryData(key, (v: unknown) => v, { updatedAt: 1000 })
    await qc.invalidateQueries({ queryKey: key })
    apply(photo('a', { version: 2 }))
    expect(qc.getQueryState(key)).toMatchObject({ isInvalidated: true, dataUpdatedAt: 1000 })
    applyMediaUpdated(qc, {
      media_id: 'a',
      ai_status: 'done',
      ai_tags: ['바다'],
    } as unknown as MediaUpdatedData)
    expect(qc.getQueryState(key)).toMatchObject({ isInvalidated: true, dataUpdatedAt: 1000 })
  })

  it('읽는 중인 목록은 이번 변경이 빠졌을 수 있으므로 다시 읽는다', async () => {
    const key = ['media', {}, 48]
    let answer = (_: unknown) => {}
    const reading = qc.fetchQuery({
      queryKey: key,
      queryFn: () => new Promise((resolve) => (answer = resolve)),
    })
    expect(apply(photo('a'))).toEqual([key])
    expect(trash('a')).toEqual([key])
    answer({ pages: [], pageParams: [] })
    await reading
  })

  it('목록이 아닌 사진 조회는 건드리지 않는다', () => {
    const others: [QueryKey, unknown][] = [
      [['media', 'dates', {}], [{ date: '2026-12-03', count: 1 }]],
      [['media', 'one', 'a'], { media: photo('a') }],
      [['media', 'map', {}], [{ media_id: 'a', count: 1 }]],
      [['media', 'cleanup', undefined], { pages: [{ items: [] }], pageParams: [] }],
    ]
    for (const [key, data] of others) qc.setQueryData(key, data)
    expect(apply(photo('a', { version: 2 }))).toEqual([])
    for (const [key, data] of others) expect(qc.getQueryData(key)).toEqual(data)
  })
})

describe('다시 읽는 조회', () => {
  const stale = () =>
    qc
      .getQueryCache()
      .getAll()
      .filter((q) => q.state.isInvalidated)
      .map((q) => q.queryKey)

  it('동기화로 온 사진은 날짜별 수와 해당 날짜만 다시 읽는다', () => {
    const dates = ['media', 'dates', {}]
    qc.setQueryData(dates, [])
    const day = range('2026-12-03')
    range('2026-12-02', photo('x', { taken_on: '2026-12-02' }))
    const change = (item: MediaItem): SyncChange => ({
      entity: 'media',
      id: item.id,
      op: 'upsert',
      data: item as unknown as Record<string, never>,
    })
    invalidateForChanges(qc, [change(photo('a')), change(photo('b'))])
    expect(stale()).toEqual([dates, day])
  })

  it('지운 사진의 상세는 표시만 하고 바로 읽지 않는다', async () => {
    const detail = ['media', 'one', 'a']
    qc.setQueryData(detail, {})
    qc.setQueryData(['albums', undefined], [])
    await refreshMedia(qc, new Map([['a', null]]))
    expect(stale()).toEqual([detail, ['albums', undefined]])
  })
})
