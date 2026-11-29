import type {
  CardCategory,
  CardDetails,
  CardStatus,
  Coordinates,
  CountryCode,
  PlanCard,
  PlanCardCreateRequest,
  PlanCardPatchRequest,
  VoucherDraft,
} from '@/api/types'
import { defaultAlarmMinutes, requiresDay } from '@/lib/cardMeta'
import { isoToZonedLocal, zonedLocalToIso } from '@/lib/format'

export type FieldKind = 'text' | 'number' | 'url' | 'time' | 'select'

export interface FieldDef {
  key: string
  kind: FieldKind
  options?: readonly string[]
}

const TRANSIT_MODES = [
  'rail',
  'shinkansen',
  'subway',
  'bus',
  'flight',
  'ferry',
  'taxi',
  'car',
  'walk',
] as const

/** 설계서 5.3 카테고리별 `details` 주요 필드 */
export const DETAIL_FIELDS: Record<CardCategory, FieldDef[]> = {
  schedule: [
    { key: 'activity_type', kind: 'text' },
    { key: 'opening_hours', kind: 'text' },
    { key: 'admission_fee', kind: 'number' },
    { key: 'dress_or_prep_note', kind: 'text' },
  ],
  transit: [
    { key: 'mode', kind: 'select', options: TRANSIT_MODES },
    { key: 'operator', kind: 'text' },
    { key: 'line_name', kind: 'text' },
    { key: 'train_or_flight_no', kind: 'text' },
    { key: 'dep_station', kind: 'text' },
    { key: 'arr_station', kind: 'text' },
    { key: 'dep_platform', kind: 'text' },
    { key: 'arr_platform', kind: 'text' },
    { key: 'seat_info', kind: 'text' },
    { key: 'ic_card_fare', kind: 'number' },
    { key: 'transfer_count', kind: 'number' },
  ],
  lodging: [
    { key: 'hotel_type', kind: 'select', options: ['hotel', 'ryokan', 'pension', 'airbnb'] },
    { key: 'check_in_time', kind: 'time' },
    { key: 'check_out_time', kind: 'time' },
    { key: 'room_type', kind: 'text' },
    { key: 'meal_plan', kind: 'select', options: ['breakfast', 'half_board', 'none'] },
    { key: 'onsen_hours', kind: 'text' },
    { key: 'phone', kind: 'text' },
    { key: 'pin_or_access_code', kind: 'text' },
    { key: 'nights', kind: 'number' },
  ],
  dining: [
    { key: 'meal_slot', kind: 'select', options: ['breakfast', 'lunch', 'dinner', 'cafe'] },
    { key: 'cuisine', kind: 'text' },
    { key: 'signature_menu', kind: 'text' },
    { key: 'reservation_url', kind: 'url' },
    { key: 'tablelog_or_naver_rating', kind: 'number' },
    { key: 'business_hours', kind: 'text' },
  ],
  visit_candidate: [
    { key: 'priority', kind: 'select', options: ['must', 'want', 'optional'] },
    { key: 'recommended_time_of_day', kind: 'text' },
    { key: 'estimated_stay_min', kind: 'number' },
    { key: 'source_url', kind: 'url' },
    { key: 'reason_memo', kind: 'text' },
  ],
  etc: [
    {
      key: 'sub_type',
      kind: 'select',
      options: ['luggage', 'sim_wifi', 'insurance', 'exchange', 'memo'],
    },
    { key: 'reference_url', kind: 'url' },
  ],
}

export interface KvRow {
  key: string
  value: string
}

export interface CardForm {
  category: CardCategory
  status: CardStatus
  title: string
  subtitle: string
  dayId: string
  start: string
  end: string
  allDay: boolean
  placeName: string
  placeNameLocal: string
  address: string
  countryCode: CountryCode | ''
  geom: Coordinates | null
  externalProvider: string
  externalPlaceId: string
  costAmount: string
  costCurrency: string
  bookingRef: string
  notes: string
  calendarSyncOn: boolean
  alarmMinutes: string
  details: Record<string, string>
  kv: KvRow[]
  /** 폼이 다루지 않는 상세 값(경로 폴리라인, 구간 목록 등)은 그대로 보존한다 */
  extra: Record<string, unknown>
}

export interface FormDefaults {
  dayId: string
  alarmDefaults?: Partial<Record<CardCategory, number[]>>
}

export function emptyForm(category: CardCategory, d: FormDefaults): CardForm {
  const alarms = d.alarmDefaults?.[category] ?? defaultAlarmMinutes(category)
  return {
    category,
    status: category === 'visit_candidate' ? 'candidate' : 'planned',
    title: '',
    subtitle: '',
    dayId: category === 'visit_candidate' ? '' : d.dayId,
    start: '',
    end: '',
    allDay: false,
    placeName: '',
    placeNameLocal: '',
    address: '',
    countryCode: '',
    geom: null,
    externalProvider: '',
    externalPlaceId: '',
    costAmount: '',
    costCurrency: 'JPY',
    bookingRef: '',
    notes: '',
    calendarSyncOn: false,
    alarmMinutes: alarms.join(', '),
    details: {},
    kv: [],
    extra: {},
  }
}

const MANAGED = new Set([
  'category',
  ...Object.values(DETAIL_FIELDS)
    .flat()
    .map((f) => f.key),
  'kv_items',
])

