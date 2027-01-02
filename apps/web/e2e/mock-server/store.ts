import { encodePolyline, type LngLat } from '../../src/lib/polyline'
import { seedLedger } from './ledger-seed'
import { seedPlaces, type WeekendSeed } from './places-seed'
import { SEED_CLIP, SEED_CLIP_MS, seedClip, seedName, seedOriginal } from './media-files'
import { PALETTES, sha256Hex } from './png'
import { nowIso, uuidv7 } from './util'

export type Rec = Record<string, any>

export interface MediaRecord {
  item: Rec
  /** 업로드로 들어온 원본. 시드 사진은 요청 때 생성한다 */
  bytes?: Buffer
  palette?: number
  /** 동영상 업로드가 함께 올린 포스터. 썸네일 주소는 이 이미지를 내보낸다 */
  posterBytes?: Buffer
  posterMime?: string
  /** 재생본, 미리보기, 모션 포토. 주소는 서버 주소를 뺀 값이다 */
  files?: Partial<Record<FileKind, MediaFile>>
  /** 문장 검색이 찾는 동영상 장면 */
  scenes?: { ms: number; text: string }[]
  /** 값이 같은 사진은 형식만 다른 사진이다 */
  duplicateKey?: string
  /** 여행에서 선명도가 낮은 사진 */
  blurry?: boolean
  backedUpAt?: string
  faceScore?: number
  /** 받은 파일의 SHA-256이 등록한 값과 다르다 */
  corrupt?: boolean
}

export type FileKind = 'playback' | 'preview' | 'motion'
export interface MediaFile {
  url: string
  mime: string
  size: number
  bytes?: Buffer
}

/** `/uploads`의 업로드 한 건 */
export interface Upload {
  id: string
  media_id: string
  role: 'original' | 'poster' | FileKind
  trip_id: string | null
  mime_type: string
  byte_size: number
  sha256_hex: string
  /** 올리는 기기가 읽은 촬영 정보. 요청 본문에서 위의 값을 뺀 나머지이다 */
  info: Rec
  skipped: boolean
  status: 'open' | 'completing' | 'done' | 'aborted'
  /** 주소 하나로 보내는 파일은 null이다 */
  part_size: number | null
  part_count: number
  parts: Map<number, { etag: string; bytes: Buffer }>
  created_by: string
  expires_at: string
}

/** 조각별 수신 횟수. 완료하거나 취소한 뒤에도 남는다 */
export interface PartLogEntry {
  uploadId: string
  mediaId: string
  role: Upload['role']
  number: number
  /** 200으로 받은 횟수. 2 이상이면 이미 보낸 조각을 다시 보낸 것이다 */
  received: number
  /** 403, 실패 주입, 크기 오류로 거절한 횟수 */
  rejected: number
}

export interface DownloadLogEntry {
  file_name: string
  names: string[]
  /** 끝까지 보냈으면 true */
  completed: boolean
}

export interface PendingUpload {
  tripId: string
  mediaId: string
  objectKey: string
  sha256: string
  mime: string
  size: number
  mediaType: string
  bytes?: Buffer
  /** 동영상 presign이 요청한 포스터 */
  poster?: { mime: string; size: number; objectKey: string; bytes?: Buffer }
}

export interface UploadLogEntry {
  mediaId: string
  /** 원본은 `media`이다 */
  kind: 'media' | 'poster' | FileKind
  /** `/uploads`로 올린 파일에만 있다 */
  uploadId?: string
  sha256Matches: boolean
  size: number
  mime?: string
  width?: number
  height?: number
}

/** 휴지통에 있는 여행과 함께 숨겨진 하위 자료 */
export interface TrashedTrip {
  trip: Rec
  deletedAt: number
  days: Map<string, Rec>
  cards: Map<string, Rec>
  media: Map<string, MediaRecord>
  checklists: Map<string, Rec>
}

/** 영수증 한 쪽. 예시 영수증은 원본이 없어 요청 때 그림을 만든다 */
export interface ReceiptFile {
  page: number
  mime_type: string
  byte_size: number
  sha256_hex: string
  width_px?: number
  height_px?: number
  /** 예시 그림에 그릴 품목 줄 수 */
  lines?: number
  bytes?: Buffer
}

