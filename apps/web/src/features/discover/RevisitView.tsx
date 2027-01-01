import { useTranslation } from 'react-i18next'
import { useRevisits } from '@/api/discover'
import { useVisitList } from '@/api/places'
import { useMe } from '@/api/settings'
import type { SavedPlace, VisitRating } from '@/api/types'
import { useAmountText } from '@/app/amounts'
import { Card } from '@/components/Card'
import { Button, EmptyState, ErrorNotice, Skeleton } from '@/components/ui'
import { Stars } from '@/features/places/Stars'
import { errorText } from '@/hooks/useErrorReporter'
import { formatDateDots } from '@/lib/format'
import { useDismissedIds } from './dismiss'
import { RecommendItem, SourceNotes } from './parts'

/** 한 번에 읽는 수. 장소마다 지난 방문을 한 번 더 읽으므로 작게 둔다 */
const PAGE = 10

/** 다시 갈 때가 된 곳. 받은 순서가 다시 갈 만한 순서이다 */
export function RevisitView() {
  const { t } = useTranslation()
  const query = useRevisits(PAGE)
  const dismissed = useDismissedIds()
  const items = (query.data?.pages ?? [])
    .flatMap((p) => p.items)
    .filter((r) => !dismissed.has(r.place.id))

  if (query.isPending)
    return (
      <div role="status" aria-busy className="flex flex-col gap-3">
        <span className="sr-only">{t('common.loading')}</span>
        <Skeleton className="h-40" />
        <Skeleton className="h-40" />
      </div>
    )
  const failed = query.error ? (
    <ErrorNotice
      text={errorText(t, query.error)}
      onRetry={() => void (query.data ? query.fetchNextPage() : query.refetch())}
      retryLabel={t('common.retry')}
    />
  ) : null
  if (items.length === 0 && !query.hasNextPage)
    return (
      failed ?? (
        <EmptyState title={t('discover.revisit.empty')} body={t('discover.revisit.emptyBody')} />
      )
    )
  return (
    <div className="flex flex-col gap-3" data-testid="revisit-list">
      {items.length > 0 ? (
        <Card padded={false}>
          <ul className="divide-y divide-line">
            {items.map((item) => (
              <RecommendItem key={item.place.id} item={item}>
                <LastVisit place={item.place} />
              </RecommendItem>
            ))}
          </ul>
        </Card>
      ) : null}
      {failed}
      {query.hasNextPage && !failed ? (
        <Button
          className="self-center"
          disabled={query.isFetchingNextPage}
          onClick={() => void query.fetchNextPage()}
          data-testid="revisit-more"
        >
          {t('discover.more')}
        </Button>
      ) : null}
      <SourceNotes places={items.map((i) => i.place)} />
    </div>
  )
}

/**
 * 지난번의 메뉴, 금액, 두 사람의 평가. 장소 상세는 읽을 때마다 Google 하루 한도를 쓰므로 방문 목록에서 읽는다.
 */
function LastVisit({ place }: { place: SavedPlace }) {
  const { t, i18n } = useTranslation()
  const amountText = useAmountText()
  const me = useMe()
  const visits = useVisitList({ place: place.id, state: 'confirmed' }, 1)
  if (visits.isPending) return <Skeleton className="h-16" />
  const visit = visits.data?.pages[0]?.items[0]
  const on = visit?.visited_on ?? place.last_visited_on
  const menu = visit?.dishes
    .map((d) => (i18n.language.startsWith('ja') ? d.name : d.name_ko || d.name))
    .join(', ')
  const mine = me.data?.sub
  return (
    <div className="flex flex-col gap-2 text-sub" data-testid="last-visit">
      <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-1">
        {on ? (
          <>
            <dt className="text-muted">{t('discover.revisit.last')}</dt>
            <dd className="tabular-nums">{formatDateDots(on)}</dd>
          </>
        ) : null}
        {menu ? (
          <>
            <dt className="text-muted">{t('discover.revisit.menu')}</dt>
            <dd data-testid="last-menu">{menu}</dd>
          </>
        ) : null}
        {/* 상대의 개인 지출만 있으면 서버가 금액을 보내지 않는다 */}
        {visit?.spent_minor_jpy ? (
          <>
            <dt className="text-muted">{t('discover.revisit.amount')}</dt>
            <dd className="tabular-nums" data-testid="last-amount">
              {amountText(visit.spent_minor_jpy, 'JPY')}
            </dd>
          </>
        ) : null}
        {visit && mine ? (
          <>
            <Rating
              name={t('discover.revisit.me')}
              rating={visit.ratings.find((r) => r.user_sub === mine)}
            />
            <Rating
              name={me.data?.partner.username ?? t('discover.revisit.partner')}
              rating={visit.ratings.find((r) => r.user_sub !== mine)}
            />
          </>
        ) : null}
      </dl>
    </div>
  )
}

const AGAIN: Record<string, 'yes' | 'soso' | 'no'> = { '1': 'yes', '0': 'soso', '-1': 'no' }

function Rating({ name, rating }: { name: string; rating: VisitRating | undefined }) {
  const { t } = useTranslation()
  const again = AGAIN[String(rating?.again)]
  const stars = rating?.stars
  return (
    <>
      <dt className="text-muted">{name}</dt>
      <dd className="flex flex-wrap items-center gap-x-2" data-testid="last-rating">
        <Stars value={stars} />
        {again ? t(`discover.revisit.again.${again}`) : null}
        {!again && typeof stars !== 'number' ? t('discover.revisit.unrated') : null}
      </dd>
    </>
  )
}
