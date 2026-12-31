import { useTranslation } from 'react-i18next'
import type { MediaItem } from '@/api/types'
import { Icon } from '@/components/Icon'
import { formatDateTime } from '@/lib/format'

interface Props {
  items: MediaItem[]
  onOpen: (m: MediaItem) => void
  cardTitle: (m: MediaItem) => string | undefined
  tz: string
}

/** 촘촘한 사진 격자: 간격 2, 휴대폰 3열. 촬영 시각과 연결한 카드는 크게 보기와 화면 읽기로 알린다 */
export function PhotoGrid({ items, onOpen, cardTitle, tz }: Props) {
  const { t } = useTranslation()
  return (
    <ul className="grid grid-cols-3 gap-0.5 sm:grid-cols-4 lg:grid-cols-6" data-testid="photo-grid">
      {items.map((m) => {
        const video = m.media_type === 'video'
        return (
          <li key={m.id} data-testid="photo-item">
            <button
              type="button"
              onClick={() => onOpen(m)}
              className="relative block aspect-square w-full overflow-hidden bg-bg-weak"
              aria-label={[
                video ? t('gallery.play') : t('gallery.open'),
                formatDateTime(m.taken_at ?? m.created_at, m.taken_tz ?? tz),
                cardTitle(m),
              ]
                .filter(Boolean)
                .join(' ')}
            >
              {m.thumb_sm_url || m.thumb_lg_url ? (
                <img
                  src={m.thumb_sm_url ?? m.thumb_lg_url}
                  alt={m.ai_caption ?? ''}
                  loading="lazy"
                  className="h-full w-full object-cover"
                />
              ) : (
                // 썸네일이 없는 동영상은 동영상 기호 타일로 보인다(재생 표시는 아래에 겹친다)
                <span
                  className={`block h-full w-full ${video ? 'bg-bg-soft' : ''}`}
                  data-testid={video ? 'video-tile' : undefined}
                  aria-hidden
                />
              )}
              {video ? (
                <span
                  className="absolute inset-0 flex items-center justify-center"
                  data-testid="video-badge"
                  aria-hidden
                >
                  <span className="flex h-10 w-10 items-center justify-center rounded-pill bg-scrim text-on-scrim">
                    <Icon name="play-filled" size={20} />
                  </span>
                </span>
              ) : null}
              {m.is_favorite ? (
                <span
                  className="absolute bottom-1 right-1 flex h-6 w-6 items-center justify-center rounded-pill bg-scrim text-on-scrim"
                  aria-hidden
                >
                  <Icon name="heart-filled" size={16} />
                </span>
              ) : null}
              {m.ai_status === 'pending' ? (
                <span className="absolute left-1 top-1 rounded-cell bg-scrim px-1.5 text-caption text-on-scrim">
                  {t('gallery.aiPending')}
                </span>
              ) : null}
            </button>
          </li>
        )
      })}
    </ul>
  )
}
