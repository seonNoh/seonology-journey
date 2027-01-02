import type { QueryClient, QueryKey } from '@tanstack/react-query'
import { env } from '@/lib/env'
import { getAccessToken } from './auth'
import { api, ApiError, unwrap } from './client'
import { qk, qkAll } from './keys'
import { albumMediaKeys, applyMediaChanges, mediaRelatedKeys } from './mediaCache'
import type {
  Checklist,
  MediaItem,
  PlaceDetail,
  PlanCard,
  SyncChange,
  SyncPage,
  SyncWsMessage,
  TripDetail,
} from './types'

/** 첫 화면을 그린 뒤에 받는다. `sync.ts`가 import()로 부르므로 다른 파일에서 정적으로 가져오지 않는다 */

/** 서버가 접속 토큰의 exp 시각에 닫을 때 쓰는 종료 코드 */
const CLOSE_TOKEN_EXPIRED = 4401
/** 4401 직후 바로 다시 연결하는 것은 이 간격마다 한 번까지만 허용한다(반복 종료로 인한 폭주 방지) */
const MIN_IMMEDIATE_GAP_MS = 3_000
const MIN_BACKOFF_MS = 1_000
const MAX_BACKOFF_MS = 30_000

const backoff = (attempt: number) => Math.min(MIN_BACKOFF_MS * 2 ** attempt, MAX_BACKOFF_MS)

/* ───────── 변경 → 조회 키 ───────── */

/** `[종류, 여행 ID]` 키의 캐시에서 조건에 맞는 자료를 가진 여행을 찾는다 */
function findTripId<T>(
  qc: QueryClient,
  prefix: QueryKey,
  match: (data: T) => boolean,
): string | undefined {
  for (const [key, data] of qc.getQueriesData<T>({ queryKey: prefix }))
    if (data !== undefined && match(data)) return key[1] as string
  return undefined
}

/**
 * 이 변경이 담긴 장소 상세. 상세는 읽을 때마다 Google 하루 한도를 쓰므로 관계없는 장소는 다시 읽지 않는다.
 * 본문이 없는 삭제를 캐시에서도 찾지 못하면 모든 상세를 무효화한다.
 */
function placeDetailKeys(
  qc: QueryClient,
  change: SyncChange,
  match: (detail: PlaceDetail) => boolean,
): QueryKey[] {
  const ids = new Set<string>()
  if (typeof change.data?.place_id === 'string') ids.add(change.data.place_id)
  // 방문의 장소가 바뀌면 옛 장소의 상세도 다시 읽는다
  for (const [, detail] of qc.getQueriesData<PlaceDetail>({ queryKey: qkAll.placeDetails }))
    if (detail && match(detail)) ids.add(detail.place.id)
  if (ids.size === 0 && !change.data) return [qkAll.placeDetails]
  return [...ids].map(qk.place)
}

/**
 * 변경 하나가 무효화할 조회 키. `delete`에는 본문이 없으므로 캐시에서 여행을 찾고,
 * 찾지 못하면 그 종류의 모든 조회를 무효화한다.
 */