export const store = {
  trips: new Map<string, Rec>(),
  days: new Map<string, Rec>(),
  cards: new Map<string, Rec>(),
  media: new Map<string, MediaRecord>(),
  /** 휴지통의 사진. 목록, 동기화, 장소, 거래는 `media`만 읽으므로 따로 거르지 않아도 된다 */
  mediaTrash: new Map<string, MediaRecord>(),
  /** `_media_ids`에는 휴지통의 사진도 남아 있어 되살리면 원래 자리에 다시 나온다 */
  albums: new Map<string, Rec>(),
  /** 공유 링크. 토큰은 SHA-256만 남긴다(`_token_hash`) */
  shares: new Map<string, Rec>(),
  uploads: new Map<string, Upload>(),
  checklists: new Map<string, Rec>(),
  /** 가구 설정은 한 행뿐이다. 변경 기록의 ID는 "1"이다 */
  household: {} as Rec,
  accounts: new Map<string, Rec>(),
  categories: new Map<string, Rec>(),
  merchants: new Map<string, Rec>(),
  rules: new Map<string, Rec>(),
  /** 공동·개인 거래와 휴지통의 거래. 기존 `/expenses`도 여기서 읽고 쓴다 */
  transactions: new Map<string, Rec>(),
  budgets: new Map<string, Rec>(),
  settlements: new Map<string, Rec>(),
  /** 고시일별 1엔의 가격. 주말은 없다 */
  fxRates: new Map<string, Record<string, string>>(),
  receiptScans: new Map<string, Rec>(),
  /** 스캔 ID별 파일 */
  receiptFiles: new Map<string, ReceiptFile[]>(),
  /** 품목은 `items`에 함께 둔다 */
  receipts: new Map<string, Rec>(),
  /** 장소 자료. `_in_use`가 참이어야 저장한 장소이다 */
  places: new Map<string, Rec>(),
  /** 장소 ID별 메모 */
  placeProfiles: new Map<string, Rec>(),
  visits: new Map<string, Rec>(),
  dishes: new Map<string, Rec>(),
  wishes: new Map<string, Rec>(),
  /** 기록 제외 구역. `_owner_sub`에게만 보인다 */
  zones: new Map<string, Rec>(),
  /** 추천에서 뺀 곳. `사용자:장소 ID`별 만료 시각(ms) */
  dismissed: new Map<string, number>(),
  weekendAreas: [] as WeekendSeed[],
  /** 좌표를 확실하게 찾지 못한 일정 카드 */
  cardsWithoutPlace: new Set<string>(),
  pending: new Map<string, PendingUpload>(),
  calendar: null as Rec | null,
  /** 서버가 발급한 캘린더 연결 state. 한 번만 쓸 수 있다 */
  calendarStates: new Map<string, { user: string; used: boolean }>(),
  /** 여정별 실패(dead) 작업 */
  failedJobs: new Map<string, Rec[]>(),
  retriedJobs: [] as string[],
  /** 여정별 하이라이트 사진 ID(선별 순서) */
  highlights: new Map<string, string[]>(),
  pushDevices: new Map<string, Rec>(),
  /** 사용자별 설정. 저장한 적이 없으면 기본값이다 */
  settings: new Map<string, Rec>(),
  trash: new Map<string, TrashedTrip>(),
  uploadLog: [] as UploadLogEntry[],
  partLog: new Map<string, PartLogEntry>(),
  /** `DELETE /uploads/{id}`를 받은 업로드. 받은 순서이며 되풀이한 요청도 남는다 */
  abortedUploads: [] as string[],
  downloadLog: [] as DownloadLogEntry[],
  /** 서버 공개 주소. 이벤트에 싣는 사진 주소를 절대 주소로 만든다 */
  origin: '',
}

const TZ_JP = 'Asia/Tokyo'

export { subOf } from './util'

export function settingsOf(user: string): Rec {
  return (
    store.settings.get(user) ?? {
      locale: 'ko',
      theme: 'system',
      hide_amounts: false,
      ledger_lock: false,
      quiet_from: null,
      quiet_to: null,
      notify: {},
      capture_packages: [],
      nearby_enabled: false,
      track_mode: 'off',
      version: 1,
    }
  )
}

/** 여행에 속한 행을 옮긴다. 서버는 휴지통으로 옮기거나 되돌릴 때 하위 자료의 버전을 올린다 */
function move<T extends object>(from: Map<string, T>, to: Map<string, T>, tripId: string): void {
  for (const [id, value] of [...from]) {
    const row: Rec = 'item' in value ? (value.item as Rec) : value
    if (row.trip_id !== tripId) continue
    row.version += 1
    from.delete(id)
    to.set(id, value)
  }
}

/**
 * 휴지통의 여행과 함께 숨기는 자료. 거래는 넣지 않는다. 여행을 지워도 쓴 돈은 월 합계에 남고 `trip_id`도 그대로이다.
 * 여행 예산은 여행이 있을 때만 보인다(`ledger.ts`의 `alive`).
 */
const TRIP_TABLES = ['days', 'cards', 'media', 'checklists'] as const

