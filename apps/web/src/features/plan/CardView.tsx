import { useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { useCardVouchers, useMediaInfinite } from '@/api/hooks'
import type { LodgingDetails, PlanCard, TransitDetails, TripDay } from '@/api/types'
import { Icon, type IconName } from '@/components/Icon'
import { Sheet } from '@/components/Sheet'
import { useToast } from '@/components/Toast'
import { Badge, Button } from '@/components/ui'
import { LocalAddressSheet } from '@/features/guide/LocalAddressSheet'
import { Lightbox } from '@/features/media/Lightbox'
import { useDeletedIds } from '@/features/trips/deferredDelete'
import { useAmountText } from '@/app/amounts'
import { CATEGORY_DOT_CLASS, isOdptCard } from '@/lib/cardMeta'
import { formatLongDate, formatTime, isoToZonedLocal, monthDay } from '@/lib/format'
import { mapsTravelMode } from '@/lib/mapsUrl'
import { DETAIL_FIELDS, type FieldDef } from './cardForm'
import { STATUS_TONE } from './CardTile'
import { DeleteCardButton } from './DeleteCardButton'
import { GoogleTransitLink } from './GoogleTransitLink'
import { OdptNotice } from './OdptNotice'
import { placeDirectionsUrl } from './placeDirectionsUrl'
import { useCardDelete } from './useCardDelete'
import { VoucherList } from './VoucherList'

interface Props {
  card: PlanCard
  days: TripDay[]
}

const linkClass =
  'motion-press inline-flex min-h-12 items-center gap-2 rounded-button bg-bg-weak px-4 text-sub font-semibold text-text hover:bg-bg-soft'

function ActionLink({
  href,
  icon,
  children,
  testId,
  external,
}: {
  href: string
  icon?: IconName
  children: ReactNode
  testId: string
  external?: boolean
}) {
  return (
    <a
      href={href}
      data-testid={testId}
      className={linkClass}
      {...(external ? { target: '_blank', rel: 'noreferrer' } : {})}
    >
      {icon ? <Icon name={icon} size={20} /> : null}
      {children}
    </a>
  )
}

function Row({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="grid grid-cols-[112px_minmax(0,1fr)] gap-3 py-2">
      <dt className="text-sub text-muted">{label}</dt>
      <dd className="whitespace-pre-line break-words text-body">{children}</dd>
    </div>
  )
}

/** 카드 보기: 시각, 장소와 길찾기, 전화, 예약 번호, 상세, 바우처와 사진 */
function CardDetails({ card, days }: Props) {
  const { t, i18n } = useTranslation()
  const amount = useAmountText()
  const { notify } = useToast()
  const deleted = useDeletedIds()
  const vouchers = useCardVouchers(card.trip_id, card.id).data ?? []
  const media = useMediaInfinite({ tripId: card.trip_id, cardId: card.id }, 24)
  const photos = (media.data?.pages.flatMap((p) => p.items) ?? []).filter(
    (m) => m.media_type !== 'voucher' && !deleted.has(m.id),
  )
  const [photo, setPhoto] = useState<number | null>(null)
  const [addressOpen, setAddressOpen] = useState(false)

  const tz = card.timezone
  const day = days.find((d) => d.id === card.day_id)
  const date = card.start_at ? isoToZonedLocal(card.start_at, tz).slice(0, 10) : day?.travel_date
  const endDate = isoToZonedLocal(card.end_at, tz).slice(0, 10)
  // 숙소처럼 다른 날 끝나면 종료 날짜를 함께 쓴다
  const endDay = endDate && endDate !== date ? `${monthDay(endDate)} ` : ''
  const time = [formatTime(card.start_at, tz), card.end_at && endDay + formatTime(card.end_at, tz)]
    .filter(Boolean)
    .join(' – ')
  const place = card.place_name ?? card.place_name_local
  const directions = placeDirectionsUrl(card)
  const phone =
    card.category === 'lodging' ? (card.details as LodgingDetails).phone?.trim() : undefined
  const transit = card.category === 'transit' ? (card.details as TransitDetails) : undefined
  const mode = transit ? mapsTravelMode(transit.mode) : null
  const details = card.details as unknown as Record<string, unknown>
  const kv = (details.kv_items as { key: string; value: string }[] | undefined) ?? []

  const copyRef = async () => {
    try {
      await navigator.clipboard.writeText(card.booking_ref!)
      notify(t('card.refCopied'), 'ok')
    } catch {
      notify(t('common.error'), 'error')
    }
  }

  const detailText = (def: FieldDef): ReactNode => {
    const v = details[def.key]
    if (v === undefined || v === null || v === '') return null
    if (def.kind === 'select') return t(`card.enum.${def.key}.${String(v)}`)
    if (def.key === 'admission_fee' || def.key === 'ic_card_fare')
      return amount(Number(v), card.cost_currency ?? (card.country_code === 'KR' ? 'KRW' : 'JPY'))
    // 외부에서 읽어 온 값이므로 웹 주소만 연다
    if (def.kind === 'url' && /^https?:\/\//i.test(String(v)))
      return (
        <a href={String(v)} target="_blank" rel="noreferrer" className="text-brand-text underline">
          {String(v)}
        </a>
      )
    return String(v)
  }

  return (
    <div className="flex flex-col gap-4" data-testid="card-details">
      <div className="flex flex-wrap items-center gap-2">
        <span
          aria-hidden
          className={`h-2.5 w-2.5 rounded-pill ${CATEGORY_DOT_CLASS[card.category]}`}
        />
        <span className="text-sub text-muted">{t(`category.full.${card.category}`)}</span>
        <Badge tone={STATUS_TONE[card.status]}>{t(`card.enum.status.${card.status}`)}</Badge>
      </div>

      <div data-testid="card-view-time">
        {time ? <p className="text-title tabular-nums">{time}</p> : null}
        <p className="text-sub text-muted">
          {[
            day ? `Day ${day.day_number}` : t('plan.unassigned'),
            date && formatLongDate(date, i18n.language),
          ]
            .filter(Boolean)
            .join(' · ')}
        </p>
      </div>

      {isOdptCard(card) ? <OdptNotice card={card} /> : null}

      {place || card.address ? (
        <div data-testid="card-view-place">
          {place ? <p className="text-body font-semibold">{place}</p> : null}
          {card.place_name_local && card.place_name_local !== place ? (
            <p className="text-sub text-muted" lang="ja">
              {card.place_name_local}
            </p>
          ) : null}
          {card.address ? <p className="text-sub text-muted">{card.address}</p> : null}
        </div>
      ) : null}

      <div className="flex flex-wrap gap-2 empty:hidden">
        {directions ? (
          <ActionLink href={directions} icon="navigation" testId="card-directions" external>
            {t('card.directions')}
          </ActionLink>
        ) : null}
        {mode && transit?.dep_station && transit.arr_station ? (
          <GoogleTransitLink
            origin={transit.dep_station}
            destination={transit.arr_station}
            travelmode={mode}
            className="min-h-12"
          />
        ) : null}
        {phone ? (
          <ActionLink href={`tel:${phone.replace(/[^\d+]/g, '')}`} testId="card-call">
            {t('card.call')} {phone}
          </ActionLink>
        ) : null}
        {place || card.address ? (
          <button
            type="button"
            className={linkClass}
            onClick={() => setAddressOpen(true)}
            data-testid="card-address"
          >
            <Icon name="map-pin" size={20} />
            {t('guide.showAddress')}
          </button>
        ) : null}
      </div>

      {card.booking_ref ? (
        <div className="flex items-center justify-between gap-3 rounded-button bg-bg-weak py-2 pl-4 pr-2">
          <div className="min-w-0">
            <p className="text-caption text-muted">{t('card.field.booking_ref')}</p>
            <p className="break-all text-body font-semibold tabular-nums" data-testid="card-ref">
              {card.booking_ref}
            </p>
          </div>
          <button
            type="button"
            onClick={() => void copyRef()}
            aria-label={t('card.copyRef')}
            data-testid="card-copy-ref"
            className="motion-press flex h-12 w-12 shrink-0 items-center justify-center rounded-input hover:bg-bg-soft"
          >
            <Icon name="copy" size={20} />
          </button>
        </div>
      ) : null}

      <dl className="divide-y divide-line empty:hidden">
        {DETAIL_FIELDS[card.category].map((def) => {
          const text = def.key === 'phone' ? null : detailText(def)
          return text === null ? null : (
            <Row key={def.key} label={t(`card.field.${def.key}`)}>
              {text}
            </Row>
          )
        })}
        {kv.map((r, i) => (
          <Row key={`kv-${i}`} label={r.key}>
            {r.value}
          </Row>
        ))}
        {card.cost_amount != null ? (
          <Row label={t('card.field.cost')}>
            {amount(card.cost_amount, card.cost_currency ?? 'JPY')}
          </Row>
        ) : null}
        {card.notes ? <Row label={t('card.field.notes')}>{card.notes}</Row> : null}
      </dl>

      {vouchers.length > 0 ? (
        <section className="flex flex-col gap-2">
          <h3 className="text-sub font-semibold">{t('voucher.title')}</h3>
          <VoucherList vouchers={vouchers} tz={tz} />
        </section>
      ) : null}

      {photos.length > 0 ? (
        <section className="flex flex-col gap-2" data-testid="card-photos">
          <h3 className="text-sub font-semibold">{t('nav.photos')}</h3>
          <ul className="grid grid-cols-4 gap-0.5">
            {photos.map((m, i) => (
              <li key={m.id}>
                <button
                  type="button"
                  onClick={() => setPhoto(i)}
                  aria-label={m.media_type === 'video' ? t('gallery.play') : t('gallery.open')}
                  className="block w-full"
                >
                  {m.thumb_sm_url || m.thumb_lg_url ? (
                    <img
                      src={m.thumb_sm_url ?? m.thumb_lg_url}
                      alt={m.ai_caption ?? ''}
                      loading="lazy"
                      className="aspect-square w-full bg-bg-weak object-cover"
                    />
                  ) : (
                    <span className="flex aspect-square w-full items-center justify-center bg-bg-soft">
                      <Icon name={m.media_type === 'video' ? 'play' : 'image'} size={24} />
                    </span>
                  )}
                </button>
              </li>
            ))}
          </ul>
        </section>
      ) : null}

      <LocalAddressSheet card={card} open={addressOpen} onClose={() => setAddressOpen(false)} />
      {photo !== null ? (
        <Lightbox
          items={photos}
          index={photo}
          onIndex={setPhoto}
          onClose={() => setPhoto(null)}
          cardTitle={() => card.title}
          tz={tz}
        />
      ) : null}
    </div>
  )
}

interface ViewProps extends Props {
  onClose: () => void
  onEdit: (card: PlanCard) => void
}

function Actions({ card, onClose, onEdit }: Omit<ViewProps, 'days'>) {
  const { t } = useTranslation()
  const deleteCard = useCardDelete(card.trip_id)
  return (
    <>
      <DeleteCardButton
        key={card.id}
        onDelete={() => {
          onClose()
          deleteCard(card.id)
        }}
      />
      <span className="flex-1" />
      <Button variant="primary" onClick={() => onEdit(card)} data-testid="card-edit">
        <Icon name="square-pen" size={20} />
        {t('common.edit')}
      </Button>
    </>
  )
}

/** 좁은 화면: 아래 시트 */
export function CardViewSheet(p: ViewProps) {
  return (
    <Sheet open title={p.card.title} onClose={p.onClose} footer={<Actions {...p} />}>
      <div data-testid="card-view">
        <CardDetails card={p.card} days={p.days} />
      </div>
    </Sheet>
  )
}

/** 두 칸 화면: 지도 위쪽에 두어 지도와 함께 본다 */
export function CardViewPanel(p: ViewProps) {
  const { t } = useTranslation()
  return (
    <section
      aria-label={p.card.title}
      data-testid="card-view"
      className="elevation-card flex min-h-0 flex-col overflow-hidden rounded-card border border-line bg-bg-raised"
    >
      <header className="flex min-h-14 shrink-0 items-center justify-between gap-2 border-b border-line py-1 pl-4 pr-2">
        <h2 className="min-w-0 truncate text-title">{p.card.title}</h2>
        <button
          type="button"
          onClick={p.onClose}
          aria-label={t('common.close')}
          data-testid="card-view-close"
          className="motion-press flex h-12 w-12 shrink-0 items-center justify-center rounded-pill text-muted hover:bg-bg-weak"
        >
          <Icon name="x" size={24} />
        </button>
      </header>
      <div className="min-h-0 flex-1 overflow-auto p-4">
        <CardDetails key={p.card.id} card={p.card} days={p.days} />
      </div>
      <footer className="flex shrink-0 gap-2 border-t border-line px-4 py-3">
        <Actions {...p} />
      </footer>
    </section>
  )
}
