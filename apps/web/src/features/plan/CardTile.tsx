import { useCallback, useEffect, useRef } from 'react'
import { useDraggable } from '@dnd-kit/core'
import { useTranslation } from 'react-i18next'
import type {
  DiningDetails,
  LodgingDetails,
  PlanCard,
  TransitDetails,
  VisitCandidateDetails,
  EtcDetails,
} from '@/api/types'
import { Badge } from '@/components/ui'
import { Icon } from '@/components/Icon'
import { CATEGORY_DOT_CLASS, isOdptCard } from '@/lib/cardMeta'
import { formatTime } from '@/lib/format'
import { mapsTravelMode } from '@/lib/mapsUrl'
import { GoogleTransitLink } from './GoogleTransitLink'
import { OdptNotice } from './OdptNotice'

export const STATUS_TONE = {
  candidate: 'neutral',
  planned: 'primary',
  confirmed: 'ok',
  completed: 'neutral',
  skipped: 'danger',
} as const

export function CardMeta({ card }: { card: PlanCard }) {
  const { t } = useTranslation()
  const lines: string[] = []
  switch (card.category) {
    case 'transit': {
      const d = card.details as TransitDetails
      if (d.dep_station || d.arr_station)
        lines.push(`${d.dep_station ?? '?'} → ${d.arr_station ?? '?'}`)
      break
    }
    case 'lodging': {
      const d = card.details as LodgingDetails
      const parts = [
        d.check_in_time && `${t('card.field.check_in_time')} ${d.check_in_time}`,
        d.check_out_time && `${t('card.field.check_out_time')} ${d.check_out_time}`,
        d.nights && t('card.nights', { count: d.nights }),
      ]
      lines.push(parts.filter(Boolean).join(' · '))
      break
    }
    case 'dining': {
      const d = card.details as DiningDetails
      lines.push(
        [d.meal_slot && t(`card.enum.meal_slot.${d.meal_slot}`), d.cuisine, d.signature_menu]
          .filter(Boolean)
          .join(' · '),
      )
      break
    }
    case 'visit_candidate': {
      const d = card.details as VisitCandidateDetails
      lines.push(
        [
          d.priority && t(`card.enum.priority.${d.priority}`),
          d.estimated_stay_min && t('card.stayMin', { count: d.estimated_stay_min }),
        ]
          .filter(Boolean)
          .join(' · '),
      )
      break
    }
    case 'etc': {
      const d = card.details as EtcDetails
      if (d.sub_type) lines.push(t(`card.enum.sub_type.${d.sub_type}`))
      break
    }
    default:
      break
  }
  const place = card.place_name_local ?? card.place_name
  if (place) lines.push(place)
  return (
    <>
      {lines.filter(Boolean).map((l, i) => (
        <p key={i} className="truncate text-sub text-muted">
          {l}
        </p>
      ))}
    </>
  )
}

interface CardTileProps {
  card: PlanCard
  onOpen: (card: PlanCard) => void
  draggable?: boolean
  showTime?: boolean
  /** 보고 있는 카드. 지도의 핀과 함께 강조한다 */
  selected?: boolean
}

export function CardTile({
  card,
  onOpen,
  draggable = true,
  showTime = true,
  selected = false,
}: CardTileProps) {
  const { t } = useTranslation()
  const { attributes, listeners, setNodeRef, isDragging } = useDraggable({
    id: card.id,
    data: { card },
    disabled: !draggable,
  })
  const el = useRef<HTMLElement>(null)
  const setRef = useCallback(
    (node: HTMLElement | null) => {
      el.current = node
      setNodeRef(node)
    },
    [setNodeRef],
  )
  // 지도의 핀이나 주소로 고른 카드가 목록에서 보이게 한다
  useEffect(() => {
    if (selected) el.current?.scrollIntoView?.({ block: 'nearest' })
  }, [selected])
  const odpt = isOdptCard(card)
  const transit = card.category === 'transit' ? (card.details as TransitDetails) : undefined
  const delay = transit?.delay_status
  const mapsMode = transit ? mapsTravelMode(transit.mode) : null
  const time =
    showTime && card.start_at
      ? `${formatTime(card.start_at, card.timezone)}${card.end_at ? `–${formatTime(card.end_at, card.timezone)}` : ''}`
      : ''

  return (
    <article
      ref={setRef}
      data-selected={selected || undefined}
      data-testid="card-tile"
      data-category={card.category}
      className={`relative scroll-mb-6 scroll-mt-[calc(var(--bar-h)+var(--safe-top)+136px)] rounded-card border bg-bg-raised ${selected ? 'border-brand-text ring-1 ring-brand-text' : 'border-line'} ${isDragging ? 'opacity-40' : ''}`}
    >
      <button
        type="button"
        onClick={() => onOpen(card)}
        className="block w-full rounded-card p-4 pr-12 text-left hover:bg-bg-weak"
        aria-current={selected || undefined}
        aria-label={`${t('card.open')}: ${card.title}`}
      >
        <div className="mb-1 flex flex-wrap items-center gap-2">
          <span
            aria-hidden
            className={`h-2.5 w-2.5 rounded-pill ${CATEGORY_DOT_CLASS[card.category]}`}
          />
          <span className="text-caption font-medium text-muted">
            {t(`category.full.${card.category}`)}
          </span>
          <Badge tone={STATUS_TONE[card.status]}>{t(`card.enum.status.${card.status}`)}</Badge>
          {delay ? <Badge tone="warn">{delay}</Badge> : null}
        </div>
        <h3 className="text-title font-medium leading-snug text-text">{card.title}</h3>
        {time ? <p className="font-mono text-sub text-muted">{time}</p> : null}
        <CardMeta card={card} />
        {card.booking_ref ? (
          <p className="mt-1 text-caption text-muted">
            {t('card.field.booking_ref')} <span className="font-mono">{card.booking_ref}</span>
          </p>
        ) : null}
      </button>
      {mapsMode && transit?.dep_station && transit.arr_station ? (
        <div className="px-4 pb-4">
          <GoogleTransitLink
            origin={transit.dep_station}
            destination={transit.arr_station}
            travelmode={mapsMode}
            testId="card-google-maps"
          />
        </div>
      ) : null}
      {odpt ? (
        <div className="px-4 pb-4">
          <OdptNotice card={card} />
        </div>
      ) : null}
      {draggable ? (
        <button
          type="button"
          {...attributes}
          {...listeners}
          aria-label={t('card.drag')}
          data-testid="card-drag-handle"
          className="absolute right-1 top-1 flex h-12 w-12 touch-none items-center justify-center rounded-input text-[22px] text-muted hover:bg-bg-soft"
        >
          <Icon name="grip-vertical" size={24} />
        </button>
      ) : null}
    </article>
  )
}

/** 끌고 있는 동안 커서를 따라가는 카드의 겉모습 */
export function CardGhost({ card }: { card: PlanCard }) {
  return (
    <div className="w-[260px] rounded-card border border-brand-text bg-bg-raised p-4 text-body font-medium">
      <span
        aria-hidden
        className={`mr-2 inline-block h-2.5 w-2.5 rounded-pill ${CATEGORY_DOT_CLASS[card.category]}`}
      />
      {card.title}
    </div>
  )
}
