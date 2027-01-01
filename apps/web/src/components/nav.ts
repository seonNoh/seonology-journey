import type { IconName } from './Icon'
import type { LabelKey } from './labels'

/** 뒤 단계에서 켜는 메뉴. 켜는 단계가 되면 AppShell의 `features`로 넘긴다 */
export type NavFeature = 'places' | 'ledger' | 'household'

export interface NavItem {
  key: string
  to: string
  icon: IconName
  label: LabelKey
  feature?: NavFeature
  /** 넓은 화면의 왼쪽 메뉴에만 두는 항목 */
  railOnly?: boolean
  isActive: (pathname: string) => boolean
}

const under =
  (...roots: string[]) =>
  (pathname: string) =>
    roots.some((r) => pathname === r || pathname.startsWith(`${r}/`))

const NAV_ITEMS: NavItem[] = [
  { key: 'today', to: '/', icon: 'house', label: 'nav.today', isActive: (p) => p === '/' },
  {
    key: 'trips',
    to: '/trips',
    icon: 'luggage',
    label: 'nav.trips',
    isActive: under('/trips', '/calendar'),
  },
  {
    key: 'photos',
    to: '/gallery',
    icon: 'images',
    label: 'nav.photos',
    isActive: under('/gallery', '/media', '/albums'),
  },
  {
    key: 'places',
    to: '/places',
    icon: 'map-pin',
    label: 'nav.places',
    feature: 'places',
    isActive: under('/places', '/discover'),
  },
  {
    key: 'ledger',
    to: '/ledger',
    icon: 'wallet',
    label: 'nav.ledger',
    feature: 'ledger',
    isActive: under('/ledger', '/review', '/receipts'),
  },
  {
    key: 'household',
    to: '/household',
    icon: 'chart-pie',
    label: 'nav.household',
    feature: 'household',
    railOnly: true,
    isActive: under('/household'),
  },
  {
    key: 'settings',
    to: '/settings',
    icon: 'settings',
    label: 'nav.preferences',
    isActive: under('/settings'),
  },
]

export function navItems(place: 'bar' | 'rail', features: readonly NavFeature[] = []): NavItem[] {
  return NAV_ITEMS.filter(
    (i) => (!i.feature || features.includes(i.feature)) && !(place === 'bar' && i.railOnly),
  )
}
