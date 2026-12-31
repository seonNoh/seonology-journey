import { useEffect, useMemo, useState } from 'react'
import { Link, useSearchParams } from 'react-router'
import { useTranslation } from 'react-i18next'
import {
  DndContext,
  DragOverlay,
  KeyboardSensor,
  PointerSensor,
  TouchSensor,
  pointerWithin,
  rectIntersection,
  useSensor,
  useSensors,
  type CollisionDetection,
  type DragEndEvent,
  type DragStartEvent,
  type Modifier,
} from '@dnd-kit/core'
import { useCardMutations, useCards, useFailedJobs } from '@/api/hooks'
import type { CardCategory, PlanCard } from '@/api/types'
import { Badge, Button, EmptyState, ErrorNotice, Pill, Skeleton } from '@/components/ui'
import { Icon } from '@/components/Icon'
import { HeaderPortal } from '@/components/HeaderSlots'
import { PresenceDots } from '@/components/PresenceDots'
import { useToast } from '@/components/Toast'
import { TwoPane } from '@/components/TwoPane'
import { useErrorReporter } from '@/hooks/useErrorReporter'
import { useIsDesktop, useMediaQuery } from '@/hooks/useMediaQuery'
import { filterCards, countByDay, nextSortOrder, type DaySelection } from '@/lib/planModel'
import { formatPeriod } from '@/lib/format'
import { useTripCtx } from '@/features/realtime/TripContext'
import { GuidePanel } from '@/features/guide/GuidePanel'
import type { Position } from '@/features/guide/useGeolocation'
import { TripSheet } from '@/features/home/TripSheet'
import { AddMenu, type AddChoice } from '@/features/plan/AddMenu'
import { CardGhost } from '@/features/plan/CardTile'
import { CardSheet } from '@/features/plan/CardSheet'
import { CardViewPanel, CardViewSheet } from '@/features/plan/CardView'
import { CategoryBar } from '@/features/plan/CategoryBar'
import { CategoryBoard } from '@/features/plan/CategoryBoard'
import { DayEditSheet } from '@/features/plan/DayEditSheet'
import { DayStrip } from '@/features/plan/DayStrip'
import { LodgingSearchSheet } from '@/features/plan/LodgingSearchSheet'
import { PlanMap } from '@/features/plan/PlanMap'
import { Timeline } from '@/features/plan/Timeline'
import { TransitSearchSheet } from '@/features/plan/TransitSearchSheet'
import { useDeletedIds } from '@/features/trips/deferredDelete'
import { TripNav } from '@/features/trips/TripNav'

type View = 'board' | 'timeline'

type SheetState =
  | { kind: 'none' }
  | { kind: 'menu' }
  | { kind: 'card'; card?: PlanCard; category?: CardCategory; dayId?: string; voucher?: boolean }
  | { kind: 'transit' }
  | { kind: 'lodging' }
  | { kind: 'trip' }
  | { kind: 'day' }

/** 포인터가 놓인 칸을 먼저 보고, 키보드 끌기처럼 포인터가 없으면 겹침으로 판단한다 */
const collision: CollisionDetection = (args) => {
  const hit = pointerWithin(args)
  return hit.length > 0 ? hit : rectIntersection(args)
}

/**
 * 모바일에서 끄는 동안의 자동 스크롤. 일자 스트립만, 양 끝 8% 안에서 천천히 움직인다.
 * 기본값(양 끝 20%, 가속도 10)은 화면에 보이는 칸 위에서도 스트립을 밀어 다른 일차에 놓이게 한다.
 * 스트립이 화면 위에 고정되어 있어 문서는 스크롤하지 않는다. 문서가 움직이면 고정된 칸의 판정 위치가 그만큼 어긋난다.
 */
const mobileAutoScroll = {
  acceleration: 1,
  threshold: { x: 0.08, y: 0.2 },
  canScroll: (el: Element) => el !== document.scrollingElement,
}

/** 끌 때 보이는 카드(폭 260px)를 포인터 아래에 붙인다. 원본 카드 폭과 달라 어긋나기 때문이다 */
const ghostToPointer: Modifier = ({ activatorEvent, draggingNodeRect, transform }) => {
  if (!draggingNodeRect || !activatorEvent) return transform
  const e = activatorEvent as PointerEvent & TouchEvent
  const p = e.touches ? e.touches[0] : e
  if (!p || typeof p.clientX !== 'number') return transform
  return {
    ...transform,
    x: transform.x + (p.clientX - draggingNodeRect.left) - 130,
    y: transform.y + (p.clientY - draggingNodeRect.top) - 24,
  }
}

