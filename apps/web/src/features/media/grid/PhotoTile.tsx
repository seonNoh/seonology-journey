import { memo } from 'react'
import { useTranslation } from 'react-i18next'
import type { MediaItem } from '@/api/types'
import { Icon } from '@/components/Icon'
import { formatCountdown, formatDateTime } from '@/lib/format'

interface Props {
  item: MediaItem
  onOpen: (m: MediaItem) => void
  title?: string
  tz: string
  /** 여러 장을 고르는 중이면 눌러서 고르거나 뺀다 */
  selecting?: boolean
  selected?: boolean
  onToggle?: (m: MediaItem) => void
}

/** 격자의 사진 한 칸. 스크롤할 때 바뀌지 않은 칸은 다시 그리지 않는다 */
export const PhotoTile = memo(function PhotoTile({
  item: m,
  onOpen,
  title,
  tz,
  selecting = false,
  selected = false,
  onToggle,
}: Props) {
  const { t } = useTranslation()
  const video = m.media_type === 'video'
  const thumb = m.thumb_sm_url ?? m.thumb_lg_url
  return (
    <li data-testid="photo-item" data-media-id={m.id} className="select-none">
      <button
        type="button"
        onClick={() => (selecting ? onToggle?.(m) : onOpen(m))}
        aria-pressed={selecting ? selected : undefined}
        className="relative block aspect-square w-full overflow-hidden bg-bg-weak"
        aria-label={[
          selecting ? t('gallery.select') : video ? t('gallery.play') : t('gallery.open'),
          formatDateTime(m.taken_at ?? m.created_at, m.taken_tz ?? tz),
          title,
        ]
          .filter(Boolean)
          .join(' ')}
      >
        {thumb ? (
          <img
            src={thumb}
            alt={m.ai_caption ?? ''}
            loading="lazy"
            decoding="async"
            draggable={false}
            className={`h-full w-full object-cover ${selected ? 'opacity-60' : ''}`}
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
        {video && (m.match_ms ?? m.duration_ms) !== undefined ? (
          <span
            className="absolute bottom-1 left-1 rounded-cell bg-scrim px-1.5 text-caption tabular-nums text-on-scrim"
            data-testid={m.match_ms === undefined ? undefined : 'match-time'}
            aria-hidden
          >
            {formatCountdown(m.match_ms ?? m.duration_ms ?? 0)}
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
        {m.ai_status === 'pending' && !selecting ? (
          <span className="absolute left-1 top-1 rounded-cell bg-scrim px-1.5 text-caption text-on-scrim">
            {t('gallery.aiPending')}
          </span>
        ) : null}
        {selecting ? (
          <span
            className={`absolute left-1 top-1 flex h-6 w-6 items-center justify-center rounded-pill border ${
              selected
                ? 'border-brand bg-brand text-brand-on'
                : 'border-on-scrim bg-scrim/40 text-on-scrim'
            }`}
            aria-hidden
          >
            {selected ? <Icon name="check" size={16} /> : null}
          </span>
        ) : null}
      </button>
    </li>
  )
})
