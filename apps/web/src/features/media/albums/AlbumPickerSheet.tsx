import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useAlbums } from '@/api/albums'
import type { Album } from '@/api/types'
import { Icon } from '@/components/Icon'
import { ListRow } from '@/components/ListRow'
import { ActionItem, Sheet } from '@/components/Sheet'
import { useToast } from '@/components/Toast'
import { ErrorNotice, Skeleton } from '@/components/ui'
import { errorText } from '@/hooks/useErrorReporter'
import { AlbumCover } from './AlbumCover'
import { AlbumFormSheet } from './AlbumFormSheet'
import { useAlbumActions } from './useAlbumActions'

export interface AlbumPickerSheetProps {
  open: boolean
  onClose: () => void
  /** 앨범에 넣을 사진 */
  mediaIds: string[]
  /** 있으면 이 여행의 앨범을 먼저 보이고 새 앨범을 이 여행에 만든다 */
  tripId?: string
  /** 사진을 넣은 뒤 부른다. 여러 장 선택을 끝낼 때 쓴다 */
  onAdded?: (album: Album) => void
}

/** 사진을 넣을 앨범을 고르거나 새로 만드는 시트 */
export function AlbumPickerSheet({ open, ...rest }: AlbumPickerSheetProps) {
  return open ? <Picker {...rest} /> : null
}

function Picker({ onClose, mediaIds, tripId, onAdded }: Omit<AlbumPickerSheetProps, 'open'>) {
  const { t } = useTranslation()
  const { notify } = useToast()
  const query = useAlbums()
  const { change, busy } = useAlbumActions()
  const [creating, setCreating] = useState(false)
  const albums = useMemo(() => {
    const all = query.data ?? []
    if (!tripId) return all
    return [...all.filter((a) => a.trip_id === tripId), ...all.filter((a) => a.trip_id !== tripId)]
  }, [query.data, tripId])

  const done = (album: Album, n: number) => {
    notify(t('albums.added', { n }), 'ok')
    onClose()
    onAdded?.(album)
  }
  const add = async (album: Album) => {
    if (busy) return
    const fresh = mediaIds.filter((id) => !album.media_ids.includes(id))
    if (fresh.length === 0) return notify(t('albums.alreadyAdded'))
    const saved = await change(album, { add: fresh })
    if (saved) done(saved, fresh.length)
  }

  if (creating)
    return (
      <AlbumFormSheet
        tripId={tripId}
        mediaIds={mediaIds}
        onClose={() => setCreating(false)}
        onDone={(album) => done(album, mediaIds.length)}
      />
    )
  return (
    <Sheet open onClose={onClose} title={t('albums.add')}>
      <div className="-mx-4 -my-5 divide-y divide-line" data-testid="album-picker">
        <ActionItem
          icon="plus"
          label={t('albums.create')}
          onClick={() => setCreating(true)}
          testId="album-picker-new"
        />
        {query.isError && !query.data ? (
          <div className="p-4">
            <ErrorNotice
              text={errorText(t, query.error)}
              onRetry={() => void query.refetch()}
              retryLabel={t('common.retry')}
            />
          </div>
        ) : query.isLoading ? (
          <div className="p-4" aria-busy>
            <Skeleton className="h-14" />
          </div>
        ) : (
          albums.map((album) => {
            const all = mediaIds.every((id) => album.media_ids.includes(id))
            return (
              <ListRow
                key={album.id}
                leading={<AlbumCover album={album} className="h-12 w-12 rounded-cell" />}
                title={album.title}
                subtitle={t('albums.count', { n: album.item_count })}
                trailing={
                  all ? <Icon name="check" size={20} label={t('albums.alreadyIn')} /> : null
                }
                onClick={() => void add(album)}
                testId="album-picker-row"
              />
            )
          })
        )}
      </div>
    </Sheet>
  )
}
