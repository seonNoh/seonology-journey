import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useNavigate } from 'react-router'
import { useAlbums } from '@/api/albums'
import { HeaderPortal } from '@/components/HeaderSlots'
import { Icon } from '@/components/Icon'
import { useToast } from '@/components/Toast'
import { Button, EmptyState, ErrorNotice, Skeleton } from '@/components/ui'
import { AlbumCover } from '@/features/media/albums/AlbumCover'
import { AlbumFormSheet } from '@/features/media/albums/AlbumFormSheet'
import { errorText } from '@/hooks/useErrorReporter'

/** `/albums`. 앨범 목록 */
export function AlbumsPage() {
  const { t } = useTranslation()
  const nav = useNavigate()
  const { notify } = useToast()
  const query = useAlbums()
  const [creating, setCreating] = useState(false)
  const albums = query.data ?? []
  return (
    <div className="mx-auto max-w-page px-4 py-6 lg:px-8" data-testid="albums-page">
      <HeaderPortal slot="title">{t('albums.title')}</HeaderPortal>
      <div className="flex min-h-12 items-center justify-between gap-2 pb-4">
        <h1 className="text-title-lg max-lg:sr-only">{t('albums.title')}</h1>
        <Button variant="primary" onClick={() => setCreating(true)} data-testid="album-new">
          <Icon name="plus" size={20} />
          {t('albums.create')}
        </Button>
      </div>
      {query.isError && !query.data ? (
        <ErrorNotice
          text={errorText(t, query.error)}
          onRetry={() => void query.refetch()}
          retryLabel={t('common.retry')}
        />
      ) : query.isLoading ? (
        <div className="grid grid-cols-2 gap-4 sm:grid-cols-3 lg:grid-cols-4" aria-busy>
          <Skeleton className="aspect-square" />
          <Skeleton className="aspect-square" />
        </div>
      ) : albums.length === 0 ? (
        <EmptyState title={t('albums.empty')} body={t('albums.emptyBody')} />
      ) : (
        <ul className="grid grid-cols-2 gap-x-4 gap-y-6 sm:grid-cols-3 lg:grid-cols-4">
          {albums.map((a) => (
            <li key={a.id}>
              <Link
                to={`/albums/${a.id}`}
                className="motion-press flex flex-col gap-2 rounded-button hover:bg-bg-weak"
                data-testid="album-card"
                data-album-id={a.id}
              >
                <AlbumCover album={a} className="aspect-square w-full rounded-button" />
                <span className="flex flex-col px-1 pb-1">
                  <span className="truncate text-body font-semibold">{a.title}</span>
                  <span className="text-sub text-muted">
                    {t('albums.count', { n: a.item_count })}
                  </span>
                </span>
              </Link>
            </li>
          ))}
        </ul>
      )}
      {creating ? (
        <AlbumFormSheet
          onClose={() => setCreating(false)}
          onDone={(album) => {
            setCreating(false)
            notify(t('albums.created'), 'ok')
            void nav(`/albums/${album.id}`)
          }}
        />
      ) : null}
    </div>
  )
}
