import { QueryClient, type QueryKey } from '@tanstack/react-query'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

const getAccessToken = vi.hoisted(() => vi.fn<(force?: boolean) => Promise<string | undefined>>())
vi.mock('./auth', () => ({ getAccessToken }))

import { api } from './client'
import { createSyncClient, keysForChange, type SyncClient } from './syncClient'
import type { SyncChange } from './types'

class FakeSocket {
  static all: FakeSocket[] = []
  static get last() {
    return FakeSocket.all[FakeSocket.all.length - 1]
  }
  onopen?: () => void
  onmessage?: (e: { data: string }) => void
  onclose?: (e: { code: number }) => void
  onerror?: () => void
  closed = false
  constructor(
    readonly url: string,
    readonly protocols: string[],
  ) {
    FakeSocket.all.push(this)
  }
  close() {
    this.closed = true
  }
  signal(data = '{"type":"sync.changed","data":{"seq":1}}') {
    this.onmessage?.({ data })
  }
}

type Query = { from?: string; cursor?: string }
const page = (nextCursor: string, changes: SyncChange[] = [], hasMore = false) => ({
  changes,
  nextCursor,
  hasMore,
})
const ok = (data: unknown) => ({ data, response: new Response(null, { status: 200 }) })
const failed = (status: number, code: string) => ({
  error: { error: { code, message: 'x' } },
  response: new Response(null, { status }),
})

let queries: Query[]
let answer: (q: Query) => unknown
let qc: QueryClient
let invalidated: (QueryKey | 'all')[]
let client: SyncClient
const flush = () => vi.advanceTimersByTimeAsync(0)

