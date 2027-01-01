import { useCallback } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { Chip } from '@/components/Chip'
import { Icon, type IconName } from '@/components/Icon'
import { Select } from '@/components/ui'
import { SearchField } from '@/features/ledger/ListFilters'
import { PLACE_CATEGORIES } from '../placeMeta'
import { PLACE_STATUSES, type PlaceParams } from './usePlaceParams'

const SHORTCUTS = [
  { key: 'nearby', to: '/discover?kind=nearby', icon: 'locate-fixed' },
  { key: 'revisit', to: '/discover?kind=revisit', icon: 'repeat' },
  { key: 'weekend', to: '/discover?kind=weekend', icon: 'sun' },
  { key: 'map', to: '/places/map', icon: 'map' },
  { key: 'import', to: '/places/import', icon: 'upload' },
] as const satisfies readonly { key: string; to: string; icon: IconName }[]

/** 전체, 다녀온 곳, 찜한 곳 */
export function StatusChips({ params }: { params: PlaceParams }) {
  const { t } = useTranslation()
  return (
    <div
      role="group"
      aria-label={t('places.filter')}
      className="scroll-x flex min-w-0 gap-2"
      data-testid="place-status"
    >
      {PLACE_STATUSES.map((s) => (
        <Chip
          key={s}
          selected={params.status === s}
          onClick={() => params.set({ status: s === 'all' ? undefined : s })}
          data-testid={`status-${s}`}
        >
          {t(`places.status.${s}`)}
        </Chip>
      ))}
    </div>
  )
}

/** 추천, 내 지도, 지난 기록으로 가는 칩. 모양은 `Chip`과 같고 링크로 동작한다 */
export function PlaceShortcuts() {
  const { t } = useTranslation()
  return (
    <nav
      aria-label={t('places.shortcuts')}
      className="scroll-x -mx-4 flex gap-2 px-4"
      data-testid="place-shortcuts"
    >
      {SHORTCUTS.map((s) => (
        <Link
          key={s.key}
          to={s.to}
          className="group inline-flex min-h-11 shrink-0 items-center"
          data-testid={`shortcut-${s.key}`}
        >
          <span className="motion-press inline-flex min-h-8 items-center gap-1.5 whitespace-nowrap rounded-pill border border-line bg-bg px-3 text-sub font-medium text-text group-hover:bg-bg-weak group-active:bg-bg-soft">
            <Icon name={s.icon} size={16} />
            {t(`places.shortcut.${s.key}`)}
          </span>
        </Link>
      ))}
    </nav>
  )
}

/** 검색, 목록 종류, 분류, 지역 */
export function PlaceFilters({ params, areaName }: { params: PlaceParams; areaName: string }) {
  const { t } = useTranslation()
  const { set } = params
  const onSearch = useCallback((q: string | undefined) => set({ q }), [set])
  return (
    <div className="flex flex-col gap-3">
      <SearchField
        value={params.q ?? ''}
        onSearch={onSearch}
        label={t('places.search')}
        testId="place-search-field"
      />
      <StatusChips params={params} />
      <Select
        aria-label={t('places.categoryLabel')}
        value={params.category ?? ''}
        onChange={(e) => set({ category: e.target.value })}
        data-testid="place-category"
      >
        <option value="">{t('places.allCategories')}</option>
        {PLACE_CATEGORIES.map((c) => (
          <option key={c} value={c}>
            {t(`places.category.${c}`)}
          </option>
        ))}
      </Select>
      {params.area ? (
        <Chip
          selected
          icon="x"
          className="self-start"
          aria-label={t('places.clearArea', { name: areaName })}
          onClick={() => set({ area: undefined })}
          data-testid="place-area"
        >
          {areaName}
        </Chip>
      ) : null}
    </div>
  )
}
