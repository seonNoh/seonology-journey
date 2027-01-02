import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'
import { useMediaInfinite } from '@/api/media'
import { useTrips } from '@/api/trips'
import type { Album } from '@/api/types'
import { ConfirmDialog } from '@/components/ConfirmDialog'
import { Icon } from '@/components/Icon'
import { useToast } from '@/components/Toast'
import { Button, EmptyState, ErrorNotice, Skeleton } from '@/components/ui'
import { DownloadSheet } from '@/features/media/download/DownloadSheet'
import { Lightbox } from '@/features/media/Lightbox'
import { ShareSheet } from '@/features/share'
import { useDeletedIds } from '@/features/trips/deletedIds'
import { errorText } from '@/hooks/useErrorReporter'
import { AddPhotosSheet } from './AddPhotosSheet'
import { AlbumFormSheet } from './AlbumFormSheet'
import { AlbumPhotos } from './AlbumPhotos'
import { moveTo, sortByOrder } from './order'
import { useAlbumActions } from './useAlbumActions'

type Panel = 'add' | 'rename' | 'delete' | 'share' | 'download'

const NONE: ReadonlySet<string> = new Set()

/** 앨범 하나. 편집을 켜면 순서, 표지, 사진 빼기를 할 수 있다 */
export function AlbumView({ album }: { album: Album }) {
  const { t } = useTranslation()
  const nav = useNavigate()
  const { notify } = useToast()
  const trips = useTrips()
  const deleted = useDeletedIds()
  const media = useMediaInfinite({ albumId: album.id })
  const { change, reorder, edit, remove, busy } = useAlbumActions()
  const [panel, setPanel] = useState<Panel | null>(null)
  const [editing, setEditing] = useState(false)
  const [selected, setSelected] = useState(NONE)
  /** 저장하는 동안 먼저 보일 순서 */
  const [order, setOrder] = useState<string[] | null>(null)
  const [viewer, setViewer] = useState<number | null>(null)
  const close = () => setPanel(null)

  const items = useMemo(() => {
    const loaded = media.data?.pages.flatMap((p) => p.items).filter((m) => !deleted.has(m.id)) ?? []
    return order ? sortByOrder(loaded, order) : loaded
  }, [media.data, deleted, order])
  const trip = trips.data?.find((x) => x.id === album.trip_id)
  // 다른 기기가 앨범에서 뺀 사진은 고른 것으로 세지 않는다
  const chosen = items.filter((m) => selected.has(m.id))
  const one = chosen.length === 1 ? items.indexOf(chosen[0]) : -1

  const toggle = (id: string) =>
    setSelected((cur) => {
      const next = new Set(cur)
      if (!next.delete(id)) next.add(id)
      return next
    })
  const move = async (id: string, target: string | undefined) => {
    if (!target || busy) return
    // 불러오지 않은 사진까지 모두 보내야 하므로 앨범이 가진 전체 순서를 고친다
    const next = moveTo(album.media_ids, id, target)
    setOrder(next)
    await reorder(album, next)
    setOrder(null)
  }
  const takeOut = async () => {
    const ids = chosen.map((m) => m.id)
    if (!(await change(album, { remove: ids }))) return
    setSelected(NONE)
    notify(t('albums.removed', { n: ids.length }), 'ok', {
      action: {
        label: t('common.undo'),
        onAction: () => void change(album, { add: ids }),
      },
    })
  }
  const setCover = async () => {
    if (!(await edit(album, { cover_media_id: chosen[0].id }))) return
    setSelected(NONE)
    notify(t('albums.coverSaved'), 'ok')
  }
  const drop = async () => {
    close()
    if (!(await remove(album.id))) return
    notify(t('albums.deleted'), 'ok')
    void nav('/albums', { replace: true })
  }

  return (
    <div className="flex flex-col gap-4 px-4 py-6 lg:px-8" data-testid="album-view">
      <div className="flex flex-col gap-1">
        <h1 className="break-words text-title-lg" data-testid="album-title">
          {album.title}
        </h1>
        <p className="text-sub text-muted">
          <span data-testid="album-count">{t('albums.count', { n: album.item_count })}</span>
          {trip ? ` · ${trip.title}` : ''}
        </p>
      </div>

      {editing ? (
        <div
          className="sticky top-[calc(var(--bar-h)+var(--safe-top))] z-10 -mx-4 flex flex-col gap-2 border-b border-line bg-bg px-4 py-2 lg:-mx-8 lg:px-8"
          data-testid="album-toolbar"
        >
          <div className="flex items-center justify-between gap-2">
            <p className="text-body font-semibold" aria-live="polite">
              {t('albums.selected', { n: chosen.length })}
            </p>
            <Button
              variant="primary"
              onClick={() => {
                setEditing(false)
                setSelected(NONE)
              }}
              data-testid="album-edit-done"
            >
              {t('albums.done')}
            </Button>
          </div>
          {chosen.length === 0 ? (
            <p className="text-sub text-muted">{t('albums.editHint')}</p>
          ) : (
            <div className="flex flex-wrap gap-2">
              {/* 저장하는 동안 disabled로 바꾸면 자판의 초점을 잃으므로 누름만 무시한다 */}
              <Button
                disabled={one <= 0}
                aria-disabled={busy}
                onClick={() => void move(items[one].id, items[one - 1]?.id)}
                data-testid="album-forward"
              >
                {t('albums.forward')}
              </Button>
              <Button
                disabled={one < 0 || one === items.length - 1}
                aria-disabled={busy}
                onClick={() => void move(items[one].id, items[one + 1]?.id)}
                data-testid="album-backward"
              >
                {t('albums.backward')}
              </Button>
              <Button
                disabled={one < 0 || busy}
                onClick={() => void setCover()}
                data-testid="album-set-cover"
              >
                {t('albums.setCover')}
              </Button>
              <Button disabled={busy} onClick={() => void takeOut()} data-testid="album-take-out">
                {t('albums.removePhotos')}
              </Button>
            </div>
          )}
        </div>
      ) : (
        <div className="flex flex-wrap gap-2">
          <Button variant="primary" onClick={() => setPanel('add')} data-testid="album-add">
            <Icon name="plus" size={20} />
            {t('albums.addPhotos')}
          </Button>
          <Button onClick={() => setPanel('share')} data-testid="album-share">
            <Icon name="share-2" size={20} />
            {t('albums.share')}
          </Button>
          {items.length > 0 ? (
            <>
              <Button onClick={() => setPanel('download')} data-testid="album-download">
                {t('albums.download')}
              </Button>
              <Button onClick={() => setEditing(true)} data-testid="album-edit">
                {t('albums.edit')}
              </Button>
            </>
          ) : null}
          <Button onClick={() => setPanel('rename')} data-testid="album-rename">
            {t('albums.rename')}
          </Button>
          <Button variant="danger" onClick={() => setPanel('delete')} data-testid="album-delete">
            {t('albums.delete')}
          </Button>
        </div>
      )}

      {media.isError && items.length === 0 ? (
        <ErrorNotice
          text={errorText(t, media.error)}
          onRetry={() => void media.refetch()}
          retryLabel={t('common.retry')}
        />
      ) : media.isLoading ? (
        <div className="grid grid-cols-3 gap-0.5" aria-busy>
          <Skeleton className="aspect-square" />
          <Skeleton className="aspect-square" />
          <Skeleton className="aspect-square" />
        </div>
      ) : items.length === 0 ? (
        <EmptyState title={t('albums.noPhotos')} />
      ) : (
        <AlbumPhotos
          items={items}
          coverId={album.cover_media_id ?? album.media_ids[0]}
          editing={editing}
          selected={selected}
          locked={busy}
          onOpen={setViewer}
          onToggle={toggle}
          onMove={(id, target) => void move(id, target)}
        />
      )}
      {media.hasNextPage ? (
        <Button
          className="self-center"
          disabled={media.isFetchingNextPage}
          onClick={() => void media.fetchNextPage()}
          data-testid="album-more"
        >
          {t('albums.more')}
        </Button>
      ) : null}

      {panel === 'add' ? <AddPhotosSheet album={album} onClose={close} /> : null}
      {panel === 'rename' ? (
        <AlbumFormSheet
          album={album}
          onClose={close}
          onDone={() => {
            close()
            notify(t('albums.saved'), 'ok')
          }}
        />
      ) : null}
      <ConfirmDialog
        open={panel === 'delete'}
        tone="danger"
        title={t('albums.deleteTitle', { title: album.title })}
        message={t('albums.deleteBody')}
        confirmLabel={t('albums.delete')}
        cancelLabel={t('common.cancel')}
        onConfirm={() => void drop()}
        onCancel={close}
      />
      <ShareSheet
        open={panel === 'share'}
        onClose={close}
        target={{ kind: 'album', albumId: album.id, title: album.title }}
      />
      <DownloadSheet
        open={panel === 'download'}
        onClose={close}
        source={{ kind: 'album', albumId: album.id, title: album.title }}
      />
      {viewer !== null && items[viewer] ? (
        <Lightbox
          items={items}
          index={viewer}
          onIndex={setViewer}
          onClose={() => setViewer(null)}
          cardTitle={() => undefined}
          tz={trip?.timezone ?? 'Asia/Tokyo'}
        />
      ) : null}
    </div>
  )
}