beforeEach(() => {
  vi.useFakeTimers()
  FakeSocket.all = []
  vi.stubGlobal('WebSocket', FakeSocket)
  getAccessToken.mockReset().mockResolvedValue('tok')
  queries = []
  answer = (q) => ok(page(q.from ? 'now-1' : `${q.cursor}+`))
  vi.spyOn(api, 'GET').mockImplementation((async (
    path: string,
    init: { params: { query: Query } },
  ) => {
    expect(path).toBe('/api/v1/sync/changes')
    queries.push(init.params.query)
    return answer(init.params.query)
  }) as never)
  qc = new QueryClient()
  invalidated = []
  vi.spyOn(qc, 'invalidateQueries').mockImplementation(async (f) => {
    invalidated.push((f?.queryKey as QueryKey | undefined) ?? 'all')
  })
  client = createSyncClient(qc)
})
afterEach(() => {
  client.stop()
  vi.useRealTimers()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

async function open() {
  client.start()
  await flush()
  FakeSocket.last.onopen?.()
  await flush()
}

describe('연결과 따라잡기', () => {
  it('from=now 커서를 받은 뒤 bearer 서브프로토콜로 연결하고, 열리면 변경을 받는다', async () => {
    client.start()
    await flush()
    expect(queries).toEqual([{ from: 'now' }])
    expect(FakeSocket.last.url).toMatch(/^wss?:\/\/.+\/ws\/v1\/sync$/)
    expect(FakeSocket.last.protocols).toEqual(['bearer', 'tok'])
    FakeSocket.last.onopen?.()
    await flush()
    expect(queries).toEqual([{ from: 'now' }, { cursor: 'now-1' }])
  })

  it('hasMore가 false일 때까지 이어서 받고 바뀐 조회만 무효화한다', async () => {
    answer = (q) => {
      if (q.from) return ok(page('c0'))
      if (q.cursor === 'c0')
        return ok(page('c1', [{ entity: 'trip', id: 'T', op: 'upsert', data: {} }], true))
      return ok(page('c2', [{ entity: 'user_settings', id: 'me', op: 'upsert', data: {} }]))
    }
    await open()
    expect(queries.map((q) => q.cursor)).toEqual([undefined, 'c0', 'c1'])
    expect(invalidated).toEqual([['trips'], ['trip', 'T'], ['settings']])
  })

  it('다시 연결하면 마지막 커서부터 받는다', async () => {
    await open()
    FakeSocket.last.onclose?.({ code: 1006 })
    await vi.advanceTimersByTimeAsync(1000)
    expect(FakeSocket.all).toHaveLength(2)
    FakeSocket.last.onopen?.()
    await flush()
    expect(queries).toEqual([{ from: 'now' }, { cursor: 'now-1' }, { cursor: 'now-1+' }])
  })

  it('실행 중에 온 신호 여러 개는 끝난 뒤 한 번만 더 받는다', async () => {
    await open()
    queries = []
    let running = 0
    let maxRunning = 0
    const release: (() => void)[] = []
    answer = async (q) => {
      maxRunning = Math.max(maxRunning, ++running)
      await new Promise<void>((r) => release.push(r))
      running--
      return ok(page(`${q.cursor}+`))
    }
    FakeSocket.last.signal()
    FakeSocket.last.signal()
    FakeSocket.last.signal()
    await flush()
    expect(queries).toHaveLength(1)
    release[0]()
    await flush()
    expect(queries).toHaveLength(2)
    release[1]()
    await flush()
    expect(queries).toHaveLength(2)
    expect(maxRunning).toBe(1)
  })

  it('410이면 커서를 새로 받고 전체 조회를 무효화한다', async () => {
    await open()
    answer = (q) => (q.from ? ok(page('fresh')) : failed(410, 'CURSOR_EXPIRED'))
    queries = []
    FakeSocket.last.signal()
    await flush()
    expect(queries).toEqual([{ cursor: 'now-1+' }, { from: 'now' }])
    expect(invalidated).toEqual(['all'])
    answer = () => ok(page('next'))
    FakeSocket.last.signal()
    await flush()
    expect(queries[2]).toEqual({ cursor: 'fresh' })
  })

  it('변경을 받지 못하면 신호가 없어도 같은 커서로 다시 받는다', async () => {
    await open()
    queries = []
    answer = () => failed(503, 'INTERNAL')
    FakeSocket.last.signal()
    await flush()
    answer = () => ok(page('next'))
    await vi.advanceTimersByTimeAsync(1000)
    expect(queries).toEqual([{ cursor: 'now-1+' }, { cursor: 'now-1+' }])
  })

  it('형식이 다른 메시지는 무시한다', async () => {
    await open()
    queries = []
    FakeSocket.last.signal('not json')
    FakeSocket.last.signal('null')
    FakeSocket.last.signal('{"type":"other"}')
    await flush()
    expect(queries).toEqual([])
  })
})

describe('다시 연결', () => {
  it('4401이면 토큰을 강제로 갱신해 바로 연결하고, 곧바로 반복되면 기다린다', async () => {
    await open()
    getAccessToken.mockClear()
    FakeSocket.last.onclose?.({ code: 4401 })
    await flush()
    expect(getAccessToken.mock.calls).toEqual([[true]])
    expect(FakeSocket.all).toHaveLength(2)
    FakeSocket.last.onclose?.({ code: 4401 })
    await vi.advanceTimersByTimeAsync(999)
    expect(FakeSocket.all).toHaveLength(2)
    await vi.advanceTimersByTimeAsync(1)
    expect(FakeSocket.all).toHaveLength(3)
    expect(getAccessToken.mock.calls).toEqual([[true], [true]])
  })

  it('열리지 못한 연결은 1초부터 30초까지 늘려 다시 시도하고 토큰은 한 번만 강제로 갱신한다', async () => {
    client.start()
    await flush()
    getAccessToken.mockClear()
    for (const wait of [1, 2, 4, 8, 16, 30, 30]) {
      const before = FakeSocket.all.length
      FakeSocket.last.onclose?.({ code: 1006 })
      await vi.advanceTimersByTimeAsync(wait * 1000 - 1)
      expect(FakeSocket.all).toHaveLength(before)
      await vi.advanceTimersByTimeAsync(1)
      expect(FakeSocket.all).toHaveLength(before + 1)
    }
    expect(getAccessToken.mock.calls.map(([force]) => force)).toEqual([
      true,
      ...Array<boolean>(6).fill(false),
    ])
  })

  it('토큰을 받지 못하거나 오류가 나도 계속 다시 연결한다', async () => {
    getAccessToken
      .mockReset()
      .mockResolvedValueOnce(undefined)
      .mockRejectedValueOnce(new TypeError('Failed to fetch'))
      .mockResolvedValue('tok')
    client.start()
    await flush()
    await vi.advanceTimersByTimeAsync(1000)
    expect(FakeSocket.all).toHaveLength(0)
    await vi.advanceTimersByTimeAsync(2000)
    expect(FakeSocket.all).toHaveLength(1)
  })

  it('처음 커서를 받지 못하면 연결하지 않고 다시 시도한다', async () => {
    answer = () => failed(503, 'INTERNAL')
    client.start()
    await flush()
    expect(FakeSocket.all).toHaveLength(0)
    answer = () => ok(page('c'))
    await vi.advanceTimersByTimeAsync(1000)
    expect(FakeSocket.all).toHaveLength(1)
  })

  it('기기 ID를 보내고, 거부되면 다음 시도는 기기 ID 없이 연결한다', async () => {
    client = createSyncClient(qc, { deviceId: () => 'dev 1' })
    client.start()
    await flush()
    expect(FakeSocket.last.url).toMatch(/\/ws\/v1\/sync\?deviceId=dev%201$/)
    FakeSocket.last.onclose?.({ code: 1006 })
    await vi.advanceTimersByTimeAsync(1000)
    expect(FakeSocket.last.url).toMatch(/\/ws\/v1\/sync$/)
  })

  it('늦게 시작하면 첫 커서를 받은 뒤 모든 조회를 한 번 다시 읽는다', async () => {
    client = createSyncClient(qc, { late: true })
    client.start()
    await flush()
    expect(queries).toEqual([{ from: 'now' }])
    expect(invalidated).toEqual(['all'])
    FakeSocket.last.onclose?.({ code: 1006 })
    await vi.advanceTimersByTimeAsync(1000)
    expect(invalidated).toEqual(['all'])
  })

  it('멈추면 연결을 닫고 다시 연결하지 않는다', async () => {
    await open()
    const socket = FakeSocket.last
    client.stop()
    expect(socket.closed).toBe(true)
    socket.onclose?.({ code: 1005 })
    await vi.advanceTimersByTimeAsync(60_000)
    expect(FakeSocket.all).toHaveLength(1)
  })
})

describe('keysForChange', () => {
  const upsert = (
    entity: SyncChange['entity'],
    data: Record<string, unknown> = {},
  ): SyncChange => ({
    entity,
    id: 'X',
    op: 'upsert',
    data,
  })
  const del = (entity: SyncChange['entity']): SyncChange => ({ entity, id: 'X', op: 'delete' })
  const inTrip = { trip_id: 'T' }
  const TRANSACTIONS = ['ledger', 'transactions']
  const LEDGER = [['ledger'], ['review'], ['expenses'], ['media', 'one']]
  const MEDIA = [['media', 'dates'], ['media', 'map'], ['media', 'cleanup'], ['albums']]
  const RECEIPT = [
    ['receipts'],
    ['receipt-scan'],
    ['review'],
    ['price-history'],
    ['ledger', 'summary'],
  ]

  it.each<[string, SyncChange, QueryKey[]]>([
    ['trip', upsert('trip'), [['trips'], ['trip', 'X']]],
    ['trip 삭제', del('trip'), [['trips'], ['trip', 'X']]],
    ['trip_day', upsert('trip_day', inTrip), [['trip', 'T']]],
    [
      'plan_card',
      upsert('plan_card', inTrip),
      [
        ['cards', 'T'],
        ['card-count', 'T'],
      ],
    ],
    ['checklist', upsert('checklist', inTrip), [['checklists', 'T']]],
    [
      'media',
      upsert('media', inTrip),
      [['media', 'one', 'X'], ...MEDIA, ['vouchers', 'T'], ['highlights', 'T']],
    ],
    [
      '여행 없는 media',
      upsert('media', { trip_id: null }),
      [['media', 'one', 'X'], ...MEDIA, ['vouchers'], ['highlights']],
    ],
    ['album', upsert('album'), [['albums']]],
    ['user_settings', upsert('user_settings'), [['settings']]],
    ['notification', upsert('notification'), []],
    ['checklist_template', upsert('checklist_template'), []],
    ['transaction', upsert('transaction', inTrip), LEDGER],
    ['개인으로 바뀐 거래', del('transaction'), LEDGER],
    ['receipt', upsert('receipt'), RECEIPT],
    ['receipt_scan 삭제', del('receipt_scan'), RECEIPT],
    [
      'budget',
      upsert('budget'),
      [
        ['ledger', 'budgets'],
        ['ledger', 'summary'],
        ['ledger', 'trip'],
      ],
    ],
    ['account', upsert('account'), [['ledger', 'accounts'], TRANSACTIONS]],
    ['category', upsert('category'), [['ledger-categories'], TRANSACTIONS]],
    ['merchant', upsert('merchant'), [['merchants'], TRANSACTIONS]],
    ['category_rule', del('category_rule'), [['category-rules'], TRANSACTIONS]],
    [
      'household_settings',
      upsert('household_settings'),
      [['household'], ['ledger', 'summary'], ['ledger', 'settlement']],
    ],
    ['private_zone', upsert('private_zone'), [['private-zones']]],
    ['private_zone 삭제', del('private_zone'), [['private-zones']]],
    [
      'place',
      upsert('place'),
      [['places', 'list'], ['places', 'one', 'X'], ['visits'], ['discover']],
    ],
    [
      'place_profile',
      upsert('place_profile'),
      [['places', 'list'], ['places', 'one', 'X'], ['discover']],
    ],
    [
      'visit',
      upsert('visit', { place_id: 'P' }),
      [
        ['places', 'list'],
        ['places', 'one', 'P'],
        ['visits'],
        ['visited-areas'],
        ['review'],
        ['discover'],
      ],
    ],
    [
      '장소를 모르는 visit',
      upsert('visit', { place_id: null }),
      [['places', 'list'], ['visits'], ['visited-areas'], ['review'], ['discover']],
    ],
    ['캐시에 없는 visit_dish 삭제', del('visit_dish'), [['places', 'one'], ['visits']]],
    [
      'wish_place',
      upsert('wish_place', { place_id: 'P' }),
      [['places', 'list'], ['places', 'one', 'P'], ['wishes'], ['discover']],
    ],
    ['뒤 단계의 항목', upsert('recurring_rule'), []],
  ])('%s', (_name, change, keys) => {
    expect(keysForChange(qc, change)).toEqual(keys)
  })

  it('본문이 없는 삭제는 캐시에서 여행을 찾는다', () => {
    qc.setQueryData(['cards', 'other'], [{ id: 'Y' }])
    qc.setQueryData(['cards', 'T'], [{ id: 'X' }])
    qc.setQueryData(['checklists', 'T'], [{ id: 'X' }])
    qc.setQueryData(['trip', 'T'], { trip: { id: 'T' }, days: [{ id: 'X' }] })
    expect(keysForChange(qc, del('plan_card'))).toEqual([
      ['cards', 'T'],
      ['card-count', 'T'],
    ])
    expect(keysForChange(qc, del('checklist'))).toEqual([['checklists', 'T']])
    expect(keysForChange(qc, del('trip_day'))).toEqual([['trip', 'T']])
  })

  it('앨범이 바뀌면 그 앨범의 사진 목록만 다시 읽는다', () => {
    qc.setQueryData(['media', { albumId: 'X' }, 48], { pages: [], pageParams: [] })
    qc.setQueryData(['media', 'dates', { albumId: 'X' }], [])
    qc.setQueryData(['media', { albumId: 'Y' }, 48], { pages: [], pageParams: [] })
    expect(keysForChange(qc, upsert('album'))).toEqual([
      ['albums'],
      ['media', { albumId: 'X' }, 48],
      ['media', 'dates', { albumId: 'X' }],
    ])
  })

  it('장소 상세는 그 변경이 담긴 것만 다시 읽는다', () => {
    const detail = (id: string, over: object = {}) =>
      qc.setQueryData(['places', 'one', id], { place: { id }, visits: [], wish: null, ...over })
    detail('other')
    detail('old', { visits: [{ id: 'X', dishes: [] }] })
    detail('dish', { visits: [{ id: 'V', dishes: [{ id: 'D' }] }] })
    detail('wished', { wish: { id: 'W' } })
    const details = (change: SyncChange) =>
      keysForChange(qc, change)
        .filter((k) => k[0] === 'places' && k[1] === 'one')
        .map((k) => k[2])
    expect(details(del('visit'))).toEqual(['old'])
    // 방문을 다른 장소로 옮기면 옛 장소와 새 장소를 모두 다시 읽는다
    expect(details(upsert('visit', { place_id: 'new' }))).toEqual(['new', 'old'])
    expect(details(upsert('visit_dish', { visit_id: 'V' }))).toEqual(['dish'])
    expect(details({ ...del('visit_dish'), id: 'D' })).toEqual(['dish'])
    expect(details({ ...del('wish_place'), id: 'W' })).toEqual(['wished'])
  })

  it('캐시에 없는 삭제는 그 종류 전체를 무효화한다', () => {
    expect(keysForChange(qc, del('plan_card'))).toEqual([['cards'], ['card-count']])
    expect(keysForChange(qc, del('checklist'))).toEqual([['checklists']])
    expect(keysForChange(qc, del('trip_day'))).toEqual([['trip']])
    expect(keysForChange(qc, del('media'))).toEqual([
      ['media', 'one', 'X'],
      ...MEDIA,
      ['vouchers'],
      ['highlights'],
    ])
  })
})
