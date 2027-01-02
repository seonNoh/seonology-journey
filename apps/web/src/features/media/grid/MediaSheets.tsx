import type { MediaDetail, MediaItem } from '@/api/types'
import { AlbumPickerSheet } from '@/features/media/albums/AlbumPickerSheet'
import { DownloadSheet } from '@/features/media/download/DownloadSheet'
import { LinkTransactionSheet } from '@/features/media/link/LinkTransactionSheet'

export type MediaSheetKind = 'album' | 'download' | 'link'

/** 사진 한 장의 앨범, 내려받기, 지출 연결 시트 */
export function MediaSheets({
  media,
  detail,
  open,
  onClose,
}: {
  media: MediaItem
  detail: MediaDetail | undefined
  open: MediaSheetKind | null
  onClose: () => void
}) {
  const mediaIds = [media.id]
  return (
    <>
      <AlbumPickerSheet
        open={open === 'album'}
        onClose={onClose}
        mediaIds={mediaIds}
        tripId={media.trip_id ?? undefined}
        onAdded={onClose}
      />
      <DownloadSheet
        open={open === 'download'}
        onClose={onClose}
        source={{ kind: 'media', mediaIds }}
      />
      {detail ? (
        <LinkTransactionSheet
          open={open === 'link'}
          onClose={onClose}
          media={media}
          transactionIds={detail.transaction_ids}
        />
      ) : null}
    </>
  )
}
