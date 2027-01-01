import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useSearchParams } from 'react-router'
import { usePlace } from '@/api/places'
import type { MediaItem, PlaceDetail as Detail, Visit, VisitDish } from '@/api/types'
import { Icon } from '@/components/Icon'
import { Tabs } from '@/components/Tabs'
import { TransactionRow, useMoneyText } from '@/components/TransactionRow'
import { Button, EmptyState, ErrorNotice, Skeleton } from '@/components/ui'
import { Lightbox } from '@/features/media/Lightbox'
import { PhotoGrid } from '@/features/media/PhotoGrid'
import { errorText } from '@/hooks/useErrorReporter'
import { formatLongDate } from '@/lib/format'
import { jpy } from '@/lib/money'
import { placeMeta, placeName } from '../placeMeta'
import { Stars } from '../Stars'
import { DishSheet } from './DishSheet'
import { MemoPanel } from './MemoPanel'
import { GoogleInfo, HotPepperInfo, PlaceInfo } from './PlaceInfo'
import { AGAIN, RatingSheet } from './RatingSheet'
import { directionsUrl, otherNames, placeTimeZone, readable } from './text'
import { usePeople, type People } from './usePeople'
import { dishName, VisitCard } from './VisitCard'
import { VisitSheet } from './VisitSheet'
import { WishButton, WishNote } from './WishBar'

const ACTION =
  'motion-press inline-flex min-h-12 items-center justify-center gap-2 whitespace-nowrap rounded-button bg-bg-weak px-4 text-body font-semibold text-text hover:bg-bg-soft'

/** 처음에 보이는 방문과 지출의 수 */
const FIRST = 5

type TabKey = 'dishes' | 'visits' | 'photos' | 'memo'
type Open =
  | { kind: 'visit'; visitId?: string }
  | { kind: 'rate'; visit: Visit }
  | { kind: 'dish'; visitId: string; dish?: VisitDish }

/** 사진, 이름, 두 사람의 평점, 방문 횟수, 1인 금액 */
function Head({
  detail,
  people,
  heading: Heading,
}: {
  detail: Detail
  people: People
  heading: 'h1' | 'h2'
}) {
  const { t, i18n } = useTranslation()
  const lang = i18n.language
  const money = useMoneyText()
  const { place, stats, wish } = detail
  const cover = place.cover_url ?? detail.media.find((m) => m.thumb_lg_url)?.thumb_lg_url
  const others = otherNames(place, lang)
  const facts = [
    t(`places.category.${place.category}`),
    place.cuisine,
    readable(place.area_name, lang),
    stats.visit_count > 0 ? t('places.visited', { times: stats.visit_count }) : null,
    stats.per_person_minor_jpy != null
      ? t('places.perPerson', { amount: money(jpy(stats.per_person_minor_jpy)) })
      : null,
  ]
  const past = [
    stats.last_visited_on
      ? t('places.lastVisit', { date: formatLongDate(stats.last_visited_on, lang) })
      : null,
    stats.last_total ? t('places.lastTotal', { amount: money(stats.last_total) }) : null,
  ].filter(Boolean)
  const stars = stats.stars.filter((s) => s.average != null || s.again != null)
  return (
    <header className="flex flex-col gap-3">
      {cover ? (
        <img
          src={cover}
          alt=""
          className="h-52 w-full rounded-card object-cover"
          data-testid="place-cover"
        />
      ) : null}
      <div className="flex items-start gap-3">
        <span className="flex h-10 w-10 shrink-0 items-center justify-center rounded-input bg-bg-weak text-text-sub">
          <Icon name={placeMeta(place.category).icon} size={20} />
        </span>
        <div className="min-w-0">
          <Heading className="break-words text-title-lg" data-testid="place-name">
            {placeName(place, lang)}
          </Heading>
          {others.length > 0 ? <p className="text-sub text-muted">{others.join(' · ')}</p> : null}
        </div>
      </div>
      {stars.length > 0 ? (
        <ul className="flex flex-col gap-1" data-testid="place-stars">
          {stars.map((s) => {
            const again = AGAIN.find((a) => a.value === s.again)
            return (
              <li key={s.user_sub} className="flex flex-wrap items-center gap-2 text-sub">
                <span>{people.nameOf(s.user_sub)}</span>
                <Stars value={s.average} />
                {again ? (
                  <span className="text-muted">{t(`places.again.${again.key}`)}</span>
                ) : null}
              </li>
            )
          })}
        </ul>
      ) : null}
      <p className="text-body tabular-nums text-text-sub" data-testid="place-facts">
        {facts.filter(Boolean).join(' · ')}
      </p>
      {past.length > 0 ? (
        <p className="text-sub tabular-nums text-muted">{past.join(' · ')}</p>
      ) : null}
      {wish ? <WishNote wish={wish} people={people} /> : null}
    </header>
  )
}