export function PlanPage() {
  const { t } = useTranslation()
  const { notify } = useToast()
  const report = useErrorReporter()
  const { trip, days, tripId, room } = useTripCtx()
  const cardsQ = useCards(tripId)
  const deleted = useDeletedIds()
  const cards = useMemo(
    () => (cardsQ.data ?? []).filter((c) => !deleted.has(c.id)),
    [cardsQ.data, deleted],
  )
  const { reorder } = useCardMutations(tripId)
  const failedJobs = useFailedJobs(tripId)
  const isDesktop = useIsDesktop()
  /** 목록과 지도를 함께 보이는 폭 */
  const wide = useMediaQuery('(min-width: 640px)')
  const [sp, setSp] = useSearchParams()
  const day: DaySelection = sp.get('day') ?? 'all'
  const cat = (sp.get('cat') ?? 'all') as CardCategory | 'all'
  const view: View = sp.get('view') === 'board' ? 'board' : 'timeline'
  const [sheet, setSheet] = useState<SheetState>({ kind: 'none' })
  const [dragging, setDragging] = useState<PlanCard | null>(null)
  const [me, setMe] = useState<Position | null>(null)
  const cardParam = sp.get('card')
  /** 보고 있는 카드. 두 칸 화면에서는 주소의 `card`에도 남긴다 */
  const [openId, setOpenId] = useState(cardParam)
  /** 지도를 옮길 카드. 지도에서 고른 핀은 이미 보이므로 옮기지 않는다 */
  const [focusId, setFocusId] = useState(cardParam ?? undefined)
  const close = () => setSheet({ kind: 'none' })

  const setParam = (k: string, v: string, def: string) =>
    setSp(
      (cur) => {
        const n = new URLSearchParams(cur)
        if (v === def) n.delete(k)
        else n.set(k, v)
        return n
      },
      { replace: true },
    )

  // 좁은 화면의 시트는 방문 기록을 쌓는다. 주소에 카드가 남아 있으면 뒤로 가기로 다시 열리므로 지운다.
  // 접거나 펼쳐 폭이 바뀌어도 보고 있던 카드는 유지한다
  useEffect(() => {
    if (cardParam && cardParam !== openId) setOpenId(cardParam)
    if (!wide && cardParam) setParam('card', '', '')
    if (wide && !cardParam && openId) setParam('card', openId, '')
  }, [cardParam, wide]) // eslint-disable-line react-hooks/exhaustive-deps

  const openCard = cards.find((c) => c.id === openId)
  const viewCard = (card: PlanCard) => {
    setOpenId(card.id)
    if (wide) setParam('card', card.id, '')
  }
  const viewFromList = (card: PlanCard) => {
    viewCard(card)
    setFocusId(card.id)
  }
  const closeCard = () => {
    setOpenId(null)
    setFocusId(undefined)
    if (wide) setParam('card', '', '')
  }
  const editCard = (card: PlanCard) => {
    // 좁은 화면에서는 보기 시트를 닫고 수정 시트를 연다
    if (!wide) setOpenId(null)
    setSheet({ kind: 'card', card })
  }

  const sensors = useSensors(
    useSensor(PointerSensor, { activationConstraint: { distance: 6 } }),
    useSensor(TouchSensor, { activationConstraint: { delay: 150, tolerance: 8 } }),
    useSensor(KeyboardSensor),
  )

  const visible = useMemo(() => filterCards(cards, day, cat), [cards, day, cat])
  const counts = useMemo(() => countByDay(cards), [cards])
  const selectedDay = days.find((d) => d.id === day)

  const onDragStart = (e: DragStartEvent) =>
    setDragging((e.active.data.current?.card as PlanCard | undefined) ?? null)
  const onDragEnd = async (e: DragEndEvent) => {
    setDragging(null)
    const card = e.active.data.current?.card as PlanCard | undefined
    const overId = e.over ? String(e.over.id) : ''
    if (!card || !overId.startsWith('day:')) return
    const target = overId.slice(4)
    const dayId = target === 'unassigned' ? null : target
    if ((card.day_id ?? null) === dayId) return
    try {
      await reorder.mutateAsync([
        {
          card_id: card.id,
          version: card.version,
          day_id: dayId,
          sort_order: nextSortOrder(cards, dayId),
        },
      ])
      const d = days.find((x) => x.id === dayId)
      notify(dayId ? t('plan.movedToDay', { day: d?.day_number }) : t('plan.movedToPool'), 'ok')
    } catch (err) {
      report(err, 'card')
    }
  }

  const openNew = (category: CardCategory, voucher = false) => {
    const dayId =
      category === 'visit_candidate'
        ? ''
        : selectedDay
          ? selectedDay.id
          : day === 'unassigned'
            ? ''
            : (days[0]?.id ?? '')
    setSheet({ kind: 'card', category, dayId, voucher })
  }

  const choose = (c: AddChoice) => {
    if (c.kind === 'card') openNew(c.category, c.voucher)
    else setSheet({ kind: c.kind === 'transit-search' ? 'transit' : 'lodging' })
  }

  const defaultDayId = selectedDay?.id ?? days[0]?.id ?? ''
  const ongoing = trip.status === 'ongoing'

  const list = cardsQ.isLoading ? (
    <div className="flex flex-col gap-3" aria-busy>
      <Skeleton className="h-24" />
      <Skeleton className="h-24" />
      <Skeleton className="h-24" />
    </div>
  ) : cardsQ.error ? (
    <ErrorNotice
      text={t('common.error')}
      onRetry={() => cardsQ.refetch()}
      retryLabel={t('common.retry')}
    />
  ) : visible.length === 0 ? (
    <EmptyState
      title={day === 'unassigned' ? t('plan.emptyPool') : t('plan.empty')}
      body={day === 'unassigned' ? t('plan.emptyPoolBody') : t('plan.emptyBody')}
      action={
        <Button
          variant="primary"
          onClick={() => setSheet({ kind: 'menu' })}
          data-testid="empty-add"
        >
          {t('plan.addCard')}
        </Button>
      }
    />
  ) : view === 'board' ? (
    <CategoryBoard cards={visible} onOpen={viewFromList} selectedId={openCard?.id} />
  ) : (
    <Timeline
      cards={visible}
      days={days}
      groupDays={day === 'all'}
      onOpen={viewFromList}
      selectedId={openCard?.id}
    />
  )

  return (
    <DndContext
      sensors={sensors}
      collisionDetection={collision}
      autoScroll={isDesktop ? true : mobileAutoScroll}
      onDragStart={onDragStart}
      onDragEnd={onDragEnd}
      onDragCancel={() => setDragging(null)}
    >
      <HeaderPortal slot="title">{trip.title}</HeaderPortal>
      <HeaderPortal slot="right">
        <PresenceDots partner={room.partner} />
        <button
          type="button"
          onClick={() => setSheet({ kind: 'trip' })}
          aria-label={t('trip.edit')}
          data-testid="trip-edit-mobile"
          className="motion-press flex h-12 w-12 items-center justify-center rounded-pill active:bg-bg-weak lg:hidden"
        >
          <Icon name="square-pen" size={24} />
        </button>
      </HeaderPortal>

      <div className="mx-auto max-w-page px-4 lg:px-8">
        <div className="hidden items-start justify-between gap-6 pt-8 pb-4 lg:flex">
          <div className="min-w-0">
            <div className="mb-2 flex items-center gap-2">
              <Badge
                tone={
                  trip.status === 'ongoing'
                    ? 'ok'
                    : trip.status === 'planning'
                      ? 'primary'
                      : 'neutral'
                }
              >
                {t(`trip.status.${trip.status}`)}
              </Badge>
              <span className="font-mono text-sub text-muted">
                {formatPeriod(trip.start_date, trip.end_date)}
              </span>
              <span className="text-sub text-muted">
                {[...trip.countries, ...trip.regions].join(' · ')}
              </span>
            </div>
            <h1 className="truncate text-title-lg" data-testid="trip-title">
              {trip.title}
            </h1>
          </div>
          <Button
            variant="outline"
            onClick={() => setSheet({ kind: 'trip' })}
            data-testid="trip-edit"
          >
            <Icon name="square-pen" size={20} />
            {t('trip.edit')}
          </Button>
        </div>
      </div>
      <div className="mx-auto max-w-page lg:px-8">
        <TripNav tripId={tripId} />
      </div>

      {(failedJobs.data ?? []).length > 0 ? (
        <div className="mx-auto max-w-page px-4 pt-3 lg:px-8">
          <Link
            to={`/settings?trip=${tripId}#sec-jobs`}
            className="block rounded-input border-l-2 border-warning bg-bg-weak px-3 py-2 text-caption text-text"
            data-testid="failed-jobs-banner"
          >
            {t('jobs.banner', { count: (failedJobs.data ?? []).length })}
          </Link>
        </div>
      ) : null}

      <div className="sticky top-[calc(var(--bar-h)+var(--safe-top))] z-40 border-b border-line bg-bg lg:static">
        <div className="mx-auto max-w-page px-4 lg:px-8">
          <DayStrip
            days={days}
            selected={day}
            onSelect={(s) => setParam('day', s, 'all')}
            counts={counts}
            total={cards.length}
          />
          <CategoryBar selected={cat} onSelect={(c) => setParam('cat', c, 'all')} cards={cards} />
        </div>
      </div>

      <TwoPane
        className="mx-auto max-w-page lg:px-8"
        left={
          <div className="min-w-0 px-4 pb-9 pt-4 lg:pl-0" data-testid="plan-main">
            <div className="mb-4 flex flex-wrap items-center justify-between gap-2">
              <div className="flex gap-1" role="group" aria-label={t('plan.viewLabel')}>
                <Pill
                  active={view === 'board'}
                  onClick={() => setParam('view', 'board', 'timeline')}
                  data-testid="view-board"
                >
                  {t('plan.viewBoard')}
                </Pill>
                <Pill
                  active={view === 'timeline'}
                  onClick={() => setParam('view', 'timeline', 'timeline')}
                  data-testid="view-timeline"
                >
                  {t('plan.viewTimeline')}
                </Pill>
              </div>
              <Button
                variant="primary"
                onClick={() => setSheet({ kind: 'menu' })}
                data-testid="add-card"
              >
                <Icon name="plus" size={20} />
                {t('plan.addCard')}
              </Button>
            </div>

            {selectedDay ? (
              <div
                className="mb-4 flex items-start justify-between gap-3 rounded-card bg-bg-weak p-4"
                data-testid="day-note"
              >
                <div className="min-w-0">
                  <p className="text-body font-medium">
                    Day {selectedDay.day_number}
                    {selectedDay.region_label ? ` · ${selectedDay.region_label}` : ''}
                  </p>
                  {selectedDay.daily_note ? (
                    <p className="whitespace-pre-line text-sub text-muted">
                      {selectedDay.daily_note}
                    </p>
                  ) : (
                    <p className="text-sub text-muted">{t('day.noNote')}</p>
                  )}
                </div>
                <Button size="sm" onClick={() => setSheet({ kind: 'day' })} data-testid="day-edit">
                  {t('common.edit')}
                </Button>
              </div>
            ) : null}

            {list}
          </div>
        }
        right={
          wide ? (
            <aside
              aria-label={t('map.label')}
              className="sticky top-[calc(var(--bar-h)+var(--safe-top)+122px)] flex h-[calc(100dvh-var(--bar-h)-var(--safe-top)-122px)] flex-col gap-3 p-4 lg:top-[calc(var(--bar-h)+var(--safe-top))] lg:h-[calc(100dvh-var(--bar-h)-var(--safe-top))] lg:pr-0"
            >
              {ongoing ? (
                // 카드를 보는 동안에는 가리기만 한다. 위치 공유가 끊기지 않아야 한다
                <div
                  className={
                    openCard ? 'hidden' : 'max-h-[60%] shrink-0 overflow-auto rounded-card'
                  }
                >
                  <GuidePanel trip={trip} cards={cards} room={room} onPosition={setMe} />
                </div>
              ) : null}
              {openCard ? (
                <div className="flex max-h-[60%] shrink-0 flex-col">
                  <CardViewPanel
                    card={openCard}
                    days={days}
                    onClose={closeCard}
                    onEdit={editCard}
                  />
                </div>
              ) : null}
              <PlanMap
                cards={visible}
                partner={room.partner}
                me={me}
                selectedId={openCard?.id}
                focusId={focusId}
                onOpenCard={(id) => {
                  const c = cards.find((x) => x.id === id)
                  if (!c) return
                  setFocusId(undefined)
                  viewCard(c)
                }}
                className="min-h-0 flex-1 overflow-hidden rounded-card border border-line"
              />
            </aside>
          ) : null
        }
      />

      <DragOverlay modifiers={[ghostToPointer]}>
        {dragging ? <CardGhost card={dragging} /> : null}
      </DragOverlay>

      <AddMenu
        open={sheet.kind === 'menu'}
        onClose={close}
        onChoose={(c) => {
          choose(c)
        }}
      />
      {!wide && openCard && sheet.kind === 'none' ? (
        <CardViewSheet
          key={openCard.id}
          card={openCard}
          days={days}
          onClose={closeCard}
          onEdit={editCard}
        />
      ) : null}
      <CardSheet
        key={sheet.kind === 'card' ? (sheet.card?.id ?? 'new') : 'closed'}
        open={sheet.kind === 'card'}
        onClose={close}
        trip={trip}
        days={days}
        card={sheet.kind === 'card' ? sheet.card : null}
        newCategory={sheet.kind === 'card' ? sheet.category : undefined}
        newDayId={sheet.kind === 'card' ? sheet.dayId : undefined}
        voucher={sheet.kind === 'card' && sheet.voucher}
      />
      <TransitSearchSheet
        open={sheet.kind === 'transit'}
        onClose={close}
        trip={trip}
        days={days}
        defaultDayId={defaultDayId}
      />
      <LodgingSearchSheet
        open={sheet.kind === 'lodging'}
        onClose={close}
        trip={trip}
        days={days}
        defaultDayId={defaultDayId}
      />
      <TripSheet open={sheet.kind === 'trip'} onClose={close} trip={trip} />
      <DayEditSheet open={sheet.kind === 'day'} onClose={close} tripId={tripId} day={selectedDay} />
    </DndContext>
  )
}
