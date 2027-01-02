import { albumOut } from './albums'
import { budgetOut } from './budgets'
import {
  accountOut,
  currentRow,
  LEDGER_KINDS,
  ledgerRows,
  transactionOut,
  type LedgerKind,
} from './ledger'
import { isPlaceKind, PLACE_KINDS, placeRows, placeSyncRow, type PlaceKind } from './places'
import { receiptOut, scanOut } from './receipts'
import { settingsOf, store, subOf, withOrigin, type Rec } from './store'

/**
 * `/sync/changes`와 `sync.changed`의 변경 기록. 실제 서버의 `sync_changes`처럼 순번과 항목의 ID만 남기고
 * 본문은 읽는 시점의 자료에서 가져온다. 자료가 없으면 `delete`이다.
 */
export type Entity =
  | 'trip'
  | 'trip_day'
  | 'plan_card'
  | 'checklist'
  | 'media'
  | 'album'
  | 'user_settings'
  | 'household_settings'
  | LedgerKind
  | PlaceKind

interface Entry {
  seq: number
  entity: Entity
  id: string
  /** 이 사용자에게만 보이는 변경 */
  user?: string
}
interface Change {
  entity: Entity
  id: string
  op: 'upsert' | 'delete'
  version?: number
  data?: Rec
}
interface ChangePage {
  changes: Change[]
  nextCursor: string
  hasMore: boolean
}

/** 서버가 변경을 하나의 신호로 묶는 시간 */
const SIGNAL_WINDOW_MS = 200

let log: Entry[] = []
let last = 0
/** 보관 중인 첫 순번. 비어 있으면 last + 1이다 */
let first = 1
let timer: NodeJS.Timeout | undefined
let listener: (seq: number) => void = () => {}

export function onSyncSignal(fn: (seq: number) => void): void {
  listener = fn
}

function signal(): void {
  timer ??= setTimeout(() => {
    timer = undefined
    listener(last)
  }, SIGNAL_WINDOW_MS)
}

export function recordChange(entity: Entity, id: string, user?: string): void {
  log.push({ seq: ++last, entity, id, user })
  signal()
}

export function resetChanges(): void {
  clearTimeout(timer)
  timer = undefined
  log = []
  last = 0
  first = 1
}

/** 지금까지 받은 모든 커서를 만료시키고 신호를 보낸다(시험 제어). 다음 요청은 410이다 */
export function expireCursors(): number {
  log = []
  last += 1
  first = last + 1
  signal()
  return last
}

function current(entity: Entity, id: string, user: string): Rec | undefined {
  switch (entity) {
    case 'trip':
      return store.trips.get(id)
    case 'trip_day':
      return store.days.get(id)
    case 'plan_card':
      return store.cards.get(id)
    case 'checklist':
      return store.checklists.get(id)
    case 'media': {
      const m = store.media.get(id)
      return m && withOrigin(m.item, store.origin)
    }
    case 'album': {
      const a = store.albums.get(id)
      return a && albumOut(a)
    }
    case 'user_settings':
      return id === subOf(user) ? settingsOf(user) : undefined
    case 'household_settings':
      return store.household
    default: {
      if (isPlaceKind(entity)) return placeSyncRow(entity, id, user)
      const row = currentRow(entity, id, user)
      return row && ledgerOut(entity, row, user)
    }
  }
}

/** 조회 API의 응답과 같은 형식이다 */
function ledgerOut(kind: LedgerKind, row: Rec, user: string): Rec {
  if (kind === 'budget') return budgetOut(row, user)
  if (kind === 'account') return accountOut(row, user)
  if (kind === 'transaction') return transactionOut(row, user)
  if (kind === 'receipt') return receiptOut(row, user)
  if (kind === 'receipt_scan') return scanOut(row, user)
  return row
}

function toChange({ entity, id }: { entity: Entity; id: string }, user: string): Change {
  const data = current(entity, id, user)
  return data
    ? { entity, id, op: 'upsert', version: data.version, data }
    : { entity, id, op: 'delete' }
}

const encode = (mode: 'seq' | 'init', seq: number, offset = 0) =>
  Buffer.from(`${mode}:${seq}:${offset}`).toString('base64url')

export function listChanges(
  user: string,
  cursor: string | null,
  from: 'start' | 'now' | null,
  limit: number,
): ChangePage | 'invalid' | 'expired' {
  let offset = 0
  let snapshot = last
  if (cursor) {
    const m = /^(seq|init):(\d+):(\d+)$/.exec(Buffer.from(cursor, 'base64url').toString('utf8'))
    if (!m) return 'invalid'
    const seq = Number(m[2])
    // 목 서버를 초기화하면 순번이 0부터 다시 시작하므로 앞선 커서도 만료로 본다
    if (seq < first - 1 || seq > last) return 'expired'
    if (m[1] === 'seq') return changesAfter(user, seq, limit)
    snapshot = seq
    offset = Number(m[3])
  } else if (from === 'now') {
    return { changes: [], nextCursor: encode('seq', last), hasMore: false }
  }

  const all: { entity: Entity; id: string }[] = [
    ...[...store.trips.keys()].map((id) => ({ entity: 'trip' as const, id })),
    ...[...store.days.keys()].map((id) => ({ entity: 'trip_day' as const, id })),
    ...[...store.cards.keys()].map((id) => ({ entity: 'plan_card' as const, id })),
    ...[...store.checklists.keys()].map((id) => ({ entity: 'checklist' as const, id })),
    ...[...store.media.keys()].map((id) => ({ entity: 'media' as const, id })),
    ...[...store.albums.keys()].map((id) => ({ entity: 'album' as const, id })),
    { entity: 'user_settings', id: subOf(user) },
    { entity: 'household_settings', id: '1' },
    // 처음 받는 기기에는 상대의 개인 자료가 있다는 사실도 보내지 않는다
    ...LEDGER_KINDS.flatMap((kind) =>
      [...ledgerRows(kind).keys()]
        .filter((id) => currentRow(kind, id, user))
        .map((id) => ({ entity: kind, id })),
    ),
    ...PLACE_KINDS.flatMap((kind) =>
      [...placeRows(kind).keys()]
        .filter((id) => placeSyncRow(kind, id, user))
        .map((id) => ({ entity: kind, id })),
    ),
  ]
  const hasMore = offset + limit < all.length
  return {
    changes: all.slice(offset, offset + limit).map((x) => toChange(x, user)),
    nextCursor: hasMore ? encode('init', snapshot, offset + limit) : encode('seq', snapshot),
    hasMore,
  }
}

function changesAfter(user: string, seq: number, limit: number): ChangePage {
  const visible = log.filter((e) => e.seq > seq && (!e.user || e.user === user))
  const slice = visible.slice(0, limit)
  const hasMore = visible.length > limit
  // 같은 항목은 이 쪽의 마지막 줄만 보낸다
  const latest = new Map(slice.map((e) => [`${e.entity}:${e.id}`, e.seq]))
  return {
    changes: slice
      .filter((e) => latest.get(`${e.entity}:${e.id}`) === e.seq)
      .map((e) => toChange(e, user)),
    nextCursor: encode('seq', hasMore ? slice.at(-1)!.seq : last),
    hasMore,
  }
}