/** 메뉴 이름별 요약. 두 사람의 평가를 글자로 적는다 */
function Dishes({ detail, people, onAdd }: { detail: Detail; people: People; onAdd?: () => void }) {
  const { t, i18n } = useTranslation()
  const money = useMoneyText()
  if (detail.dishes.length === 0 && !onAdd)
    return <EmptyState title={t('places.dish.empty')} body={t('places.dish.emptyBody')} />
  const who = (subs: string[]) =>
    subs.length > 1 ? t('places.both') : people.nameOf(subs[0] ?? '')
  return (
    <div className="flex flex-col gap-3">
      {detail.dishes.length === 0 ? (
        <p className="text-body text-muted">{t('places.dish.empty')}</p>
      ) : (
        <ul className="divide-y divide-line">
          {detail.dishes.map((d) => (
            <li key={d.name} className="flex gap-3 py-3" data-testid="dish-summary">
              <div className="min-w-0 flex-1">
                <p className="text-body font-semibold">{dishName(d, i18n.language)}</p>
                <p className="text-sub text-muted">
                  {[
                    t('places.dish.times', { times: d.times }),
                    d.liked_by.length ? t('places.dish.goodOf', { name: who(d.liked_by) }) : null,
                    d.disliked_by.length
                      ? t('places.dish.badOf', { name: who(d.disliked_by) })
                      : null,
                  ]
                    .filter(Boolean)
                    .join(' · ')}
                </p>
                {d.comment ? <p className="text-sub text-muted">{d.comment}</p> : null}
                {d.last_price ? (
                  <p className="text-body tabular-nums">{money(d.last_price)}</p>
                ) : null}
              </div>
              {d.cover_url ? (
                <img
                  src={d.cover_url}
                  alt=""
                  loading="lazy"
                  className="h-20 w-20 shrink-0 rounded-button object-cover"
                />
              ) : null}
            </li>
          ))}
        </ul>
      )}
      {onAdd ? (
        <Button className="self-start" onClick={onAdd} data-testid="dish-add">
          <Icon name="plus" size={20} />
          {t('places.dish.add')}
        </Button>
      ) : null}
    </div>
  )
}

/** 사진과 크게 보기. 크게 보기에서 즐겨찾기를 바꾸면 여행 사진과 함께 바뀐다 */
function Photos({ items, tz }: { items: MediaItem[]; tz: string }) {
  const { t } = useTranslation()
  const [at, setAt] = useState(-1)
  if (items.length === 0) return <p className="text-body text-muted">{t('places.noPhotos')}</p>
  const title = () => undefined
  return (
    <>
      <PhotoGrid
        items={items}
        tz={tz}
        cardTitle={title}
        onOpen={(m) => setAt(items.findIndex((x) => x.id === m.id))}
      />
      <Lightbox
        items={items}
        index={at}
        onIndex={setAt}
        onClose={() => setAt(-1)}
        cardTitle={title}
        tz={tz}
      />
    </>
  )
}