export function keysForChange(qc: QueryClient, change: SyncChange): QueryKey[] {
  const { entity, id } = change
  const tripId = typeof change.data?.trip_id === 'string' ? change.data.trip_id : undefined
  const hasId = (list: { id: string }[]) => list.some((x) => x.id === id)
  switch (entity) {
    case 'trip':
      return [qk.trips, qk.trip(id)]
    case 'trip_day': {
      const trip = tripId ?? findTripId<TripDetail>(qc, qkAll.trip, (d) => hasId(d.days))
      return [trip ? qk.trip(trip) : qkAll.trip]
    }
    case 'plan_card': {
      const trip = tripId ?? findTripId<PlanCard[]>(qc, qkAll.cards, hasId)
      return trip ? [qk.cards(trip), qk.cardCount(trip)] : [qkAll.cards, qkAll.cardCount]
    }
    case 'checklist': {
      const trip = tripId ?? findTripId<Checklist[]>(qc, qkAll.checklists, hasId)
      return [trip ? qk.checklists(trip) : qkAll.checklists]
    }
    case 'media':
      // 목록은 mediaChanges가 바뀐 사진만 고친다
      return [qk.mediaDetail(id), ...mediaRelatedKeys(tripId)]
    case 'album':
      return [qk.albums, ...albumMediaKeys(qc, id)]
    case 'user_settings':
      return [qk.settings]
    case 'transaction':
      // 공동에서 개인으로 바뀐 거래는 상대에게 본문 없는 삭제로 온다. 여행을 찾지 않고 모두 다시 읽는다
      // 사진의 상세에는 연결한 거래가 있다
      return [qk.ledger, qkAll.review, qkAll.expenses, qkAll.mediaDetails]
    case 'receipt':
    case 'receipt_scan':
      // 월 요약에는 확인할 건수가 있다
      return [qk.receipts, qkAll.receiptScan, qkAll.review, qkAll.priceHistory, qkAll.ledgerSummary]
    case 'budget':
      return [qkAll.budgets, qkAll.ledgerSummary, qkAll.tripLedger]
    case 'account':
      return [qkAll.accounts, qk.transactions]
    case 'category':
      return [qk.ledgerCategories, qk.transactions]
    case 'merchant':
      return [qkAll.merchants, qk.transactions]
    case 'category_rule':
      return [qk.categoryRules, qk.transactions]
    case 'household_settings':
      return [qk.household, qkAll.ledgerSummary, qkAll.settlement]
    case 'place':
      return [qkAll.placeLists, qk.place(id), qk.visits, qk.discover]
    case 'place_profile':
      return [qkAll.placeLists, qk.place(id), qk.discover]
    case 'visit':
      return [
        qkAll.placeLists,
        ...placeDetailKeys(qc, change, (d) => hasId(d.visits)),
        qk.visits,
        qkAll.visitedAreas,
        qkAll.review,
        qk.discover,
      ]
    case 'visit_dish': {
      const visitId = change.data?.visit_id
      return [
        ...placeDetailKeys(qc, change, (d) =>
          d.visits.some((v) => v.id === visitId || hasId(v.dishes)),
        ),
        qk.visits,
      ]
    }
    case 'wish_place':
      return [
        qkAll.placeLists,
        ...placeDetailKeys(qc, change, (d) => d.wish?.id === id),
        qk.wishes,
        qk.discover,
      ]
    case 'private_zone':
      return [qk.privateZones]
    default:
      // 알림함, 준비물 틀, 뒤 단계의 항목은 화면이 없다
      return []
  }
}

/** 바뀐 사진. 같은 사진이 여러 번 바뀌었으면 마지막 값만 남는다 */
function mediaChanges(changes: SyncChange[]): Map<string, MediaItem | null> {
  const media = new Map<string, MediaItem | null>()
  for (const { entity, id, op, data } of changes) {
    if (entity !== 'media') continue
    if (op === 'delete') media.set(id, null)
    // 본문은 GET /media의 항목과 같은 형식이다
    else if (data) media.set(id, data as unknown as MediaItem)
  }
  return media
}

export function invalidateForChanges(qc: QueryClient, changes: SyncChange[]): void {
  const keys = new Map<string, QueryKey>()
  const add = (key: QueryKey) => keys.set(JSON.stringify(key), key)
  applyMediaChanges(qc, mediaChanges(changes)).forEach(add)
  for (const change of changes) keysForChange(qc, change).forEach(add)
  for (const queryKey of keys.values()) void qc.invalidateQueries({ queryKey })
}

/* ───────── 연결 ───────── */

const fetchChanges = (query: { from: 'now' } | { cursor: string }): Promise<SyncPage> =>
  unwrap(api.GET('/api/v1/sync/changes', { params: { query } }))

export interface SyncClient {
  start: () => void
  stop: () => void
}

export interface SyncOptions {
  /** 이 기기의 푸시 등록 ID. 서버는 접속 중인 기기에 푸시를 보내지 않는다 */
  deviceId?: () => string | null | undefined
  /** 이 파일을 늦게 받았는지. 그동안의 변경은 받을 수 없으므로 첫 커서를 받은 뒤 모든 조회를 다시 읽는다 */
  late?: boolean
}

/**
 * `/ws/v1/sync`의 신호를 받아 `/sync/changes`로 바뀐 조회만 다시 읽게 한다.
 *
 * 서버는 연결 직후 아무것도 보내지 않으므로, 끊긴 동안의 변경은 연결이 열릴 때마다 직접 받아야 알 수 있다.
 * 커서는 메모리에만 둔다. 새로 연 화면은 모든 조회를 새로 읽으므로 그 시점(`from=now`)부터 받으면 된다.
 */
