import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useMediaInfinite, type MediaFilters } from '@/api/media'
import type { MediaItem } from '@/api/types'
import { Button, EmptyState, ErrorNotice, Skeleton } from '@/components/ui'
import { useDeletedIds } from '@/features/trips/deletedIds'
import { Lightbox } from '../Lightbox'
import { PhotoGrid, type PhotoSelection } from '../PhotoGrid'

/** 크게 보기에서 끝까지 이만큼 남으면 다음 쪽을 읽는다 */
const AHEAD = 8

/** 문장 검색의 결과. 서버가 관련 있는 순서로 보내므로 날짜로 묶거나 다시 정렬하지 않는다 */
export function SearchResults({
  filters,
  cardTitle,
  tz,
  selection,
}: {
  filters: MediaFilters
  cardTitle: (m: MediaItem) => string | undefined
  tz: string
  selection: PhotoSelection
}) {
  const { t } = useTranslation()
  const hidden = useDeletedIds()
  const media = useMediaInfinite(filters)
  const [viewer, setViewer] = useState<number | null>(null)
  const items = useMemo(
    () =>
      media.data?.pages
        .flatMap((p) => p.items)
        .filter((m) => m.media_type !== 'voucher' && !hidden.has(m.id)) ?? [],
    [media.data, hidden],
  )
  const more = () => {
    if (media.hasNextPage && !media.isFetchingNextPage) void media.fetchNextPage()
  }
  const view = (i: number) => {
    setViewer(i)
    if (i >= items.length - AHEAD) more()
  }

  if (media.isLoading)
    return (
      <div className="grid grid-cols-3 gap-0.5 sm:grid-cols-4 lg:grid-cols-6" aria-busy>
        {Array.from({ length: 6 }, (_, i) => (
          <Skeleton key={i} className="aspect-square rounded-none" />
        ))}
      </div>
    )
  if (media.error && !media.data)
    return (
      <ErrorNotice
        text={t('common.error')}
        onRetry={() => void media.refetch()}
        retryLabel={t('common.retry')}
      />
    )
  return (
    <section className="flex flex-col gap-6" data-testid="search-results">
      {items.length === 0 && !media.hasNextPage ? (
        <EmptyState title={t('gallery.noResults')} />
      ) : (
        <PhotoGrid
          items={items}
          tz={tz}
          cardTitle={cardTitle}
          selection={selection}
          onOpen={(m) => view(items.indexOf(m))}
        />
      )}
      {media.hasNextPage ? (
        <Button
          variant="outline"
          onClick={more}
          disabled={media.isFetchingNextPage}
          className="self-center"
          data-testid="gallery-more"
        >
          {t('gallery.more')}
        </Button>
      ) : null}
      {viewer !== null ? (
        <Lightbox
          items={items}
          index={viewer}
          onIndex={view}
          onClose={() => setViewer(null)}
          cardTitle={cardTitle}
          tz={tz}
        />
      ) : null}
    </section>
  )
}
