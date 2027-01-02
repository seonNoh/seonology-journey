import type { ReactNode } from 'react'
import type { MediaItem } from '@/api/types'
import { Icon } from '@/components/Icon'

/** 정사각형 칸을 채우는 작은 사진. 동영상과 즐겨찾기 표시는 `PhotoGrid`와 같다 */
export function MediaThumb({ media: m, children }: { media: MediaItem; children?: ReactNode }) {
  const src = m.thumb_sm_url ?? m.thumb_lg_url
  return (
    <>
      {src ? (
        <img
          src={src}
          alt=""
          loading="lazy"
          draggable={false}
          className="h-full w-full object-cover"
        />
      ) : (
        <span className="block h-full w-full bg-bg-soft" />
      )}
      {m.media_type === 'video' ? (
        <span className="pointer-events-none absolute inset-0 flex items-center justify-center">
          <span className="flex h-10 w-10 items-center justify-center rounded-pill bg-scrim text-on-scrim">
            <Icon name="play-filled" size={20} />
          </span>
        </span>
      ) : null}
      {m.is_favorite ? (
        <span className="absolute bottom-1 right-1 flex h-6 w-6 items-center justify-center rounded-pill bg-scrim text-on-scrim">
          <Icon name="heart-filled" size={16} />
        </span>
      ) : null}
      {children}
    </>
  )
}

/** 고른 상태의 표시. 색과 모양 두 가지로 알린다 */
export function CheckMark({ on }: { on: boolean }) {
  return (
    <span
      className={`absolute right-1 top-1 flex h-6 w-6 items-center justify-center rounded-pill border-2 border-on-scrim ${
        on ? 'bg-brand text-brand-on' : 'bg-scrim'
      }`}
      aria-hidden
    >
      {on ? <Icon name="check" size={16} /> : null}
    </span>
  )
}
