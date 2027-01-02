import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useMediaInfinite } from '@/api/media'
import { useTrips } from '@/api/trips'
import type { Album, MediaItem } from '@/api/types'
import { Sheet } from '@/components/Sheet'
import { useToast } from '@/components/Toast'
import { Button, ErrorNotice, Select, Skeleton } from '@/components/ui'
import { useDeletedIds } from '@/features/trips/deletedIds'
import { errorText } from '@/hooks/useErrorReporter'
import { formatDateTime } from '@/lib/format'
import { CheckMark, MediaThumb } from './MediaThumb'
import { useAlbumActions } from './useAlbumActions'

/** 앨범에 넣을 사진을 여러 장 고르는 시트. 앨범에 있는 사진은 표시만 하고 고를 수 없다 */
export function AddPhotosSheet({ album, onClose }: { album: Album; onClose: () => void }) {
  const { t } = useTranslation()
  const { notify } = useToast()
  const trips = useTrips()
  const deleted = useDeletedIds()
  const { change, busy } = useAlbumActions()
  const [trip, setTrip] = useState(album.trip_id ?? '')
  const [picked, setPicked] = useState<ReadonlySet<string>>(new Set())
  const media = useMediaInfinite({ tripId: trip || undefined })
  const inAlbum = useMemo(() => new Set(album.media_ids), [album.media_ids])
  const items = useMemo(
    () =>
      media.data?.pages
        .flatMap((p) => p.items)
        .filter((m) => m.media_type !== 'voucher' && !deleted.has(m.id)) ?? [],
    [media.data, deleted],
  )

  const toggle = (id: string) =>
    setPicked((cur) => {
      const next = new Set(cur)
      if (!next.delete(id)) next.add(id)
      return next
    })
  const save = async () => {
    const saved = await change(album, { add: [...picked] })
    if (!saved) return
    notify(t('albums.added', { n: picked.size }), 'ok')
    onClose()
  }
  const nameOf = (m: MediaItem) =>
    [
      t(m.media_type === 'video' ? 'albums.video' : 'albums.photo'),
      formatDateTime(m.taken_at ?? m.created_at, m.taken_tz ?? 'Asia/Tokyo'),
      inAlbum.has(m.id) ? t('albums.alreadyIn') : null,
    ]
      .filter(Boolean)
      .join(' ')

  return (
    <Sheet
      open
      wide
      onClose={onClose}
      title={t('albums.addPhotos')}
      dirty={picked.size > 0}
      footer={
        <>
          <span className="flex-1" />
          <Button onClick={onClose}>{t('common.cancel')}</Button>
          <Button
            variant="primary"
            disabled={picked.size === 0 || busy}
            onClick={() => void save()}
            data-testid="add-photos-save"
          >
            {t('albums.addCount', { n: picked.size })}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-4" data-testid="add-photos">
        <Select
          value={trip}
          onChange={(e) => setTrip(e.target.value)}
          aria-label={t('albums.trip')}
          data-testid="add-photos-trip"
        >
          <option value="">{t('albums.allTrips')}</option>
          {trips.data?.map((x) => (
            <option key={x.id} value={x.id}>
              {x.title}
            </option>
          ))}
        </Select>
        {media.isError && items.length === 0 ? (
          <ErrorNotice
            text={errorText(t, media.error)}
            onRetry={() => void media.refetch()}
            retryLabel={t('common.retry')}
          />
        ) : media.isLoading ? (
          <Skeleton className="h-48" />
        ) : items.length === 0 ? (
          <p className="text-body text-muted">{t('albums.noneToAdd')}</p>
        ) : (
          <ul className="grid grid-cols-3 gap-0.5 sm:grid-cols-5">
            {items.map((m) => {
              const already = inAlbum.has(m.id)
              return (
                <li key={m.id}>
                  <button
                    type="button"
                    disabled={already}
                    aria-pressed={already || picked.has(m.id)}
                    aria-label={nameOf(m)}
                    onClick={() => toggle(m.id)}
                    data-testid="add-photo"
                    data-media-id={m.id}
                    className="relative block aspect-square w-full overflow-hidden bg-bg-weak"
                  >
                    <MediaThumb media={m}>
                      <CheckMark on={already || picked.has(m.id)} />
                    </MediaThumb>
                  </button>
                </li>
              )
            })}
          </ul>
        )}
        {media.hasNextPage ? (
          <Button
            className="self-center"
            disabled={media.isFetchingNextPage}
            onClick={() => void media.fetchNextPage()}
            data-testid="add-photos-more"
          >
            {t('albums.more')}
          </Button>
        ) : null}
      </div>
    </Sheet>
  )
}
