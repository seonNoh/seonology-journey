import type { TFunction } from 'i18next'
import type {
  AreaRecommendation,
  CardCategory,
  NearbyRequest,
  PlanCardCreateRequest,
  PlaceCategory,
  RecommendReason,
  SavedPlace,
  TripCreateRequest,
} from '@/api/types'
import type { IconName } from '@/components/Icon'
import { placeName } from '@/features/places/placeMeta'

/* ───────── 조건 ───────── */

export const KINDS = ['nearby', 'weekend', 'revisit'] as const
export type Kind = (typeof KINDS)[number]

/** 대중교통(`transit`)은 이동 시간을 믿을 수 없어 고를 수 없다 */
export const TRAVELS = [
  { key: 'walk-15', mode: 'walk', minutes: 15 },
  { key: 'car-30', mode: 'car', minutes: 30 },
  { key: 'car-60', mode: 'car', minutes: 60 },
  { key: 'car-90', mode: 'car', minutes: 90 },
] as const
export type Travel = (typeof TRAVELS)[number]

export const MOODS = [
  { key: 'meal', icon: 'utensils' },
  { key: 'rest', icon: 'sofa' },
  { key: 'play', icon: 'ferris-wheel' },
  { key: 'rain', icon: 'umbrella' },
] as const satisfies readonly { key: NonNullable<NearbyRequest['mood']>; icon: IconName }[]
export type Mood = (typeof MOODS)[number]['key']

/* ───────── 추천 이유 ───────── */

/** 이유 하나의 문장. 모르는 코드이거나 값이 빠졌으면 null이고 그 이유만 숨긴다 */
export function reasonText(t: TFunction, { code, params }: RecommendReason): string | null {
  const p: Record<string, string | undefined> = params ?? {}
  switch (code) {
    case 'near':
      return p.min && (p.mode === 'walk' || p.mode === 'car')
        ? t(`discover.minutes.${p.mode}`, { min: p.min })
        : null
    case 'open_now':
      return p.time ? t('discover.reason.open_now', { time: p.time }) : null
    case 'wish':
      return p.name ? t('discover.reason.wish', { name: p.name }) : null
    case 'long_ago':
      return p.months ? t('discover.reason.long_ago', { months: p.months }) : null
    case 'season':
      return p.kind === 'sakura' || p.kind === 'maple'
        ? t(`discover.reason.season.${p.kind}`)
        : null
    case 'snow_warning':
    case 'snow_excluded':
      return p.cm ? t(`discover.reason.${code}`, { cm: p.cm }) : null
    case 'rain_indoor':
    case 'within_budget':
    case 'both_again':
    case 'new_area':
    case 'road_station':
      return t(`discover.reason.${code}`)
    default:
      return null
  }
}

const isSnow = (r: RecommendReason) => r.code === 'snow_warning' || r.code === 'snow_excluded'

/** 강설은 앞의 2개와 따로 붙으므로 나눠서 돌려준다 */
export function reasonTexts(
  t: TFunction,
  reasons: readonly RecommendReason[],
): { top: string[]; snow: string[] } {
  const texts = (list: RecommendReason[]) =>
    list.map((r) => reasonText(t, r)).filter((s): s is string => s !== null)
  return {
    top: texts(reasons.filter((r) => !isSnow(r)).slice(0, 2)),
    snow: texts(reasons.filter(isSnow)),
  }
}

/* ───────── 날씨 ───────── */

export type Sky = 'clear' | 'cloudy' | 'rain' | 'snow' | 'storm'

export const SKY_ICON: Record<Sky, IconName> = {
  clear: 'sun',
  cloudy: 'cloud',
  rain: 'cloud-rain',
  snow: 'snowflake',
  storm: 'zap',
}

/** WMO 날씨 코드. 근거: https://open-meteo.com/en/docs (2027-01-01 확인) */
export function skyOf(code: number | null | undefined): Sky | null {
  if (code === null || code === undefined) return null
  if (code <= 1) return 'clear'
  if (code <= 48) return 'cloudy'
  if ((code >= 51 && code <= 67) || (code >= 80 && code <= 82)) return 'rain'
  if ((code >= 71 && code <= 77) || code === 85 || code === 86) return 'snow'
  return code >= 95 ? 'storm' : null
}

/* ───────── 여행으로 만들기 ───────── */

const DINING: readonly PlaceCategory[] = ['restaurant', 'cafe', 'bakery', 'bar']

const nextDay = (date: string): string => {
  const d = new Date(`${date}T00:00:00Z`)
  d.setUTCDate(d.getUTCDate() + 1)
  return d.toISOString().slice(0, 10)
}

export function tripBody(
  t: TFunction,
  area: AreaRecommendation,
  name: string,
  saturday: string,
  nights: 0 | 1,
): TripCreateRequest {
  const korea = area.area_code.startsWith('KR-')
  return {
    title: t(nights ? 'discover.weekend.tripTitleNight' : 'discover.weekend.tripTitleDay', {
      area: name,
    }),
    countries: [korea ? 'KR' : 'JP'],
    regions: [name],
    start_date: saturday,
    end_date: nights ? nextDay(saturday) : saturday,
    timezone: korea ? 'Asia/Seoul' : 'Asia/Tokyo',
    status: 'planning',
  }
}

/** 카드에는 장소 번호를 넣을 수 없어 이름, 주소, 좌표를 옮긴다. `order`는 코스의 순서이다 */
export function cardBody(
  place: SavedPlace,
  order: number,
  lang: string,
): Omit<PlanCardCreateRequest, 'day_id'> {
  const name = placeName(place, lang)
  const category: CardCategory = DINING.includes(place.category) ? 'dining' : 'schedule'
  return {
    category,
    status: 'planned',
    title: name,
    sort_order: order,
    country_code: place.country_code,
    place_name: name,
    place_name_local: place.name.original,
    address: place.address ?? null,
    geom: place.geom,
    // 직접 등록한 곳이 아니면 좌표의 출처를 남긴다
    ...(place.source === 'user' ? {} : { external_provider: place.source }),
    details: { category },
  }
}
