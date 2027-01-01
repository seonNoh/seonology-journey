import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'
import { usePlaces } from '@/api/places'
import type { SavedPlace } from '@/api/types'
import { Card } from '@/components/Card'
import { HeaderPortal } from '@/components/HeaderSlots'
import { Icon } from '@/components/Icon'
import { LazyMap } from '@/components/LazyMap'
import { TwoPane } from '@/components/TwoPane'
import { Button, EmptyState, ErrorNotice, Skeleton } from '@/components/ui'
import { PlaceDetail } from '@/features/places/detail/PlaceDetail'
import { readable } from '@/features/places/detail/text'
import { placeMarkers } from '@/features/places/list/markers'
import { PlaceFilters, PlaceShortcuts, StatusChips } from '@/features/places/list/PlaceFilters'
import { PlaceList, SavedPlaceRow } from '@/features/places/list/PlaceList'
import { usePlaceParams } from '@/features/places/list/usePlaceParams'
import { RegisterSheet } from '@/features/places/register/RegisterSheet'
import { errorText } from '@/hooks/useErrorReporter'
import { useMediaQuery } from '@/hooks/useMediaQuery'

const NONE: SavedPlace[] = []

const PANE =
  'sticky top-[calc(var(--bar-h)+var(--safe-top))] flex h-[calc(100dvh-var(--bar-h)-var(--safe-top)-var(--float-bottom))] flex-col sm:h-[calc(100dvh-var(--bar-h)-var(--safe-top))]'

/**
 * 장소 목록과 지도. `?status=&category=&area=&q=&add=1`
 * 넓은 화면은 고른 장소의 상세를 지도 아래에 열고(`?place=`), 좁은 화면은 상세 화면으로 옮긴다.
 */
