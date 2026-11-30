import { useTranslation } from 'react-i18next'
import { play as playIcon } from 'ionicons/icons'
import { Icon } from '@/components/Icon'
import type { MediaItem } from '@/api/types'
import { formatDateTime } from '@/lib/format'

interface Props {
  items: MediaItem[]
  onOpen: (m: MediaItem) => void
  cardTitle: (m: MediaItem) => string | undefined
  tz: string
}

/** 원본 종횡비를 지킨 무테두리 사진 그리드: 데스크톱 4열, 모바일 2열. 촬영 시각·연결 카드 제목 캡션 */
export function PhotoGrid({ items, onOpen, cardTitle, tz }: Props) {
  const { t } = useTranslation()
  return (
    <ul
      className="grid grid-cols-2 items-start gap-x-4 gap-y-9 lg:grid-cols-4 lg:gap-x-12"
      data-testid="photo-grid"
    >
      {items.map((m) => (
        <li key={m.id} data-testid="photo-item">
          <button
            type="button"
            onClick={() => onOpen(m)}
            className="block w-full text-left"
            aria-label={`${m.media_type === 'video' ? t('gallery.play') : t('gallery.open')} ${cardTitle(m) ?? ''}`}
          >
            <span className="relative block">
              {m.thumb_sm_url || m.thumb_lg_url ? (
                <img
                  src={m.thumb_sm_url ?? m.thumb_lg_url}
                  alt={m.ai_caption ?? ''}
                  loading="lazy"
                  style={
                    m.width_px && m.height_px
                      ? { aspectRatio: `${m.width_px} / ${m.height_px}` }
                      : undefined
                  }
                  className="w-full bg-gray-05 object-cover"
                />
              ) : (
                // 썸네일이 없는 동영상은 동영상 기호 타일로 보인다(재생 표시는 아래에 겹친다)
                <span
                  className={`block aspect-[4/3] w-full ${m.media_type === 'video' ? 'bg-gray-10' : 'bg-gray-05'}`}
                  data-testid={m.media_type === 'video' ? 'video-tile' : undefined}
                  aria-hidden
                />
              )}
              {m.media_type === 'video' ? (
                <span
                  className="absolute inset-0 flex items-center justify-center"
                  data-testid="video-badge"
                  aria-hidden
                >
                  <span className="flex h-12 w-12 items-center justify-center rounded-full bg-scrim text-[22px] text-on-scrim">
                    <Icon src={playIcon} />
                  </span>
                </span>
              ) : null}
            </span>
            <span className="mt-2 block font-mono text-caption text-gray-80">
              {formatDateTime(m.taken_at ?? m.created_at, m.taken_tz ?? tz)}
              {m.ai_status === 'pending' ? ` · ${t('gallery.aiPending')}` : ''}
            </span>
            {cardTitle(m) ? (
              <span className="block text-sub font-medium">{cardTitle(m)}</span>
            ) : null}
          </button>
        </li>
      ))}
    </ul>
  )
}
