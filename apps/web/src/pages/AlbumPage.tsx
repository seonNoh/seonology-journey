import { useTranslation } from 'react-i18next'
import { Link, useParams } from 'react-router'
import { useAlbums } from '@/api/albums'
import { HeaderPortal } from '@/components/HeaderSlots'
import { ListRow } from '@/components/ListRow'
import { TwoPane } from '@/components/TwoPane'
import { EmptyState, ErrorNotice, Skeleton } from '@/components/ui'
import { AlbumCover } from '@/features/media/albums/AlbumCover'
import { AlbumView } from '@/features/media/albums/AlbumView'
import { errorText } from '@/hooks/useErrorReporter'

/** `/albums/:albumId`. 640px 이상은 왼쪽에 앨범 목록을 함께 둔다 */
export function AlbumPage() {
  const { t } = useTranslation()
  const { albumId } = useParams()
  const query = useAlbums()
  const album = query.data?.find((a) => a.id === albumId)

  const left = (
    <nav aria-label={t('albums.title')} className="flex flex-col gap-2 py-6">
      <h2 className="px-4 text-title">
        <Link to="/albums" className="inline-flex min-h-12 items-center" data-testid="albums-link">
          {t('albums.title')}
        </Link>
      </h2>
      <ul className="divide-y divide-line">
        {query.data?.map((a) => (
          <li key={a.id}>
            <ListRow
              to={`/albums/${a.id}`}
              leading={<AlbumCover album={a} className="h-12 w-12 rounded-cell" />}
              title={a.title}
              subtitle={t('albums.count', { n: a.item_count })}
              selected={a.id === albumId}
              testId="album-row"
            />
          </li>
        ))}
      </ul>
    </nav>
  )
  const right = album ? (
    // 다른 앨범으로 옮기면 고른 사진과 열어 둔 창을 남기지 않는다
    <AlbumView key={album.id} album={album} />
  ) : (
    <div className="px-4 py-6 lg:px-8">
      {query.isError ? (
        <ErrorNotice
          text={errorText(t, query.error)}
          onRetry={() => void query.refetch()}
          retryLabel={t('common.retry')}
        />
      ) : query.isLoading || query.isFetching ? (
        <Skeleton className="h-48" />
      ) : (
        <EmptyState
          title={t('albums.notFound')}
          action={
            <Link
              to="/albums"
              className="inline-flex min-h-12 items-center font-semibold text-brand-text"
            >
              {t('albums.toList')}
            </Link>
          }
        />
      )}
    </div>
  )
  return (
    <div data-testid="album-page">
      <HeaderPortal slot="title">{album?.title ?? t('albums.title')}</HeaderPortal>
      <TwoPane
        left={left}
        right={right}
        narrow="right"
        className="sm:min-h-[calc(100dvh-var(--bar-h)-var(--safe-top))]"
      />
    </div>
  )
}
