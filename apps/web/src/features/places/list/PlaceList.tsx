import type { Ref } from 'react'
import { useTranslation } from 'react-i18next'
import type { SavedPlace } from '@/api/types'
import { Icon } from '@/components/Icon'
import { readable } from '../detail/text'
import { PlaceRow } from '../PlaceRow'
import { Stars } from '../Stars'

/** 장소 한 곳의 행. 한국 지역의 이름은 한글뿐이므로 일본어 화면에서는 뺀다 */
export function SavedPlaceRow({
  place,
  ...rest
}: {
  place: SavedPlace
  to?: string
  onClick?: () => void
  selected?: boolean
  onHover?: (id: string | null) => void
}) {
  const { t, i18n } = useTranslation()
  return (
    <PlaceRow
      place={place}
      subtitle={[
        t(`places.category.${place.category}`),
        readable(place.area_name, i18n.language),
        place.visit_count > 0 ? t('places.visited', { times: place.visit_count }) : null,
      ]
        .filter(Boolean)
        .join(' · ')}
      trailing={
        <span className="inline-flex items-center gap-2">
          {place.wished ? <Icon name="heart-filled" size={16} label={t('places.wished')} /> : null}
          <Stars value={place.average_stars} />
        </span>
      }
      {...rest}
    />
  )
}

export function PlaceList({
  ref,
  places,
  selectedId,
  onSelect,
  onHover,
}: {
  ref?: Ref<HTMLUListElement>
  places: SavedPlace[]
  selectedId?: string
  /** 두 칸 화면에서 고른다. 없으면 상세 화면으로 가는 링크이다 */
  onSelect?: (id: string) => void
  onHover: (id: string | null) => void
}) {
  return (
    <ul
      ref={ref}
      className="-mx-4 divide-y divide-line border-y border-line"
      data-testid="place-list"
    >
      {places.map((p) => (
        <li
          key={p.id}
          data-row-id={p.id}
          // 위쪽 막대와 아래 메뉴에 가리지 않는 곳까지 스크롤한다
          className="scroll-mb-[var(--float-bottom)] scroll-mt-[calc(var(--bar-h)+var(--safe-top))]"
        >
          <SavedPlaceRow
            place={p}
            to={onSelect ? undefined : `/places/${p.id}`}
            onClick={onSelect ? () => onSelect(p.id) : undefined}
            selected={p.id === selectedId}
            onHover={onHover}
          />
        </li>
      ))}
    </ul>
  )
}
