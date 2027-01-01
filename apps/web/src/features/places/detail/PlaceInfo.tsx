import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { usePlaceMutations } from '@/api/places'
import type { GooglePlaceDetail, HotPepperShop, SavedPlace } from '@/api/types'
import { Icon } from '@/components/Icon'
import { Toggle } from '@/components/ui'
import { Section } from '@/features/ledger/LedgerFrame'
import {
  GoogleAttribution,
  GooglePhotoAuthors,
  HotPepperAttribution,
  PlaceAttribution,
} from '../Attribution'
import { Stars } from '../Stars'
import { profileVersion } from './MemoPanel'
import { readable, webUrl } from './text'
import { usePlaceReport } from './usePlaceReport'

const LINK = 'inline-flex min-h-12 items-center gap-1 text-body font-semibold text-brand-text'

/** 이름과 값. 주소처럼 긴 값은 줄을 바꾼다 */
function Row({ label, lang, children }: { label: string; lang?: string; children: ReactNode }) {
  return (
    <div className="flex min-h-12 items-center gap-3 py-2">
      <dt className="w-20 shrink-0 text-sub text-muted">{label}</dt>
      <dd className="m-0 min-w-0 break-words text-body" lang={lang}>
        {children}
      </dd>
    </div>
  )
}

function External({ href, children }: { href: string; children: ReactNode }) {
  return (
    <a href={href} target="_blank" rel="noopener noreferrer" className={LINK}>
      {children}
      <Icon name="external-link" size={16} />
    </a>
  )
}

/** 우리가 저장한 정보와 그 출처, 추천에서 빼기 */
export function PlaceInfo({ place }: { place: SavedPlace }) {
  const { t } = useTranslation()
  const report = usePlaceReport(place.id)
  const { patch } = usePlaceMutations()
  const site = webUrl(place.website)
  return (
    <Section id="place-info" title={t('places.info.title')}>
      <dl className="divide-y divide-line border-y border-line">
        {place.address ? <Row label={t('places.info.address')}>{place.address}</Row> : null}
        {place.phone ? <Row label={t('places.info.phone')}>{place.phone}</Row> : null}
        {place.opening_hours ? (
          <Row label={t('places.info.hours')}>{place.opening_hours}</Row>
        ) : null}
        {site ? (
          <Row label={t('places.info.website')}>
            <External href={site.href}>{site.hostname}</External>
          </Row>
        ) : null}
        <div className="flex min-h-12 items-center justify-between gap-3 py-2">
          <dt className="text-sub text-muted">{t('places.info.hidden')}</dt>
          <dd className="m-0">
            <Toggle
              label={t('places.info.hidden')}
              checked={place.hidden}
              disabled={patch.isPending}
              onChange={(hidden) =>
                patch.mutate(
                  { id: place.id, body: { ...profileVersion(place), hidden } },
                  { onError: report },
                )
              }
            />
          </dd>
        </div>
      </dl>
      <PlaceAttribution place={place} />
    </Section>
  )
}

/** Hot Pepper의 예산과 쉬는 날. 글자는 일본어 원문이다 */
export function HotPepperInfo({ shop }: { shop: HotPepperShop }) {
  const { t } = useTranslation()
  const url = webUrl(shop.url)
  const rows = [
    ['budget', shop.budget],
    ['average', shop.budget_average],
    ['closed', shop.closed_days],
    ['hours', shop.opening_hours],
  ] as const
  return (
    <section aria-label="Hot Pepper" className="flex flex-col gap-2" data-testid="place-hotpepper">
      <h3 className="text-title" translate="no">
        Hot Pepper
      </h3>
      <dl className="divide-y divide-line border-y border-line">
        {rows.map(([key, value]) =>
          value ? (
            <Row key={key} label={t(`places.hotpepper.${key}`)} lang="ja">
              {value}
            </Row>
          ) : null,
        )}
      </dl>
      {url ? <External href={url.href}>{t('places.hotpepper.open')}</External> : null}
      <HotPepperAttribution />
    </section>
  )
}

/** Google에서 지금 받은 값. 화면에만 쓰고 어디에도 저장하지 않는다 */
export function GoogleInfo({ google }: { google: GooglePlaceDetail }) {
  const { t, i18n } = useTranslation()
  // 서버가 한국어로 받으므로 일본어 화면에서는 읽을 수 있는 줄만 남긴다
  const hours = google.opening_hours.flatMap((h) => readable(h, i18n.language) ?? [])
  const url = webUrl(google.google_maps_uri)
  return (
    <section
      aria-label={t('places.google.section')}
      className="flex flex-col gap-3 rounded-card border border-line p-4"
      data-testid="place-google"
    >
      <GoogleAttribution />
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-sub">
        <Stars value={google.rating} />
        {google.user_rating_count != null ? (
          <span>{t('places.google.reviews', { n: google.user_rating_count })}</span>
        ) : null}
        {google.open_now != null ? (
          <span className="font-semibold">
            {t(google.open_now ? 'places.google.openNow' : 'places.google.closedNow')}
          </span>
        ) : null}
      </div>
      {hours.length > 0 ? (
        <details>
          <summary className="min-h-12 cursor-pointer py-3 text-sub font-semibold">
            {t('places.google.hours')}
          </summary>
          <ul className="flex flex-col gap-1 text-sub">
            {hours.map((h) => (
              <li key={h}>{h}</li>
            ))}
          </ul>
        </details>
      ) : null}
      {google.photos.length > 0 ? (
        <ul className="scroll-x flex gap-3">
          {google.photos.map((p) => (
            <li key={p.url} className="flex w-40 shrink-0 flex-col gap-1">
              <img
                src={p.url}
                alt=""
                loading="lazy"
                className="h-28 w-40 rounded-button object-cover"
              />
              <GooglePhotoAuthors authors={p.authors} />
            </li>
          ))}
        </ul>
      ) : null}
      {url ? <External href={url.href}>{t('places.google.open')}</External> : null}
    </section>
  )
}