export function trashTrip(tripId: string): void {
  const trip = store.trips.get(tripId)!
  const t: TrashedTrip = {
    trip,
    deletedAt: Date.now(),
    days: new Map(),
    cards: new Map(),
    media: new Map(),
    checklists: new Map(),
  }
  for (const k of TRIP_TABLES)
    move<Rec>(store[k] as Map<string, Rec>, t[k] as Map<string, Rec>, tripId)
  trip.version += 1
  store.trips.delete(tripId)
  store.trash.set(tripId, t)
}

export function restoreTrip(tripId: string): void {
  const t = store.trash.get(tripId)!
  for (const k of TRIP_TABLES)
    move<Rec>(new Map(t[k] as Map<string, Rec>), store[k] as Map<string, Rec>, tripId)
  t.trip.version += 1
  t.trip.updated_at = nowIso()
  store.trips.set(tripId, t.trip)
  store.trash.delete(tripId)
}

export function dateInTz(d: Date, tz: string): string {
  const p = new Intl.DateTimeFormat('en-CA', {
    timeZone: tz,
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
  }).format(d)
  return p
}

export function addDays(date: string, n: number): string {
  const [y, m, d] = date.split('-').map(Number)
  const t = new Date(Date.UTC(y!, m! - 1, d! + n))
  return t.toISOString().slice(0, 10)
}

/** `YYYY-MM-DD`와 `HH:mm`(Asia/Tokyo)를 UTC ISO로 */
export function jstIso(date: string, hhmm: string): string {
  return new Date(`${date}T${hhmm}:00+09:00`).toISOString()
}

export function makeDays(tripId: string, start: string, end: string, labels: string[] = []): Rec[] {
  const out: Rec[] = []
  let d = start
  let n = 1
  while (d <= end) {
    const day: Rec = { id: uuidv7(), trip_id: tripId, day_number: n, travel_date: d, version: 1 }
    if (labels[n - 1]) day.region_label = labels[n - 1]
    out.push(day)
    d = addDays(d, 1)
    n++
  }
  return out
}

export function dayIdFor(tripId: string, date: string): string | null {
  for (const d of store.days.values())
    if (d.trip_id === tripId && d.travel_date === date) return d.id
  return null
}

export function buildCard(tripId: string, over: Rec): Rec {
  const t = nowIso()
  return {
    id: uuidv7(),
    trip_id: tripId,
    status: 'planned',
    timezone: TZ_JP,
    all_day: false,
    sort_order: 0,
    geofence_radius_m: 150,
    calendar_sync_on: false,
    alarm_minutes: [],
    created_by: 'seon',
    updated_by: 'seon',
    version: 1,
    created_at: t,
    updated_at: t,
    ...over,
  }
}

function addCard(c: Rec): Rec {
  store.cards.set(c.id, c)
  return c
}

const stations: Record<
  string,
  { name: string; local: string; lat: number; lng: number; country: 'KR' | 'JP' }
> = {
  shinjuku: { name: '신주쿠', local: '新宿', lat: 35.6896, lng: 139.7006, country: 'JP' },
  tokyo: { name: '도쿄', local: '東京', lat: 35.6812, lng: 139.7671, country: 'JP' },
  hakone: { name: '하코네유모토', local: '箱根湯本', lat: 35.2326, lng: 139.1074, country: 'JP' },
  shibuya: { name: '시부야', local: '渋谷', lat: 35.658, lng: 139.7016, country: 'JP' },
  odawara: { name: '오다와라', local: '小田原', lat: 35.2565, lng: 139.1553, country: 'JP' },
  seoul: { name: '서울역', local: '서울역', lat: 37.5547, lng: 126.9707, country: 'KR' },
  busan: { name: '부산역', local: '부산역', lat: 35.1151, lng: 129.0422, country: 'KR' },
  gangnam: { name: '강남역', local: '강남역', lat: 37.4979, lng: 127.0276, country: 'KR' },
}

export const STATION_KEYS = Object.keys(stations)
export const seedStations = (): string[] => STATION_KEYS

export function stationRec(key: string): Rec {
  const s = stations[key]!
  return {
    id: `st-${key}`,
    provider: s.country === 'JP' ? 'ekispert' : 'odsay',
    name: s.name,
    name_local: s.local,
    country_code: s.country,
    geom: { lat: s.lat, lng: s.lng },
  }
}

export function nearestStation(lat: number, lng: number, country: string): string {
  let best = ''
  let bd = Infinity
  for (const [k, s] of Object.entries(stations)) {
    if (s.country !== country) continue
    const d = (s.lat - lat) ** 2 + (s.lng - lng) ** 2
    if (d < bd) {
      bd = d
      best = k
    }
  }
  return best
}

export function routePolyline(a: LngLat, b: LngLat): string {
  const mid: LngLat = [(a[0] + b[0]) / 2 + 0.01, (a[1] + b[1]) / 2 - 0.006]
  return encodePolyline([a, mid, b])
}

