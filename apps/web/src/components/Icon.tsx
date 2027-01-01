import { useSyncExternalStore } from 'react'
import type { LucideIcon } from 'lucide-react'
import {
  Bed,
  Bookmark,
  Calendar,
  Camera,
  ChevronLeft,
  CloudUpload,
  EllipsisVertical,
  House,
  Images,
  Luggage,
  MapPin,
  Plus,
  Settings,
  TrainFront,
  User,
  Utensils,
  Wallet,
  X,
} from 'lucide-react'
import type { MoreIconName } from './moreIcons'

/** 첫 화면(오늘과 공통 메뉴)에 나오는 아이콘. 나머지는 moreIcons.ts에 두고 따로 받는다 */
const CORE = {
  bed: Bed,
  bookmark: Bookmark,
  calendar: Calendar,
  camera: Camera,
  'chevron-left': ChevronLeft,
  'cloud-upload': CloudUpload,
  'ellipsis-vertical': EllipsisVertical,
  house: House,
  images: Images,
  luggage: Luggage,
  'map-pin': MapPin,
  plus: Plus,
  settings: Settings,
  'train-front': TrainFront,
  user: User,
  utensils: Utensils,
  wallet: Wallet,
  x: X,
} satisfies Record<string, LucideIcon>

export type IconName = keyof typeof CORE | MoreIconName
export type IconSize = 16 | 20 | 24

let more: Record<MoreIconName, LucideIcon> | null = null
let loading: Promise<void> | null = null
const listeners = new Set<() => void>()

/** 나머지 아이콘을 받는다. 나눠 받는 화면은 lazyPage가 그리기 전에 부르므로 빈 칸이 보이지 않는다 */
export function loadMoreIcons(): Promise<void> {
  loading ??= import('./moreIcons').then(
    (m) => {
      more = m.MORE_ICONS
      listeners.forEach((l) => l())
    },
    (e: unknown) => {
      // 다음에 다시 받을 수 있게 한다
      loading = null
      throw e
    },
  )
  return loading
}

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
  }
}

const isCore = (name: IconName): name is keyof typeof CORE => name in CORE

/** 크기별 선 굵기(문서 03) */
const STROKE: Record<IconSize, number> = { 16: 1.5, 20: 1.75, 24: 2 }

interface IconProps {
  name: IconName
  size?: IconSize
  className?: string
  label?: string
}

export function Icon({ name, size = 24, className = '', label }: IconProps) {
  const rest = useSyncExternalStore(subscribe, () => more)
  const Glyph = isCore(name) ? CORE[name] : rest?.[name]
  // 받지 못해도 자리와 이름은 남고, 다음에 그릴 때 다시 받는다
  if (!Glyph) loadMoreIcons().catch(() => {})
  return (
    <span
      className={`inline-flex shrink-0 items-center justify-center ${className}`}
      role={label ? 'img' : undefined}
      aria-label={label}
      aria-hidden={label ? undefined : true}
      data-icon={name}
    >
      {Glyph ? (
        <Glyph
          size={size}
          strokeWidth={STROKE[size]}
          fill={name.endsWith('-filled') ? 'currentColor' : 'none'}
          aria-hidden
        />
      ) : (
        <span style={{ width: size, height: size }} />
      )}
    </span>
  )
}