function Body({
  detail,
  people,
  heading,
}: {
  detail: Detail
  people: People
  heading: 'h1' | 'h2'
}) {
  const { t, i18n } = useTranslation()
  const money = useMoneyText()
  const { place, visits, transactions } = detail
  const [picked, setTab] = useState<TabKey | null>(null)
  const tab = picked ?? (detail.dishes.length > 0 ? 'dishes' : 'visits')
  const [open, setOpen] = useState<Open | null>(null)
  const [all, setAll] = useState(false)
  const close = () => setOpen(null)

  // 등록에서 「다녀온 곳」을 고르면 방문 기록을 이어서 연다. 새로 고칠 때 다시 열리지 않게 주소에서 지운다
  const [sp, setSp] = useSearchParams()
  const wanted = sp.get('visit') === '1'
  const ready = people.subs.length > 0
  const [handled, setHandled] = useState(false)
  if (wanted && ready && !handled) {
    setHandled(true)
    setOpen({ kind: 'visit' })
  }
  useEffect(() => {
    if (!wanted || !handled) return
    setSp(
      (cur) => {
        const next = new URLSearchParams(cur)
        next.delete('visit')
        return next
      },
      { replace: true },
    )
  }, [wanted, handled, setSp])

  // 열린 양식은 다시 읽은 최신 방문과 메뉴를 따른다
  const openVisit = open?.kind === 'visit' ? visits.find((v) => v.id === open.visitId) : undefined
  const dishVisit = open?.kind === 'dish' ? visits.find((v) => v.id === open.visitId) : undefined
  const openDish = open?.kind === 'dish' ? open.dish : undefined
  const shownVisits = all ? visits : visits.slice(0, FIRST)
  const shownSpending = all ? transactions : transactions.slice(0, FIRST)

  return (
    <div className="flex flex-col gap-6 px-4 pb-8 pt-2" data-testid="place-detail">
      <Head detail={detail} people={people} heading={heading} />
      <div className="flex flex-wrap gap-2">
        <Button
          variant="primary"
          disabled={!ready}
          onClick={() => setOpen({ kind: 'visit' })}
          data-testid="place-visit"
        >
          <Icon name="plus" size={20} />
          {t('places.action.visit')}
        </Button>
        <WishButton placeId={place.id} wish={detail.wish} people={people} />
        <a
          href={directionsUrl(place)}
          target="_blank"
          rel="noopener noreferrer"
          className={ACTION}
          data-testid="place-directions"
        >
          <Icon name="navigation" size={20} />
          {t('places.action.directions')}
        </a>
        {place.phone ? (
          <a href={`tel:${place.phone.replace(/[^\d+]/g, '')}`} className={ACTION}>
            <Icon name="phone" size={20} />
            {t('places.action.call')}
          </a>
        ) : null}
      </div>

      <div className="flex flex-col gap-4">
        <Tabs
          label={t('places.tab.label')}
          value={tab}
          onChange={setTab}
          items={(['dishes', 'visits', 'photos', 'memo'] as const).map((key) => ({
            key,
            label: t(`places.tab.${key}`),
            testId: `place-tab-${key}`,
            panelId: 'place-panel',
          }))}
        />
        <div id="place-panel" role="tabpanel" aria-label={t(`places.tab.${tab}`)}>
          {tab === 'dishes' ? (
            <Dishes
              detail={detail}
              people={people}
              onAdd={
                visits.length > 0
                  ? () => setOpen({ kind: 'dish', visitId: visits[0].id })
                  : undefined
              }
            />
          ) : tab === 'visits' ? (
            <div className="flex flex-col gap-4">
              {visits.length === 0 ? (
                <p className="text-body text-muted">{t('places.visit.empty')}</p>
              ) : (
                <ul className="flex flex-col gap-3">
                  {shownVisits.map((v) => (
                    <VisitCard
                      key={v.id}
                      placeId={place.id}
                      visit={v}
                      people={people}
                      onEdit={() => setOpen({ kind: 'visit', visitId: v.id })}
                      onRate={() => setOpen({ kind: 'rate', visit: v })}
                      onAddDish={() => setOpen({ kind: 'dish', visitId: v.id })}
                      onEditDish={(dish) => setOpen({ kind: 'dish', visitId: v.id, dish })}
                    />
                  ))}
                </ul>
              )}
              {transactions.length > 0 ? (
                <section aria-labelledby="place-spending" data-testid="place-spending">
                  <div className="flex items-baseline justify-between gap-3 pb-2">
                    <h3 id="place-spending" className="text-title">
                      {t('places.visit.spending')}
                    </h3>
                    <p className="text-sub tabular-nums text-muted">
                      {t('places.spentTotal', { amount: money(jpy(detail.stats.spent_minor_jpy)) })}
                    </p>
                  </div>
                  <div className="-mx-4 divide-y divide-line border-y border-line">
                    {shownSpending.map((tx) => (
                      <TransactionRow
                        key={tx.id}
                        transaction={tx}
                        // 가게 이름은 모두 같으므로 날짜로 구분한다
                        description={formatLongDate(tx.booked_on, i18n.language)}
                      />
                    ))}
                  </div>
                </section>
              ) : null}
              {!all && (visits.length > FIRST || transactions.length > FIRST) ? (
                <Button block onClick={() => setAll(true)} data-testid="visits-all">
                  {t('places.more')}
                </Button>
              ) : null}
            </div>
          ) : tab === 'photos' ? (
            <Photos items={detail.media} tz={placeTimeZone(place)} />
          ) : null}
          {/* 쓰던 메모가 탭을 옮겨도 남게 한다 */}
          <div hidden={tab !== 'memo'}>
            <MemoPanel place={place} />
          </div>
        </div>
      </div>

      <PlaceInfo place={place} />
      {detail.hotpepper ? <HotPepperInfo shop={detail.hotpepper} /> : null}
      {detail.google ? <GoogleInfo google={detail.google} /> : null}

      {open?.kind === 'visit' && (!open.visitId || openVisit) ? (
        <VisitSheet
          place={place}
          visit={openVisit}
          people={people}
          onClose={close}
          onCreated={(visit) => {
            setTab('visits')
            setOpen({ kind: 'rate', visit })
          }}
        />
      ) : null}
      {open?.kind === 'rate' ? (
        <RatingSheet
          placeId={place.id}
          visit={visits.find((v) => v.id === open.visit.id) ?? open.visit}
          mySub={people.mySub}
          onClose={close}
        />
      ) : null}
      {dishVisit ? (
        <DishSheet
          place={place}
          visit={dishVisit}
          dish={openDish && (dishVisit.dishes.find((d) => d.id === openDish.id) ?? openDish)}
          onClose={close}
        />
      ) : null}
    </div>
  )
}

/** 장소 상세. 두 칸 화면의 오른쪽과 `/places/:placeId`가 함께 쓴다 */
export function PlaceDetail({ id, heading }: { id: string; heading: 'h1' | 'h2' }) {
  const { t } = useTranslation()
  const query = usePlace(id)
  const people = usePeople()
  if (query.data && !people.loading)
    return <Body detail={query.data} people={people} heading={heading} />
  if (query.isError)
    return (
      <div className="p-4">
        <ErrorNotice
          text={errorText(t, query.error)}
          onRetry={() => void query.refetch()}
          retryLabel={t('common.retry')}
        />
      </div>
    )
  return (
    <div className="flex flex-col gap-4 p-4" aria-busy data-testid="place-detail-loading">
      <Skeleton className="h-52" />
      <Skeleton className="h-10 w-60" />
      <Skeleton className="h-40" />
    </div>
  )
}