interface PhotoSeed {
  dayOffset: number
  time: string
  w: number
  h: number
  palette: number
  place: string
  lat: number
  lng: number
  scene: string
  tags: string[]
  caption: string
  fav?: boolean
  burst?: 'primary' | 'member'
  card?: string
}

export function seed(): void {
  store.trips.clear()
  store.days.clear()
  store.cards.clear()
  store.media.clear()
  store.mediaTrash.clear()
  store.albums.clear()
  store.shares.clear()
  store.uploads.clear()
  store.partLog.clear()
  store.abortedUploads = []
  store.downloadLog = []
  store.checklists.clear()
  store.pending.clear()
  store.uploadLog = []
  store.calendar = null
  store.calendarStates.clear()
  store.failedJobs.clear()
  store.retriedJobs = []
  store.highlights.clear()
  store.pushDevices.clear()
  store.settings.clear()
  store.trash.clear()

  const now = new Date()
  const today = dateInTz(now, TZ_JP)
  const created = nowIso()

  // ───────── 진행 중 여정 ─────────
  const A = uuidv7()
  const aStart = addDays(today, -1)
  const aEnd = addDays(today, 3)
  store.trips.set(A, {
    id: A,
    title: '도쿄·하코네 가을',
    summary: null,
    countries: ['JP'],
    regions: ['도쿄', '하코네'],
    start_date: aStart,
    end_date: aEnd,
    timezone: TZ_JP,
    status: 'ongoing',
    budget_jpy: 300000,
    live_share_on: false,
    tags: ['가을'],
    created_by: 'seon',
    updated_by: 'seon',
    version: 1,
    created_at: created,
    updated_at: created,
  })
  for (const d of makeDays(A, aStart, aEnd, ['도쿄', '도쿄', '하코네', '하코네', '도쿄']))
    store.days.set(d.id, d)
  const day = (n: number) => dayIdFor(A, addDays(aStart, n - 1))!
  const sk = stations

  const hakoneLine = routePolyline(
    [sk.shinjuku!.lng, sk.shinjuku!.lat],
    [sk.hakone!.lng, sk.hakone!.lat],
  )
  const departAt = new Date(now.getTime() + 95 * 60_000)
  const arriveAt = new Date(departAt.getTime() + 85 * 60_000)

  const cards: Rec[] = [
    buildCard(A, {
      day_id: day(1),
      category: 'transit',
      status: 'completed',
      title: '인천 → 하네다',
      start_at: jstIso(aStart, '10:05'),
      end_at: jstIso(aStart, '12:25'),
      country_code: 'JP',
      place_name: '하네다공항 T3',
      geom: { lat: 35.5494, lng: 139.7798 },
      booking_ref: 'KE2111',
      alarm_minutes: [180],
      sort_order: 1,
      details: {
        category: 'transit',
        mode: 'flight',
        operator: '대한항공',
        train_or_flight_no: 'KE2111',
        dep_station: '인천공항 T2',
        arr_station: '하네다공항 T3',
      },
    }),
    buildCard(A, {
      day_id: day(1),
      category: 'lodging',
      status: 'confirmed',
      title: '신주쿠 그랑벨 호텔',
      start_at: jstIso(aStart, '15:00'),
      end_at: jstIso(addDays(aStart, 4), '11:00'),
      country_code: 'JP',
      place_name: 'Shinjuku Granbell Hotel',
      place_name_local: '新宿グランベルホテル',
      address: '東京都新宿区歌舞伎町2-14-1',
      geom: { lat: 35.697, lng: 139.704 },
      booking_ref: 'GB-88213',
      cost_amount: 128000,
      cost_currency: 'JPY',
      alarm_minutes: [60],
      sort_order: 2,
      details: {
        category: 'lodging',
        hotel_type: 'hotel',
        check_in_time: '15:00',
        check_out_time: '11:00',
        room_type: '더블',
        meal_plan: 'breakfast',
        phone: '+81-3-5155-2666',
        nights: 4,
      },
    }),
    buildCard(A, {
      day_id: day(1),
      category: 'etc',
      title: 'SIM·와이파이 수령',
      start_at: jstIso(aStart, '13:30'),
      country_code: 'JP',
      place_name: '하네다공항 1층 수령 카운터',
      geom: { lat: 35.5522, lng: 139.7797 },
      sort_order: 3,
      details: {
        category: 'etc',
        sub_type: 'sim_wifi',
        kv_items: [{ key: '예약번호', value: 'WF-20931' }],
      },
    }),
    buildCard(A, {
      day_id: dayIdFor(A, today)!,
      category: 'dining',
      title: '이치란 라멘 신주쿠',
      start_at: jstIso(today, '12:30'),
      country_code: 'JP',
      place_name: 'Ichiran Shinjuku',
      place_name_local: '一蘭 新宿中央東口店',
      address: '東京都新宿区新宿3-34-11',
      geom: { lat: 35.6909, lng: 139.7011 },
      alarm_minutes: [30],
      sort_order: 4,
      details: {
        category: 'dining',
        meal_slot: 'lunch',
        cuisine: '돈코츠 라멘',
        signature_menu: '라멘 +반숙 달걀',
      },
    }),
    buildCard(A, {
      // 출발 시각이 자정을 넘겨도(시험 시각에 따라) 오늘 일차에 둔다
      day_id: dayIdFor(A, today)!,
      category: 'transit',
      title: '신주쿠 → 하코네유모토',
      start_at: departAt.toISOString(),
      end_at: arriveAt.toISOString(),
      country_code: 'JP',
      place_name: '신주쿠역',
      geom: { lat: sk.shinjuku!.lat, lng: sk.shinjuku!.lng },
      external_provider: 'odpt',
      alarm_minutes: [60],
      sort_order: 5,
      details: {
        category: 'transit',
        mode: 'rail',
        operator: '小田急電鉄',
        line_name: '로망스카',
        train_or_flight_no: 'ロマンスカー 15',
        dep_station: '신주쿠',
        arr_station: '하코네유모토',
        dep_platform: '4',
        arr_platform: '2',
        seat_info: '3호차 7A·7B',
        ic_card_fare: 2470,
        transfer_count: 0,
        polyline: hakoneLine,
        delay_status: '5분 지연',
      },
    }),
    buildCard(A, {
      day_id: dayIdFor(A, today)!,
      category: 'schedule',
      status: 'confirmed',
      title: '시부야 스카이 전망',
      start_at: jstIso(today, '17:30'),
      country_code: 'JP',
      place_name: 'Shibuya Sky',
      place_name_local: 'SHIBUYA SKY',
      address: '東京都渋谷区渋谷2-24-12',
      geom: { lat: 35.6585, lng: 139.7022 },
      cost_amount: 2200,
      cost_currency: 'JPY',
      alarm_minutes: [30],
      sort_order: 6,
      details: {
        category: 'schedule',
        activity_type: '전망대',
        opening_hours: '10:00-22:30',
        admission_fee: 2200,
      },
    }),
    buildCard(A, {
      day_id: day(3),
      category: 'schedule',
      title: '오와쿠다니 산책',
      start_at: jstIso(addDays(aStart, 2), '10:00'),
      country_code: 'JP',
      place_name: 'Owakudani',
      place_name_local: '大涌谷',
      geom: { lat: 35.2431, lng: 139.02 },
      sort_order: 7,
      details: { category: 'schedule', activity_type: '산책', opening_hours: '09:00-16:30' },
    }),
    buildCard(A, {
      day_id: day(3),
      category: 'lodging',
      title: '하코네 유모토 료칸',
      start_at: jstIso(addDays(aStart, 2), '15:00'),
      end_at: jstIso(addDays(aStart, 3), '10:00'),
      country_code: 'JP',
      place_name: 'Hakone Yumoto Ryokan',
      place_name_local: '箱根湯本旅館',
      geom: { lat: 35.2336, lng: 139.1037 },
      sort_order: 8,
      details: {
        category: 'lodging',
        hotel_type: 'ryokan',
        check_in_time: '15:00',
        check_out_time: '10:00',
        meal_plan: 'half_board',
        onsen_hours: '06:00-24:00',
        nights: 1,
      },
    }),
    buildCard(A, {
      day_id: null,
      category: 'visit_candidate',
      status: 'candidate',
      title: '센소지',
      country_code: 'JP',
      place_name: 'Senso-ji',
      place_name_local: '浅草寺',
      address: '東京都台東区浅草2-3-1',
      geom: { lat: 35.7148, lng: 139.7967 },
      sort_order: 9,
      details: {
        category: 'visit_candidate',
        priority: 'must',
        recommended_time_of_day: '오전',
        estimated_stay_min: 90,
        reason_memo: '나카미세 거리 간식',
      },
    }),
    buildCard(A, {
      day_id: null,
      category: 'visit_candidate',
      status: 'candidate',
      title: '츠키지 장외시장',
      country_code: 'JP',
      place_name: 'Tsukiji Outer Market',
      place_name_local: '築地場外市場',
      geom: { lat: 35.6655, lng: 139.7707 },
      sort_order: 10,
      details: { category: 'visit_candidate', priority: 'want', estimated_stay_min: 60 },
    }),
    buildCard(A, {
      day_id: null,
      category: 'visit_candidate',
      status: 'candidate',
      title: 'teamLab Planets',
      country_code: 'JP',
      place_name: 'teamLab Planets',
      geom: { lat: 35.649, lng: 139.7897 },
      sort_order: 11,
      details: { category: 'visit_candidate', priority: 'optional', estimated_stay_min: 120 },
    }),
  ]
  for (const c of cards) addCard(c)

  const lodging = cards[1]!
  const photos: PhotoSeed[] = [
    {
      dayOffset: 0,
      time: '15:40',
      w: 1600,
      h: 1200,
      palette: 3,
      place: '신주쿠',
      lat: 35.6938,
      lng: 139.7034,
      scene: 'architecture',
      tags: ['호텔', '로비'],
      caption: '호텔 로비',
      card: lodging.id,
    },
    {
      dayOffset: 0,
      time: '19:10',
      w: 1200,
      h: 1600,
      palette: 4,
      place: '신주쿠',
      lat: 35.6938,
      lng: 139.7034,
      scene: 'night',
      tags: ['야경', '네온'],
      caption: '가부키초 밤거리',
      fav: true,
    },
    {
      dayOffset: 0,
      time: '20:05',
      w: 1600,
      h: 900,
      palette: 0,
      place: '신주쿠',
      lat: 35.6909,
      lng: 139.7011,
      scene: 'food',
      tags: ['라멘', '맛집'],
      caption: '라멘 한 그릇',
    },
    {
      dayOffset: 1,
      time: '09:30',
      w: 1200,
      h: 1200,
      palette: 5,
      place: '아사쿠사',
      lat: 35.7148,
      lng: 139.7967,
      scene: 'scenery',
      tags: ['사찰', '가을'],
      caption: '센소지 경내',
      burst: 'primary',
    },
    {
      dayOffset: 1,
      time: '09:30',
      w: 1200,
      h: 1200,
      palette: 5,
      place: '아사쿠사',
      lat: 35.7148,
      lng: 139.7967,
      scene: 'scenery',
      tags: ['사찰', '가을'],
      caption: '센소지 경내',
      burst: 'member',
    },
    {
      dayOffset: 1,
      time: '11:20',
      w: 1600,
      h: 1067,
      palette: 1,
      place: '아사쿠사',
      lat: 35.7119,
      lng: 139.7963,
      scene: 'food',
      tags: ['간식', '디저트'],
      caption: '나카미세 간식',
    },
    {
      dayOffset: 1,
      time: '17:45',
      w: 1600,
      h: 900,
      palette: 2,
      place: '시부야',
      lat: 35.6585,
      lng: 139.7022,
      scene: 'scenery',
      tags: ['전망', '석양'],
      caption: '전망대 석양',
      fav: true,
    },
    {
      dayOffset: 1,
      time: '18:20',
      w: 1067,
      h: 1600,
      palette: 0,
      place: '시부야',
      lat: 35.6595,
      lng: 139.7005,
      scene: 'portrait',
      tags: ['인물', '스크램블'],
      caption: '교차로에서',
    },
    {
      dayOffset: 2,
      time: '10:30',
      w: 1600,
      h: 1067,
      palette: 5,
      place: '하코네',
      lat: 35.2431,
      lng: 139.02,
      scene: 'scenery',
      tags: ['화산', '풍경'],
      caption: '오와쿠다니',
    },
  ]
  let burst: string | undefined
  const aPhotoIds: string[] = []
  for (const p of photos) {
    const id = uuidv7()
    aPhotoIds.push(id)
    const date = addDays(aStart, p.dayOffset)
    if (p.burst === 'primary') burst = uuidv7()
    putPhoto(
      A,
      id,
      {
        day_id: dayIdFor(A, date) ?? undefined,
        card_id: p.card,
        is_favorite: !!p.fav,
        taken_at: jstIso(date, p.time),
        taken_tz: TZ_JP,
        geom: { lat: p.lat, lng: p.lng },
        place_label: p.place,
        width_px: p.w,
        height_px: p.h,
        ai_status: 'done',
        ai_scene: p.scene,
        ai_tags: p.tags,
        ai_caption: p.caption,
        ai_score: 0.6 + (p.fav ? 0.3 : 0.05),
        ...(p.burst ? { burst_group_id: burst, is_group_primary: p.burst === 'primary' } : {}),
      },
      p.palette,
    )
  }
  // 동영상: 원본은 실제 재생 가능한 webm, 썸네일은 포스터 이미지를 대신하는 시드 PNG
  const videoDate = addDays(aStart, 1)
  const videoId = uuidv7()
  // 시험이 같은 `clip.webm`을 올려도 중복이 되지 않도록 사진 번호를 넣은 파일을 쓴다
  const clip = seedClip(videoId)
  putPhoto(
    A,
    videoId,
    {
      media_type: 'video',
      mime_type: 'video/webm',
      byte_size: clip.length,
      sha256_hex: sha256Hex(clip),
      original_url: `/files/seed-clip.webm?id=${videoId}`,
      original_name: 'VID_0001.webm',
      duration_ms: SEED_CLIP_MS,
      day_id: dayIdFor(A, videoDate) ?? undefined,
      taken_at: jstIso(videoDate, '12:20'),
      taken_tz: TZ_JP,
      geom: { lat: 35.6702, lng: 139.7027 },
      place_label: '하라주쿠',
      width_px: 640,
      height_px: 360,
      ai_status: 'done',
      ai_scene: 'scenery',
      ai_tags: ['영상', '거리'],
      ai_caption: '다케시타 거리 영상',
      ai_score: 0.4,
    },
    4,
  )
  addSeedPlayback(store.media.get(videoId)!, ['골목 입구', '크레페 가게'])
  // 하이라이트는 서버가 정한 순서대로 내려온다(촬영 순서와 다르게 둔다)
  store.highlights.set(A, [aPhotoIds[3]!, aPhotoIds[0]!, aPhotoIds[5]!])
  // 자동 재시도가 끝난 작업
  const jobAt = (minAgo: number) => new Date(Date.now() - minAgo * 60_000).toISOString()
  store.failedJobs.set(A, [
    {
      id: uuidv7(),
      jobType: 'media.analyze',
      reason: 'PROVIDER_UNAVAILABLE',
      attempts: 6,
      updatedAt: jobAt(25),
    },
    {
      id: uuidv7(),
      jobType: 'calendar.sync_card',
      reason: 'RATE_LIMITED',
      attempts: 6,
      updatedAt: jobAt(70),
    },
  ])

  const voucherId = uuidv7()
  putPhoto(
    A,
    voucherId,
    {
      card_id: lodging.id,
      media_type: 'voucher',
      width_px: 1200,
      height_px: 1600,
      ai_status: 'done',
      taken_at: jstIso(aStart, '08:00'),
      taken_tz: TZ_JP,
    },
    3,
  )

  // ───────── 예정 여정 ─────────
  const B = uuidv7()
  store.trips.set(B, {
    id: B,
    title: '교토·오사카 봄',
    countries: ['JP'],
    regions: ['교토', '오사카'],
    start_date: '2027-03-26',
    end_date: '2027-03-30',
    timezone: TZ_JP,
    status: 'planning',
    live_share_on: false,
    tags: [],
    created_by: 'kkogu',
    updated_by: 'kkogu',
    version: 1,
    created_at: created,
    updated_at: created,
  })
  for (const d of makeDays(B, '2027-03-26', '2027-03-30')) store.days.set(d.id, d)
  addCard(
    buildCard(B, {
      day_id: null,
      category: 'visit_candidate',
      status: 'candidate',
      title: '후시미 이나리 신사',
      country_code: 'JP',
      geom: { lat: 34.9671, lng: 135.7727 },
      created_by: 'kkogu',
      updated_by: 'kkogu',
      details: { category: 'visit_candidate', priority: 'must' },
    }),
  )

  // ───────── 종료된 여정(아카이브) ─────────
  const C = uuidv7()
  store.trips.set(C, {
    id: C,
    title: '제주 가을',
    countries: ['KR'],
    regions: ['제주'],
    start_date: '2025-10-10',
    end_date: '2025-10-13',
    timezone: 'Asia/Seoul',
    status: 'completed',
    live_share_on: false,
    tags: ['국내'],
    created_by: 'seon',
    updated_by: 'seon',
    version: 1,
    created_at: created,
    updated_at: created,
  })
  for (const d of makeDays(C, '2025-10-10', '2025-10-13')) store.days.set(d.id, d)
  const jeju: [number, number, number, number, string, string][] = [
    [1600, 1067, 0, 0, '성산', 'scenery'],
    [1067, 1600, 5, 1, '협재', 'scenery'],
    [1200, 1200, 3, 2, '제주시', 'food'],
    [1600, 900, 2, 3, '서귀포', 'scenery'],
  ]
  const jejuIds: string[] = []
  jeju.forEach(([w, h, pal, off, place, scene], i) => {
    const date = addDays('2025-10-10', off)
    const jejuId = uuidv7()
    jejuIds.push(jejuId)
    putPhoto(
      C,
      jejuId,
      {
        day_id: dayIdFor(C, date) ?? undefined,
        taken_at: new Date(`${date}T1${i}:00:00+09:00`).toISOString(),
        taken_tz: 'Asia/Seoul',
        geom: { lat: 33.4 + i * 0.03, lng: 126.5 + i * 0.05 },
        place_label: place,
        width_px: w,
        height_px: h,
        ai_status: 'done',
        ai_scene: scene,
        ai_tags: [place],
        ai_caption: `${place} 풍경`,
        ai_score: 0.7,
      },
      pal,
    )
  })
  store.highlights.set(C, [jejuIds[2]!, jejuIds[1]!])

  // ───────── 체크리스트 ─────────
  const checks: [string, string, boolean][] = [
    ['packing', '여권', true],
    ['packing', '충전기·어댑터', false],
    ['booking', '로망스카 좌석 예약', true],
    ['todo', '스이카 앱 설정', false],
  ]
  checks.forEach(([group, title, done], i) => {
    const c = {
      id: uuidv7(),
      trip_id: A,
      group_name: group,
      title,
      is_checked: done,
      sort_order: i + 1,
      updated_by: 'seon',
      updated_at: nowIso(),
      version: 1,
    }
    store.checklists.set(c.id, c)
  })

  seedLedger({ ongoing: A, past: C, today })
  // 거래에 방문을 연결하므로 가계부 다음에 만든다
  seedPlaces({ ongoing: A, planned: B, past: C, today })
  for (const v of store.visits.values())
    for (const id of v._media_ids) store.media.get(id)!.item.visit_id = v.id
  const copiedAt = new Date(now.getTime() - 3600_000).toISOString()
  for (const rec of store.media.values()) rec.backedUpAt = copiedAt
}

