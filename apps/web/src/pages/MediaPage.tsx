import { useEffect, useRef, useState } from 'react'
import { useNavigate, useParams, useSearchParams } from 'react-router'
import { useTranslation } from 'react-i18next'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError } from '@/api/client'
import { qk } from '@/api/keys'
import { fetchMediaDetail, mediaRangeOptions, useMediaDetail, useMediaMutations } from '@/api/media'
import { useTrip, useTrips } from '@/api/hooks'
import type { MediaDetail } from '@/api/types'
import { HeaderPortal } from '@/components/HeaderSlots'
import { Icon } from '@/components/Icon'
import { Badge, Button, EmptyState, ErrorNotice, Skeleton } from '@/components/ui'
import { isTyping } from '@/features/media/grid/keys'
import { MediaInfo } from '@/features/media/grid/MediaInfo'
import { MediaSheets, type MediaSheetKind } from '@/features/media/grid/MediaSheets'
import { MediaStage } from '@/features/media/grid/MediaStage'
import { useBatchActions } from '@/features/media/grid/selection'
import { useErrorReporter } from '@/hooks/useErrorReporter'
import { formatLongDate } from '@/lib/format'

/** 앱 안에서 왔으면 이전 화면으로, 주소로 바로 열었으면 사진 목록으로 간다 */
function useBack() {
  const nav = useNavigate()
  return () => {
    const idx = (window.history.state as { idx?: number } | null)?.idx ?? 0
    void (idx > 0 ? nav(-1) : nav('/gallery'))
  }
}

