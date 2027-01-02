import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { useMediaDetail } from '@/api/media'
import { MediaThumb } from '@/features/media/albums/MediaThumb'
import { formatDateTime } from '@/lib/format'

/** 거래에 연결한 사진. 누르면 그 사진으로 간다 */
export function LinkedPhotos({ mediaIds }: { mediaIds: string[] }) {
  const { t } = useTranslation()
  if (mediaIds.length === 0) return null
  return (
    <div className="flex items-start gap-x-4 py-3" data-testid="detail-photos">
      <span className="w-20 shrink-0 text-sub text-muted">{t('albums.link.photos')}</span>
      <ul className="flex min-w-0 flex-wrap gap-2">
        {mediaIds.map((id) => (
          <Photo key={id} id={id} />
        ))}
      </ul>
    </div>
  )
}

function Photo({ id }: { id: string }) {
  const { t } = useTranslation()
  const { data } = useMediaDetail(id)
  if (!data || data.deleted_at) return null
  const m = data.media
  return (
    <li>
      <Link
        to={`/media/${id}`}
        aria-label={`${t(m.media_type === 'video' ? 'albums.openVideo' : 'albums.openPhoto')} ${formatDateTime(
          m.taken_at ?? m.created_at,
          m.taken_tz ?? 'Asia/Tokyo',
        )}`}
        className="relative block h-16 w-16 overflow-hidden rounded-cell bg-bg-weak"
        data-testid="detail-photo"
      >
        <MediaThumb media={m} />
      </Link>
    </li>
  )
}