/** 예시 동영상의 재생본. 장면은 1초 간격이다 */
export function addSeedPlayback(rec: MediaRecord, scenes: string[]): void {
  const clip = { url: '/files/seed-clip.webm', mime: 'video/webm', size: SEED_CLIP.length }
  rec.files = { playback: clip, preview: clip }
  rec.scenes = scenes.map((text, i) => ({ ms: i * 1000, text }))
  refreshVariants(rec)
}

/** 썸네일이나 파일이 바뀐 뒤 `variants`를 다시 만든다. 썸네일의 크기는 어림한 값이다 */
export function refreshVariants(rec: MediaRecord): void {
  const m = rec.item
  const thumbMime =
    rec.posterMime ?? (rec.bytes && m.media_type !== 'video' ? m.mime_type : 'image/png')
  const thumb = (kind: string, url: unknown, byte_size: number) =>
    url ? [{ kind, url, mime_type: thumbMime, byte_size }] : []
  m.variants = [
    ...thumb('sm', m.thumb_sm_url, 20_000),
    ...thumb('lg', m.thumb_lg_url, 90_000),
    ...(m.media_type === 'video' ? thumb('poster', m.thumb_lg_url, 90_000) : []),
    ...Object.entries(rec.files ?? {}).map(([kind, f]) => ({
      kind,
      url: f.url,
      mime_type: f.mime,
      byte_size: f.size,
    })),
  ]
}