export function PlacesPage() {
  const { t, i18n } = useTranslation()
  const lang = i18n.language
  const nav = useNavigate()
  const params = usePlaceParams()
  const { set, place: selectedId, map: mapOpen, add } = params
  const wide = useMediaQuery('(min-width: 640px)')
  const query = usePlaces(params.filters)
  const list = useRef<HTMLUListElement>(null)
  const [hoverId, setHoverId] = useState<string | null>(null)
  /** 좁은 화면의 지도에서 누른 핀. 목록으로 돌아가면 그 행을 보인다 */
  const picked = useRef<string | null>(null)

  const places = useMemo(
    () => query.data?.pages.flatMap((p) => p.items) ?? NONE,
    [query.data?.pages],
  )
  // 배열이 바뀌면 지도가 전체 범위로 돌아간다. 가리킨 항목은 hoverId로만 넘긴다
  const markers = useMemo(() => placeMarkers(places, lang, t), [places, lang, t])

  // 주소의 add는 열자마자 지운다. 남겨 두면 뒤로 갈 때 등록 창이 다시 열린다
  const [adding, setAdding] = useState(false)
  if (add && !adding) setAdding(true)
  useEffect(() => {
    if (add) set({ add: undefined })
  }, [add, set])

  const scrollToRow = useCallback((id: string) => {
    const rows = list.current?.querySelectorAll<HTMLElement>('[data-row-id]') ?? []
    for (const row of rows) if (row.dataset.rowId === id) row.scrollIntoView?.({ block: 'nearest' })
  }, [])

  const select = useCallback((id: string) => set({ place: id, view: undefined }), [set])
  const onMarkerClick = (id: string) => {
    if (wide) {
      select(id)
      scrollToRow(id)
    } else {
      picked.current = id
      set({ place: id })
    }
  }
  const listVisible = wide || (!mapOpen && !selectedId)
  useEffect(() => {
    if (!listVisible || !picked.current) return
    scrollToRow(picked.current)
    picked.current = null
  }, [listVisible, scrollToRow])

  const onRegistered = (id: string, visited: boolean) => {
    setAdding(false)
    const visit = visited ? '1' : undefined
    if (wide) set({ place: id, view: undefined, visit })
    else void nav(`/places/${id}${visit ? '?visit=1' : ''}`, { replace: true })
  }

  const areaName =
    readable(places.find((p) => p.area_code === params.area)?.area_name, lang) ??
    t('places.areaFilter')
  const selected = places.find((p) => p.id === selectedId)
  const showMap = wide || mapOpen
  const showDetail = selectedId && (wide || !mapOpen)

  const left = (
    <div className="flex flex-col gap-4 px-4 py-6">
      <div className="flex min-h-12 items-center justify-between gap-2">
        <h1 className="text-title-lg max-lg:sr-only">{t('places.title')}</h1>
        <Button
          variant="primary"
          onClick={() => setAdding(true)}
          data-testid="place-add"
          className="max-lg:order-last"
        >
          <Icon name="plus" size={20} />
          {t('places.add')}
        </Button>
        <Button
          className="sm:hidden"
          onClick={() => set({ view: 'map' })}
          data-testid="place-show-map"
        >
          <Icon name="map" size={20} />
          {t('places.showMap')}
        </Button>
      </div>
      <PlaceShortcuts />
      <PlaceFilters params={params} areaName={areaName} />
      {query.isError && places.length === 0 ? (
        <ErrorNotice
          text={errorText(t, query.error)}
          onRetry={() => void query.refetch()}
          retryLabel={t('common.retry')}
        />
      ) : query.isLoading ? (
        <div className="flex flex-col gap-2" aria-busy data-testid="place-loading">
          {[0, 1, 2, 3].map((n) => (
            <Skeleton key={n} className="h-[76px]" />
          ))}
        </div>
      ) : places.length === 0 ? (
        <EmptyState
          title={t(params.filtered ? 'places.noMatch' : 'places.empty')}
          body={params.filtered ? undefined : t('places.emptyBody')}
          action={
            params.filtered ? (
              <Button
                onClick={() =>
                  set({ status: undefined, category: undefined, area: undefined, q: undefined })
                }
                data-testid="place-clear"
              >
                {t('places.clearFilters')}
              </Button>
            ) : undefined
          }
        />
      ) : (
        <PlaceList
          ref={list}
          places={places}
          selectedId={selectedId}
          onSelect={wide ? select : undefined}
          onHover={setHoverId}
        />
      )}
      {query.hasNextPage ? (
        <Button
          block
          disabled={query.isFetchingNextPage}
          onClick={() => void query.fetchNextPage()}
          data-testid="place-more"
        >
          {t('places.more')}
        </Button>
      ) : null}
    </div>
  )

  const right = (
    <div className={showMap ? PANE : ''}>
      {showMap && !wide ? (
        <div className="flex items-center justify-between gap-2 px-4 py-2">
          <StatusChips params={params} />
          <Button
            size="sm"
            onClick={() => set({ view: undefined, place: undefined })}
            data-testid="place-show-list"
          >
            {t('places.showList')}
          </Button>
        </div>
      ) : null}
      {showMap ? (
        <div className={`relative ${showDetail ? 'h-[35%] shrink-0' : 'min-h-0 flex-1'}`}>
          <LazyMap
            markers={markers}
            selectedId={selectedId ?? null}
            hoverId={hoverId}
            focusId={selected?.id}
            onMarkerClick={onMarkerClick}
            ariaLabel={t('places.mapLabel')}
            fallbackText={t('map.unavailable')}
            className="h-full w-full"
          />
          {!wide && selected ? (
            // 오른쪽 아래의 기록 버튼을 비켜 둔다
            <Card
              padded={false}
              className="absolute inset-x-4 bottom-[72px]"
              data-testid="place-map-card"
            >
              <SavedPlaceRow place={selected} to={`/places/${selected.id}`} />
            </Card>
          ) : null}
        </div>
      ) : null}
      {showDetail ? (
        <div
          className={
            wide
              ? // 끝까지 내리면 떠 있는 기록 버튼을 비킨다. 넓은 화면에는 그 버튼이 없다
                'min-h-0 flex-1 overflow-auto border-t border-line max-lg:pb-[calc(var(--float-bottom)+56px)]'
              : ''
          }
          data-testid="place-pane"
        >
          <div className="flex justify-end px-2 pt-2">
            <button
              type="button"
              aria-label={t('places.closeDetail')}
              onClick={() => set({ place: undefined })}
              data-testid="place-close"
              className="motion-press flex h-12 w-12 items-center justify-center rounded-pill text-text-sub hover:bg-bg-weak active:bg-bg-soft"
            >
              <Icon name="x" size={24} />
            </button>
          </div>
          <PlaceDetail key={selectedId} id={selectedId} heading="h2" />
        </div>
      ) : null}
    </div>
  )

  return (
    <div data-testid="places-page">
      <HeaderPortal slot="title">{t('places.title')}</HeaderPortal>
      <TwoPane
        left={left}
        right={right}
        narrow={!wide && (mapOpen || selectedId) ? 'right' : 'left'}
      />
      {adding ? <RegisterSheet onClose={() => setAdding(false)} onDone={onRegistered} /> : null}
    </div>
  )
}
