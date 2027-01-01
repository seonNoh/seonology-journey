import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import type { SavedPlace } from '@/api/types'
import { ListRow } from '@/components/ListRow'
import { placeMeta, placeName } from './placeMeta'
import { Stars } from './Stars'

/**
 * 장소 한 곳의 행. `onHover`로 지도의 같은 핀을 키운다(`LazyMap`의 `hoverId`).
 * 마우스로 가리키거나 자판으로 옮겨 오면 장소 번호를, 벗어나면 null을 넘긴다.
 */
export function PlaceRow({
  place,
  to,
  onClick,
  selected,
  onHover,
  subtitle,
  trailing,
}: {
  place: SavedPlace
  to?: string
  onClick?: () => void
  selected?: boolean
  onHover?: (id: string | null) => void
  /** 없으면 분류, 지역, 방문 횟수를 보인다 */
  subtitle?: ReactNode
  /** 없으면 평균 별점을 보인다 */
  trailing?: ReactNode
}) {
  const { t, i18n } = useTranslation()
  const enter = () => onHover?.(place.id)
  const leave = () => onHover?.(null)
  return (
    <div
      onPointerEnter={enter}
      onPointerLeave={leave}
      onFocus={enter}
      onBlur={leave}
      data-place-id={place.id}
    >
      <ListRow
        icon={placeMeta(place.category).icon}
        title={placeName(place, i18n.language)}
        subtitle={
          subtitle ??
          [
            t(`places.category.${place.category}`),
            place.area_name,
            place.visit_count > 0 ? t('places.visited', { times: place.visit_count }) : null,
          ]
            .filter(Boolean)
            .join(' · ')
        }
        trailing={trailing ?? <Stars value={place.average_stars} />}
        to={to}
        onClick={onClick}
        selected={selected}
        testId="place-row"
      />
    </div>
  )
}
