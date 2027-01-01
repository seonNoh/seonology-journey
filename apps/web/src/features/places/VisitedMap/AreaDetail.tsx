import type { Ref } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { usePlaces } from '@/api/places'
import type { VisitedArea } from '@/api/types'
import { useAmountText } from '@/app/amounts'
import { Card } from '@/components/Card'
import { Icon } from '@/components/Icon'
import { ErrorNotice, Spinner } from '@/components/ui'
import { errorText } from '@/hooks/useErrorReporter'
import { formatDateDots } from '@/lib/format'
import { PlaceRow } from '../PlaceRow'

/** 여기에 보이는 장소의 수. 나머지는 장소 화면에서 본다 */
const PREVIEW = 5

function AreaPlaces({ code }: { code: string }) {
  const { t } = useTranslation()
  const places = usePlaces({ area: code }, PREVIEW)
  // 조건을 바꾸는 동안 남아 있는 목록은 앞에서 고른 지역의 장소이다
  if (places.isPending || places.isPlaceholderData) return <Spinner label={t('common.loading')} />
  if (places.isError)
    return (
      <div className="px-4">
        <ErrorNotice
          text={errorText(t, places.error)}
          onRetry={() => void places.refetch()}
          retryLabel={t('common.retry')}
        />
      </div>
    )
  const items = places.data.pages[0].items
  if (!items.length) return <p className="px-4 py-3 text-sub text-muted">{t('areas.noPlaces')}</p>
  return (
    <ul data-testid="area-places">
      {items.map((p) => (
        <li key={p.id}>
          <PlaceRow
            place={p}
            to={`/places/${p.id}`}
            // 지역 이름은 제목에 있으므로 뺀다
            subtitle={[
              t(`places.category.${p.category}`),
              p.visit_count > 0 ? t('places.visited', { times: p.visit_count }) : null,
            ]
              .filter(Boolean)
              .join(' · ')}
          />
        </li>
      ))}
    </ul>
  )
}

/** 고른 지역의 방문과 지출, 장소 */
export function AreaDetail({
  code,
  name,
  prefecture,
  area,
  headingRef,
  onClose,
}: {
  code: string
  name: string
  prefecture: string
  /** 다녀오지 않은 지역이면 없다 */
  area?: VisitedArea
  headingRef: Ref<HTMLHeadingElement>
  onClose: () => void
}) {
  const { t } = useTranslation()
  const amount = useAmountText()
  const facts = area
    ? [
        ['visits', t('areas.visits'), t('areas.times', { n: area.visit_count })],
        ['spent', t('areas.spent'), amount(area.spent_minor_jpy, 'JPY')],
        ['first', t('areas.first'), formatDateDots(area.first_on)],
        ['last', t('areas.last'), formatDateDots(area.last_on)],
      ]
    : []
  return (
    <Card as="section" padded={false} aria-labelledby="area-detail-title" data-testid="area-detail">
      <div className="flex items-start justify-between gap-2 py-2 pr-2 pl-4">
        <div className="min-w-0 py-2">
          <h2
            id="area-detail-title"
            ref={headingRef}
            tabIndex={-1}
            className="text-title break-words"
          >
            {name}
          </h2>
          <p className="text-sub text-muted">{prefecture}</p>
        </div>
        <button
          type="button"
          aria-label={t('common.close')}
          data-testid="area-close"
          onClick={onClose}
          className="motion-press flex h-12 w-12 shrink-0 items-center justify-center rounded-input hover:bg-bg-weak"
        >
          <Icon name="x" size={20} />
        </button>
      </div>
      {area ? (
        <dl className="grid grid-cols-2 gap-x-4 gap-y-3 border-t border-line px-4 py-4">
          {facts.map(([key, label, value]) => (
            <div key={key} className="min-w-0">
              <dt className="text-sub text-muted">{label}</dt>
              <dd
                data-testid={`area-${key}`}
                className="m-0 text-body font-semibold break-words tabular-nums"
              >
                {value}
              </dd>
            </div>
          ))}
        </dl>
      ) : (
        <p className="border-t border-line px-4 py-4 text-body" data-testid="area-unvisited">
          {t('areas.notVisited')}
        </p>
      )}
      <div className="border-t border-line py-2">
        <h3 className="px-4 py-2 text-body font-semibold">{t('areas.places')}</h3>
        <AreaPlaces code={code} />
        <Link
          to={`/places?area=${encodeURIComponent(code)}`}
          data-testid="area-places-link"
          className="motion-press flex min-h-12 items-center justify-between px-4 text-body font-semibold text-brand-text hover:bg-bg-weak"
        >
          {t('areas.allPlaces')}
          <Icon name="chevron-right" size={20} />
        </Link>
      </div>
    </Card>
  )
}
