import { useEffect, useRef } from 'react'
import { createPortal } from 'react-dom'
import { useTranslation } from 'react-i18next'
import { useMediaMutations } from '@/api/hooks'
import type { MediaItem } from '@/api/types'
import { Icon } from '@/components/Icon'
import { useModalLayer } from '@/components/modalLayer'
import { useDeferredDelete } from '@/features/trips/deferredDelete'
import { useErrorReporter } from '@/hooks/useErrorReporter'
import { formatDateTime } from '@/lib/format'

interface Props {
  items: MediaItem[]
  index: number
  onIndex: (i: number) => void
  onClose: () => void
  cardTitle: (m: MediaItem) => string | undefined
  tz: string
}

/**
 * 크게 보기. 뒤로 가기와 Escape로 닫고 좌우 화살표로 넘긴다.
 * 삭제하면 목록에서 바로 빠지고 5초 안에 되돌릴 수 있다. `items`는 삭제를 기다리는 사진을 뺀 목록이다.
 */
export function Lightbox({ items, index, onIndex, onClose, cardTitle, tz }: Props) {
  const { t } = useTranslation()
  const report = useErrorReporter()
  const { patch, remove } = useMediaMutations()
  const deleteLater = useDeferredDelete()
  const ref = useRef<HTMLDivElement>(null)
  const m = items[index]
  useModalLayer(!!m, ref, onClose, '[data-testid="lightbox-close"]')

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'ArrowLeft' && index > 0) onIndex(index - 1)
      if (e.key === 'ArrowRight' && index < items.length - 1) onIndex(index + 1)
    }
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
  }, [index, items.length, onIndex])

  if (!m) return null

  const toggleFavorite = async () => {
    try {
      await patch.mutateAsync({
        id: m.id,
        body: { version: m.version, is_favorite: !m.is_favorite },
      })
    } catch (e) {
      report(e, 'media')
    }
  }
  const del = () => {
    // 지운 자리에는 다음 사진이 온다. 마지막 사진이면 앞 사진으로 옮긴다
    if (items.length <= 1) onClose()
    else if (index === items.length - 1) onIndex(index - 1)
    deleteLater({
      kind: 'media',
      id: m.id,
      message: t('gallery.deleted'),
      commit: remove.mutateAsync,
    })
  }

  const btn =
    'flex h-12 w-12 items-center justify-center rounded-pill text-on-scrim hover:bg-scrim-hover'
  return createPortal(
    <div
      ref={ref}
      role="dialog"
      aria-modal="true"
      aria-label={t('gallery.lightbox')}
      className="fixed inset-0 z-[9999] flex flex-col bg-scrim text-on-scrim"
      data-testid="lightbox"
    >
      <div className="flex items-center justify-between px-4 pt-[calc(8px+env(safe-area-inset-top))]">
        <span className="font-mono text-sub">
          {index + 1} / {items.length}
        </span>
        <div className="flex items-center gap-1">
          <button
            type="button"
            onClick={toggleFavorite}
            aria-pressed={m.is_favorite}
            aria-label={t('gallery.favorite')}
            className={btn}
            data-testid="lightbox-favorite"
          >
            <Icon name={m.is_favorite ? 'heart-filled' : 'heart'} size={24} />
          </button>
          {m.original_url ? (
            <a
              href={m.original_url}
              target="_blank"
              rel="noreferrer"
              aria-label={t('gallery.original')}
              className={btn}
            >
              <Icon name="external-link" size={24} />
            </a>
          ) : null}
          <button
            type="button"
            onClick={del}
            aria-label={t('common.delete')}
            className={btn}
            data-testid="lightbox-delete"
          >
            <Icon name="trash-2" size={24} />
          </button>
          <button
            type="button"
            onClick={onClose}
            aria-label={t('common.close')}
            className={btn}
            data-testid="lightbox-close"
          >
            <Icon name="x" size={24} />
          </button>
        </div>
      </div>
      <div className="relative flex min-h-0 flex-1 items-center justify-center px-4">
        <button
          type="button"
          onClick={() => onIndex(index - 1)}
          disabled={index === 0}
          aria-label={t('gallery.prev')}
          className={`${btn} absolute left-2 z-10 bg-scrim`}
        >
          <Icon name="chevron-left" size={24} />
        </button>
        {m.media_type === 'video' ? (
          // 목록에서 누른 동작으로 열리므로 바로 재생한다. 막히면 기본 재생 버튼으로 시작한다
          <video
            key={m.id}
            src={m.original_url}
            poster={m.thumb_lg_url ?? m.thumb_sm_url}
            controls
            autoPlay
            playsInline
            className="max-h-full max-w-full object-contain"
            aria-label={t('gallery.video')}
            data-testid="lightbox-video"
          />
        ) : (
          <img
            src={m.thumb_lg_url ?? m.thumb_sm_url ?? m.original_url}
            alt={m.ai_caption ?? ''}
            className="max-h-full max-w-full object-contain"
            data-testid="lightbox-image"
          />
        )}
        <button
          type="button"
          onClick={() => onIndex(index + 1)}
          disabled={index >= items.length - 1}
          aria-label={t('gallery.next')}
          className={`${btn} absolute right-2 z-10 bg-scrim`}
        >
          <Icon name="chevron-right" size={24} />
        </button>
      </div>
      <div className="px-4 pt-3 pb-[calc(16px+env(safe-area-inset-bottom))] lg:px-8">
        <p className="text-sub tabular-nums text-on-scrim">
          {formatDateTime(m.taken_at ?? m.created_at, m.taken_tz ?? tz)}
          {m.place_label ? ` · ${m.place_label}` : ''}
        </p>
        {cardTitle(m) ? <p className="text-body font-medium">{cardTitle(m)}</p> : null}
        {m.ai_caption ? <p className="text-sub text-on-scrim">{m.ai_caption}</p> : null}
        {m.ai_tags.length > 0 ? (
          <p className="mt-1 text-caption text-on-scrim">
            {m.ai_tags.map((x) => `#${x}`).join(' ')}
          </p>
        ) : null}
      </div>
    </div>,
    document.body,
  )
}