export function createSyncClient(qc: QueryClient, options: SyncOptions = {}): SyncClient {
  let disposed = true
  let ws: WebSocket | null = null
  let cursor: string | null = null

  let attempt = 0
  let lastImmediate = -Infinity
  /** 열리지 못한 연결 때문에 토큰을 강제로 갱신했는지. 연결이 열리면 되돌린다 */
  let forcedAfterRefusal = false
  let connectTimer: ReturnType<typeof setTimeout> | undefined

  let running = false
  let again = false
  let catchUpAttempt = 0
  let catchUpTimer: ReturnType<typeof setTimeout> | undefined

  async function catchUp(): Promise<void> {
    while (cursor !== null && !disposed) {
      let page: SyncPage
      try {
        page = await fetchChanges({ cursor })
      } catch (e) {
        if (!(e instanceof ApiError && e.code === 'CURSOR_EXPIRED')) throw e
        // 새 커서를 먼저 받아야 전체를 다시 읽는 동안의 변경을 놓치지 않는다
        const { nextCursor } = await fetchChanges({ from: 'now' })
        if (disposed) return
        cursor = nextCursor
        void qc.invalidateQueries()
        return
      }
      if (disposed) return
      invalidateForChanges(qc, page.changes)
      const advanced = page.nextCursor !== cursor
      cursor = page.nextCursor
      if (!page.hasMore || !advanced) return
    }
  }

  /** 한 번에 하나만 실행한다. 실행 중에 온 신호는 몇 개이든 끝난 뒤 한 번만 더 받는다 */
  async function requestCatchUp(): Promise<void> {
    if (running) {
      again = true
      return
    }
    running = true
    clearTimeout(catchUpTimer)
    try {
      do {
        again = false
        await catchUp()
      } while (again && !disposed)
      catchUpAttempt = 0
    } catch {
      // 신호가 다시 오지 않아도 이번 변경을 받도록 다시 시도한다
      if (!disposed)
        catchUpTimer = setTimeout(() => void requestCatchUp(), backoff(catchUpAttempt++))
    } finally {
      running = false
    }
  }

  function reconnectLater(forceToken = false): void {
    if (disposed) return
    clearTimeout(connectTimer)
    connectTimer = setTimeout(() => void connect(forceToken), backoff(attempt++))
  }

  async function connect(forceToken = false): Promise<void> {
    let token: string | undefined
    try {
      token = await getAccessToken(forceToken)
      if (token && cursor === null && !disposed) {
        cursor = (await fetchChanges({ from: 'now' })).nextCursor
        if (options.late && !disposed) void qc.invalidateQueries()
      }
    } catch {
      token = undefined
    }
    if (disposed) return
    // 토큰이나 커서를 받지 못해도 끝내지 않고 다시 연결한다
    if (!token || cursor === null) return reconnectLater(forceToken)

    // 서버는 등록이 지워진 기기의 연결을 거부한다. 실패한 다음 시도는 기기 ID 없이 연결한다
    const deviceId = attempt % 2 === 0 ? options.deviceId?.() : null
    const query = deviceId ? `?deviceId=${encodeURIComponent(deviceId)}` : ''
    const socket = new WebSocket(`${env.wsBase}/ws/v1/sync${query}`, ['bearer', token])
    ws = socket
    let opened = false

    socket.onopen = () => {
      if (disposed) return
      opened = true
      attempt = 0
      forcedAfterRefusal = false
      void requestCatchUp()
    }
    socket.onmessage = (ev) => {
      if (disposed) return
      try {
        const message = JSON.parse(String(ev.data)) as SyncWsMessage
        if (message.type === 'sync.changed') void requestCatchUp()
      } catch {
        /* 형식이 맞지 않는 메시지는 버린다 */
      }
    }
    socket.onerror = () => socket.close()
    socket.onclose = (ev) => {
      if (ws === socket) ws = null
      if (disposed) return
      if (ev.code === CLOSE_TOKEN_EXPIRED) {
        if (Date.now() - lastImmediate <= MIN_IMMEDIATE_GAP_MS) return reconnectLater(true)
        lastImmediate = Date.now()
        attempt = 0
        void connect(true)
        return
      }
      // 인증에 실패한 핸드셰이크도 1006으로만 보인다. 열리지 못했으면 한 번은 토큰을 강제로 갱신한다
      const force = !opened && !forcedAfterRefusal
      if (force) forcedAfterRefusal = true
      reconnectLater(force)
    }
  }

  return {
    start() {
      if (!disposed) return
      disposed = false
      void connect()
    },
    stop() {
      disposed = true
      clearTimeout(connectTimer)
      clearTimeout(catchUpTimer)
      const socket = ws
      ws = null
      socket?.close()
    },
  }
}
