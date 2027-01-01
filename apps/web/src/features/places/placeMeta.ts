import type { LocalizedName, PlaceCategory, SavedPlace } from '@/api/types'
import type { IconName } from '@/components/Icon'

interface CategoryMeta {
  icon: IconName
  /** 지도 핀의 색. 일정 카드의 분류 색을 함께 쓴다 */
  color: string
}

const DINING = 'var(--color-cat-dining)'
const VISIT = 'var(--color-cat-visit)'
const SCHEDULE = 'var(--color-cat-schedule)'
const LODGING = 'var(--color-cat-lodging)'
const TRANSIT = 'var(--color-cat-transit)'
const ETC = 'var(--color-cat-etc)'

const META: Record<PlaceCategory, CategoryMeta> = {
  restaurant: { icon: 'utensils', color: DINING },
  cafe: { icon: 'coffee', color: DINING },
  bakery: { icon: 'croissant', color: DINING },
  bar: { icon: 'beer', color: DINING },
  grocery: { icon: 'shopping-basket', color: ETC },
  shopping: { icon: 'shopping-bag', color: ETC },
  onsen: { icon: 'bath', color: SCHEDULE },
  park: { icon: 'trees', color: VISIT },
  viewpoint: { icon: 'mountain', color: VISIT },
  museum: { icon: 'landmark', color: VISIT },
  attraction: { icon: 'ferris-wheel', color: VISIT },
  shrine_temple: { icon: 'landmark', color: VISIT },
  aquarium_zoo: { icon: 'fish', color: VISIT },
  ski: { icon: 'mountain-snow', color: SCHEDULE },
  camp: { icon: 'tent', color: LODGING },
  waterside: { icon: 'waves', color: VISIT },
  activity: { icon: 'bike', color: SCHEDULE },
  lodging: { icon: 'bed', color: LODGING },
  station: { icon: 'train-front', color: TRANSIT },
  road_station: { icon: 'car', color: TRANSIT },
  clinic: { icon: 'heart-pulse', color: ETC },
  other: { icon: 'map-pin', color: ETC },
}

/** 화면에 보이는 순서. 문구는 `places.category.<분류>`이다 */
export const PLACE_CATEGORIES = Object.keys(META) as PlaceCategory[]

/** 서버가 새 분류를 보내도 화면이 깨지지 않게 한다 */
export const placeMeta = (category: PlaceCategory): CategoryMeta => META[category] ?? META.other

/** 화면 언어의 이름. 없으면 원래 이름이다 */
export const localName = (name: LocalizedName, lang: string): string =>
  (lang.startsWith('ja') ? name.ja : name.ko) || name.original

/** 우리가 붙인 이름이 있으면 먼저 쓴다 */
export const placeName = (place: Pick<SavedPlace, 'name' | 'alias'>, lang: string): string =>
  place.alias || localName(place.name, lang)
