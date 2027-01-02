import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { useTransaction } from '@/api/ledger'
import type { MediaDetail, MediaItem } from '@/api/types'
import { Icon } from '@/components/Icon'
import { TransactionRow } from '@/components/TransactionRow'
import { Button, Skeleton } from '@/components/ui'
import { formatCountdown, formatLongDate, formatTime, todayIn } from '@/lib/format'
import type { MediaSheetKind } from './MediaSheets'

const MB = 1_000_000
const size = (bytes: number) =>
  bytes >= 1000 * MB
    ? `${(bytes / 1000 / MB).toFixed(1)}GB`
    : bytes >= MB
      ? `${(bytes / MB).toFixed(1)}MB`
      : `${Math.max(1, Math.round(bytes / 1000))}KB`

function LinkedTransaction({ id }: { id: string }) {
  const { i18n } = useTranslation()
  const { data, isPending } = useTransaction(id)
  if (isPending) return <Skeleton className="h-[76px]" />
  return data ? (
    <TransactionRow
      transaction={data}
      description={formatLongDate(data.booked_on, i18n.language)}
    />
  ) : null
}

/** 촬영 정보, 붙은 지출, 앨범과 내려받기 */
export function MediaInfo({
  media: m,
  detail,
  cardTitle,
  tripTitle,
  tz,
  onSheet,
}: {
  media: MediaItem
  /** 읽는 중이면 undefined. 붙은 지출은 여기에만 있다 */
  detail: MediaDetail | undefined
  cardTitle?: string
  tripTitle?: string
  tz: string
  onSheet: (kind: MediaSheetKind) => void
}) {
  const { t, i18n } = useTranslation()
  const zone = m.taken_tz ?? tz
  const at = m.taken_at ?? m.created_at
  const date = m.taken_on ?? todayIn(zone, new Date(at))
  // 값이 없으면 5단계 전에 올린 사진이다. 원본이 있고 처리도 끝났다
  const original = detail?.original_state ?? m.original_state ?? 'stored'
  const processing = detail?.processing_status ?? m.processing_status ?? 'ready'
  const duration = detail?.duration_ms ?? m.duration_ms
  const name = detail?.original_name ?? m.original_name

  const url = detail?.original_url ?? m.original_url

  const rows: [label: string, value: ReactNode][] = [
    [
      m.taken_at || m.taken_on ? t('gallery.info.taken') : t('gallery.info.added'),
      <>
        {formatLongDate(date, i18n.language)}
        {m.taken_at || !m.taken_on ? ` ${formatTime(at, zone)}` : ''}
        <span className="block text-sub text-muted">{zone}</span>
      </>,
    ],
    [
      t('gallery.info.place'),
      m.place_label && m.place_id ? (
        <Link to={`/places/${m.place_id}`} className="text-brand-text">
          {m.place_label}
        </Link>
      ) : (
        m.place_label
      ),
    ],
    [t('gallery.info.trip'), tripTitle],
    [t('gallery.info.card'), cardTitle],
    [t('gallery.info.camera'), m.camera_make_model],
    [
      t('gallery.info.file'),
      <>
        {[
          m.width_px && m.height_px ? `${m.width_px} × ${m.height_px}` : '',
          size(m.byte_size ?? 0),
          duration ? formatCountdown(duration) : '',
        ]
          .filter(Boolean)
          .join(' · ')}
        {name ? <span className="block break-all text-sub text-muted">{name}</span> : null}
      </>,
    ],
    [
      t('gallery.info.original'),
      <>
        {t(`gallery.originalState.${original}`)}
        {url ? (
          <a href={url} target="_blank" rel="noreferrer" className="ml-3 text-brand-text">
            {t('gallery.original')}
          </a>
        ) : null}
      </>,
    ],
    [t('gallery.info.processing'), t(`gallery.processingState.${processing}`)],
  ]

  return (
    <div className="flex flex-col gap-6 text-text" data-testid="media-info">
      <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-6 gap-y-3">
        {rows.map(([label, value]) =>
          value ? (
            <div key={label} className="contents">
              <dt className="text-sub leading-6 text-muted">{label}</dt>
              <dd className="m-0 text-body tabular-nums">{value}</dd>
            </div>
          ) : null,
        )}
      </dl>
      {m.ai_caption || m.ai_tags.length > 0 ? (
        <div className="flex flex-col gap-1">
          {m.ai_caption ? <p className="text-body">{m.ai_caption}</p> : null}
          {m.ai_tags.length > 0 ? (
            <p className="text-sub text-muted">{m.ai_tags.map((x) => `#${x}`).join(' ')}</p>
          ) : null}
        </div>
      ) : null}
      <section className="flex flex-col gap-2">
        <h3 className="text-body font-semibold">{t('gallery.info.spending')}</h3>
        {detail && detail.transaction_ids.length > 0 ? (
          <div className="-mx-4 divide-y divide-line border-y border-line">
            {detail.transaction_ids.map((id) => (
              <LinkedTransaction key={id} id={id} />
            ))}
          </div>
        ) : detail ? (
          <p className="text-sub text-muted">{t('gallery.info.noSpending')}</p>
        ) : null}
      </section>
      <div className="flex flex-wrap gap-2">
        <Button disabled={!detail} onClick={() => onSheet('link')} data-testid="media-link">
          <Icon name="receipt" size={20} />
          {t('albums.linkTransaction')}
        </Button>
        <Button onClick={() => onSheet('album')} data-testid="media-album">
          <Icon name="images" size={20} />
          {t('albums.add')}
        </Button>
        <Button
          disabled={original !== 'stored'}
          onClick={() => onSheet('download')}
          data-testid="media-download"
        >
          <Icon name="download" size={20} />
          {t('download.title')}
        </Button>
      </div>
    </div>
  )
}