export function formFromCard(card: PlanCard): CardForm {
  const raw = card.details as unknown as Record<string, unknown>
  const details: Record<string, string> = {}
  const extra: Record<string, unknown> = {}
  for (const [k, v] of Object.entries(raw)) {
    if (k === 'category' || k === 'kv_items') continue
    if (MANAGED.has(k) && v !== undefined && v !== null) details[k] = String(v)
    else if (!MANAGED.has(k)) extra[k] = v
  }
  const kv = ((raw.kv_items as KvRow[] | undefined) ?? []).map((r) => ({
    key: r.key,
    value: r.value,
  }))
  return {
    category: card.category,
    status: card.status,
    title: card.title,
    subtitle: card.subtitle ?? '',
    dayId: card.day_id ?? '',
    start: isoToZonedLocal(card.start_at, card.timezone),
    end: isoToZonedLocal(card.end_at, card.timezone),
    allDay: card.all_day,
    placeName: card.place_name ?? '',
    placeNameLocal: card.place_name_local ?? '',
    address: card.address ?? '',
    countryCode: card.country_code ?? '',
    geom: card.geom ?? null,
    externalProvider: card.external_provider ?? '',
    externalPlaceId: card.external_place_id ?? '',
    costAmount: card.cost_amount != null ? String(card.cost_amount) : '',
    costCurrency: card.cost_currency ?? 'JPY',
    bookingRef: card.booking_ref ?? '',
    notes: card.notes ?? '',
    calendarSyncOn: card.calendar_sync_on,
    alarmMinutes: card.alarm_minutes.join(', '),
    details,
    kv,
    extra,
  }
}

export type FormError = 'title' | 'day' | 'range' | 'alarm' | null

export function validateForm(f: CardForm): FormError {
  if (!f.title.trim()) return 'title'
  if (requiresDay(f.category, f.status) && !f.dayId) return 'day'
  if (f.start && f.end && f.end < f.start) return 'range'
  if (parseAlarms(f.alarmMinutes) === null) return 'alarm'
  return null
}

export function parseAlarms(s: string): number[] | null {
  const parts = s
    .split(/[,\s]+/)
    .map((p) => p.trim())
    .filter(Boolean)
  const out: number[] = []
  for (const p of parts) {
    if (!/^\d+$/.test(p)) return null
    out.push(Number(p))
  }
  return out
}

export function buildDetails(f: CardForm): CardDetails {
  const out: Record<string, unknown> = { ...f.extra, category: f.category }
  for (const def of DETAIL_FIELDS[f.category]) {
    const v = (f.details[def.key] ?? '').trim()
    if (!v) continue
    out[def.key] = def.kind === 'number' ? Number(v) : v
  }
  if (f.category === 'etc') {
    const rows = f.kv
      .filter((r) => r.key.trim() && r.value.trim())
      .map((r) => ({ key: r.key.trim(), value: r.value.trim() }))
    if (rows.length > 0) out.kv_items = rows
  }
  return out as unknown as CardDetails
}

function common(f: CardForm, tz: string) {
  return {
    day_id: f.dayId || null,
    category: f.category,
    status: f.status,
    title: f.title.trim(),
    subtitle: f.subtitle.trim() || null,
    start_at: f.start ? zonedLocalToIso(f.start, tz) : null,
    end_at: f.end ? zonedLocalToIso(f.end, tz) : null,
    all_day: f.allDay,
    country_code: f.countryCode || null,
    place_name: f.placeName.trim() || null,
    place_name_local: f.placeNameLocal.trim() || null,
    address: f.address.trim() || null,
    geom: f.geom,
    external_provider: f.externalProvider || null,
    external_place_id: f.externalPlaceId || null,
    cost_amount: f.costAmount.trim() ? Number(f.costAmount) : null,
    cost_currency: f.costAmount.trim() ? f.costCurrency : null,
    booking_ref: f.bookingRef.trim() || null,
    notes: f.notes.trim() || null,
    calendar_sync_on: f.calendarSyncOn,
    alarm_minutes: parseAlarms(f.alarmMinutes) ?? [],
    details: buildDetails(f),
  }
}

export function buildCreate(f: CardForm, tz: string, sortOrder?: number): PlanCardCreateRequest {
  return {
    ...common(f, tz),
    timezone: tz,
    ...(sortOrder !== undefined ? { sort_order: sortOrder } : {}),
  } as PlanCardCreateRequest
}

export function buildPatch(f: CardForm, tz: string, version: number): PlanCardPatchRequest {
  return { version, ...common(f, tz), timezone: tz } as PlanCardPatchRequest
}

/** 바우처 초안으로 폼을 채운다. 초안에 있는 값만 덮어쓴다 */
export function applyDraft(f: CardForm, draft: VoucherDraft, tz: string): CardForm {
  const next: CardForm = { ...f, category: draft.category, title: draft.title || f.title }
  if (draft.booking_ref) next.bookingRef = draft.booking_ref
  if (draft.start_at) next.start = isoToZonedLocal(draft.start_at, tz)
  if (draft.end_at) next.end = isoToZonedLocal(draft.end_at, tz)
  if (draft.place_name) next.placeName = draft.place_name
  if (draft.place_name_local) next.placeNameLocal = draft.place_name_local
  if (draft.cost_amount != null) next.costAmount = String(draft.cost_amount)
  if (draft.cost_currency) next.costCurrency = draft.cost_currency
  if (draft.details) {
    const raw = draft.details as unknown as Record<string, unknown>
    const details = { ...(draft.category === f.category ? f.details : {}) }
    const extra = { ...(draft.category === f.category ? f.extra : {}) }
    for (const [k, v] of Object.entries(raw)) {
      if (k === 'category' || v == null) continue
      if (MANAGED.has(k)) details[k] = String(v)
      else extra[k] = v
    }
    next.details = details
    next.extra = extra
  } else if (draft.category !== f.category) {
    next.details = {}
    next.extra = {}
  }
  return next
}
