import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { useParams } from 'react-router'
import { useMediaCleanup } from '@/api/media'
import { useTrips } from '@/api/trips'
import { HeaderPortal } from '@/components/HeaderSlots'
import { Button, EmptyState, ErrorNotice, Skeleton } from '@/components/ui'
import { CleanupCard } from '@/features/media/cleanup/CleanupCard'
import { useMediaTrash } from '@/features/media/trash/useMediaTrash'
import { useDeletedIds } from '@/features/trips/deletedIds'
import { errorText } from '@/hooks/useErrorReporter'

/** `/gallery/cleanup`과 `/trips/:tripId/gallery/cleanup`. 정리할 사진의 묶음 */
export function CleanupPage() {
  const { t } = useTranslation()
  const { tripId } = useParams()
  const trips = useTrips()
  const deleted = useDeletedIds()
  const query = useMediaCleanup(tripId)
  const { trash, busy } = useMediaTrash()
  const trip = trips.data?.find((x) => x.id === tripId)

  const groups = useMemo(
    () =>
      (query.data?.pages.flatMap((p) => p.items) ?? [])
        .map((group) => ({ group, items: group.items.filter((m) => !deleted.has(m.id)) }))
        // 기다리는 삭제 때문에 대표만 남은 묶음은 정리할 것이 없다
        .filter(({ group, items }) => items.some((m) => !group.keep_ids.includes(m.id))),
    [query.data, deleted],
  )

  return (
    <div
      className="mx-auto flex max-w-page flex-col gap-4 px-4 py-6 lg:px-8"
      data-testid="cleanup-page"
    >
      <HeaderPortal slot="title">{t('cleanup.title')}</HeaderPortal>
      <div className="flex flex-col gap-1">
        <h1 className="text-title-lg max-lg:sr-only">{t('cleanup.title')}</h1>
        {trip ? <p className="text-body font-semibold">{trip.title}</p> : null}
        <p className="text-sub text-muted">{t('cleanup.hint')}</p>
      </div>
      {query.isError && !query.data ? (
        <ErrorNotice
          text={errorText(t, query.error)}
          onRetry={() => void query.refetch()}
          retryLabel={t('common.retry')}
        />
      ) : query.isLoading ? (
        <div className="flex flex-col gap-4" aria-busy>
          <Skeleton className="h-64" />
          <Skeleton className="h-64" />
        </div>
      ) : groups.length === 0 && !query.hasNextPage ? (
        <EmptyState title={t('cleanup.empty')} />
      ) : (
        groups.map(({ group, items }) => (
          <CleanupCard
            key={`${group.kind}:${group.media_ids[0]}`}
            group={group}
            items={items}
            busy={busy}
            onTrash={(x) => void trash(x)}
          />
        ))
      )}
      {query.hasNextPage ? (
        <Button
          className="self-center"
          disabled={query.isFetchingNextPage}
          onClick={() => void query.fetchNextPage()}
          data-testid="cleanup-more"
        >
          {t('cleanup.more')}
        </Button>
      ) : null}
    </div>
  )
}