export function putPhoto(tripId: string | null, id: string, over: Rec, palette: number): Rec {
  const w = over.width_px ?? 1200
  const h = over.height_px ?? 800
  const image = { id, palette, w, h }
  const url = `/files/${seedName(image)}`
  // 예시 사진은 원본 주소가 내보내는 파일의 실제 SHA-256과 크기를 쓴다
  const original = over.sha256_hex ? null : seedOriginal(image)
  const number = String(store.media.size + 1).padStart(4, '0')
  const item: Rec = {
    id,
    trip_id: tripId,
    uploader_sub: 'mock-sub-seon',
    media_type: 'photo',
    original_url: url,
    thumb_sm_url: `${url}?s=sm`,
    thumb_lg_url: `${url}?s=lg`,
    sha256_hex: original && sha256Hex(original),
    mime_type: 'image/png',
    byte_size: original?.length ?? 0,
    original_name: `IMG_${number}.png`,
    original_state: 'stored',
    processing_status: 'ready',
    is_motion_photo: false,
    primary_locked: false,
    ai_status: 'pending',
    ai_tags: [],
    is_group_primary: true,
    is_favorite: false,
    created_at: nowIso(),
    version: 1,
    ...over,
  }
  item.taken_on ??= item.taken_at && dateInTz(new Date(item.taken_at), item.taken_tz ?? TZ_JP)
  const rec: MediaRecord = { item, palette }
  store.media.set(id, rec)
  refreshVariants(rec)
  return item
}

/** 시드 사진 주소는 서버 주소를 모르는 채로 만들어 두고, 응답 직전에 접두어를 붙인다 */
export function withOrigin(item: Rec, origin: string): Rec {
  const fix = (u: unknown) => (typeof u === 'string' && u.startsWith('/') ? `${origin}${u}` : u)
  return {
    ...item,
    original_url: fix(item.original_url),
    thumb_sm_url: fix(item.thumb_sm_url),
    thumb_lg_url: fix(item.thumb_lg_url),
    variants: item.variants?.map((v: Rec) => ({ ...v, url: fix(v.url) })),
  }
}

export const palettes = PALETTES