function MediaView({ detail, back }: { detail: MediaDetail; back: () => void }) {
  const { t, i18n } = useTranslation()
  const nav = useNavigate()
  const report = useErrorReporter()
  const { patch } = useMediaMutations()
  const { trash, restore } = useBatchActions()
  const [sp] = useSearchParams()
  const [sheet, setSheet] = useState<MediaSheetKind | null>(null)
  const [busy, setBusy] = useState(false)
  const m = { ...detail.media, variants: detail.variants }
  const deleted = !!(detail.deleted_at ?? m.deleted_at)
  const trip = useTrip(m.trip_id ?? undefined).data
  const tripTitle = useTrips().data?.find((x) => x.id === m.trip_id)?.title
  const startMs = Number(sp.get('ms')) || undefined

  // 좌우로 넘기는 사진은 같은 여행의 같은 날짜이다
  const date = m.taken_on
  const sameDay = useQuery({
    ...mediaRangeOptions({ tripId: m.trip_id ?? undefined, from: date ?? '', to: date ?? '' }),
    enabled: !!date && !deleted,
  }).data?.filter((x) => x.media_type !== 'voucher')
  const at = sameDay?.findIndex((x) => x.id === m.id) ?? -1
  const previous = at > 0 ? sameDay?.[at - 1] : undefined
  const next = at >= 0 ? sameDay?.[at + 1] : undefined
  const qc = useQueryClient()
  const beside = [previous?.id, next?.id].filter((id) => id !== undefined).join()
  useEffect(() => {
    // 넘길 때마다 빈 화면이 나오지 않도록 앞뒤 사진을 미리 읽는다
    for (const id of beside ? beside.split(',') : [])
      void qc.prefetchQuery({
        queryKey: qk.mediaDetail(id),
        queryFn: ({ signal }) => fetchMediaDetail(id, signal),
        staleTime: 60_000,
      })
  }, [qc, beside])
  const open = (id: string | undefined) => {
    if (id) void nav(`/media/${id}`, { replace: true })
  }

  const toggleFavorite = async () => {
    if (deleted || patch.isPending) return
    try {
      await patch.mutateAsync({
        id: m.id,
        body: { version: m.version, is_favorite: !m.is_favorite },
      })
    } catch (e) {
      report(e, 'media')
    }
  }
  const run = async (action: () => Promise<boolean>) => {
    setBusy(true)
    await action()
    setBusy(false)
  }

  const onKey = useRef<(e: KeyboardEvent) => void>(() => {})
  useEffect(() => {
    onKey.current = (e) => {
      if (isTyping(e) || document.querySelector('[aria-modal="true"]')) return
      if (e.key === 'ArrowLeft') open(previous?.id)
      if (e.key === 'ArrowRight') open(next?.id)
      if (e.key === 'Escape') back()
      if (e.key.toLowerCase() === 'f' && !e.repeat) void toggleFavorite()
    }
  })
  useEffect(() => {
    // 시트를 닫는 Escape가 이 화면까지 닫지 않도록 시트보다 먼저 확인한다
    const listener = (e: KeyboardEvent) => onKey.current(e)
    document.addEventListener('keydown', listener, { capture: true })
    return () => document.removeEventListener('keydown', listener, { capture: true })
  }, [])

  const arrow =
    'absolute top-1/2 z-10 flex h-12 w-12 -translate-y-1/2 items-center justify-center rounded-pill bg-scrim text-on-scrim hover:bg-scrim-hover'
  return (
    <>
      <HeaderPortal slot="title">
        {date ? formatLongDate(date, i18n.language) : t('gallery.lightbox')}
      </HeaderPortal>
      <div className="grid gap-6 py-4 lg:grid-cols-[minmax(0,1fr)_360px] lg:pt-8">
        <div className="relative flex h-[60dvh] items-center justify-center overflow-hidden rounded-card bg-scrim text-on-scrim lg:h-[calc(100dvh-var(--bar-h)-64px)]">
          <MediaStage
            item={m}
            active={sheet === null}
            startMs={startMs}
            onSwipe={(step) => open((step > 0 ? next : previous)?.id)}
          />
          {previous ? (
            <button
              type="button"
              onClick={() => open(previous.id)}
              aria-label={t('gallery.prev')}
              data-testid="media-prev"
              className={`${arrow} left-2`}
            >
              <Icon name="chevron-left" size={24} />
            </button>
          ) : null}
          {next ? (
            <button
              type="button"
              onClick={() => open(next.id)}
              aria-label={t('gallery.next')}
              data-testid="media-next"
              className={`${arrow} right-2`}
            >
              <Icon name="chevron-right" size={24} />
            </button>
          ) : null}
        </div>
        <div className="flex flex-col gap-6">
          <div className="flex flex-wrap items-center gap-2">
            {/* 넓은 화면의 위쪽 막대에는 뒤로 버튼이 없다 */}
            <Button
              variant="ghost"
              onClick={back}
              aria-label={t('common.back')}
              data-testid="media-back"
              className="max-lg:hidden"
            >
              <Icon name="chevron-left" size={20} />
            </Button>
            {deleted ? (
              <>
                <Badge>{t('gallery.inTrash')}</Badge>
                <Button
                  variant="primary"
                  disabled={busy}
                  onClick={() => void run(() => restore([m]))}
                  data-testid="media-restore"
                >
                  <Icon name="undo-2" size={20} />
                  {t('gallery.restore')}
                </Button>
              </>
            ) : (
              <>
                <Button
                  aria-pressed={m.is_favorite}
                  onClick={() => void toggleFavorite()}
                  data-testid="media-favorite"
                >
                  <Icon name={m.is_favorite ? 'heart-filled' : 'heart'} size={20} />
                  {t('gallery.favorite')}
                </Button>
                <Button
                  disabled={busy}
                  onClick={() => void run(() => trash([m]))}
                  data-testid="media-trash"
                >
                  <Icon name="trash-2" size={20} />
                  {t('gallery.toTrash')}
                </Button>
              </>
            )}
          </div>
          <MediaInfo
            media={m}
            detail={detail}
            tripTitle={tripTitle}
            tz={trip?.trip.timezone ?? 'Asia/Tokyo'}
            onSheet={setSheet}
          />
        </div>
      </div>
      <MediaSheets media={m} detail={detail} open={sheet} onClose={() => setSheet(null)} />
    </>
  )
}

/** `/media/:mediaId`. 사진이나 동영상 한 장. `?ms=`가 있으면 동영상을 그 시각부터 재생한다 */
export function MediaPage() {
  const { t } = useTranslation()
  const { mediaId } = useParams()
  const { data, error, refetch } = useMediaDetail(mediaId)
  const back = useBack()
  return (
    <div className="mx-auto max-w-page px-4 lg:px-8" data-testid="media-page">
      <h1 className="sr-only">{t('gallery.lightbox')}</h1>
      {data ? (
        <MediaView detail={data} back={back} />
      ) : error instanceof ApiError && error.status === 404 ? (
        <EmptyState
          title={t('gallery.notFound')}
          action={<Button onClick={back}>{t('common.back')}</Button>}
        />
      ) : error ? (
        <div className="py-4">
          <ErrorNotice
            text={t('common.error')}
            onRetry={() => void refetch()}
            retryLabel={t('common.retry')}
          />
        </div>
      ) : (
        <Skeleton className="my-4 h-[60dvh] rounded-card" />
      )}
    </div>
  )
}
