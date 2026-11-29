import { useTranslation } from 'react-i18next'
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
            aria-label={`${t('gallery.open')} ${cardTitle(m) ?? ''}`}
          >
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
              <div className="aspect-[4/3] w-full bg-gray-05" aria-hidden />
            )}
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
