import { useEffect } from 'react'
import { useTranslation } from 'react-i18next'
import {
  chevronBack,
  chevronForward,
  close as closeIcon,
  heart,
  heartOutline,
  openOutline,
  trashOutline,
} from 'ionicons/icons'
import { useMediaMutations } from '@/api/hooks'
import type { MediaItem } from '@/api/types'
import { Icon } from '@/components/Icon'
import { useToast } from '@/components/Toast'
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

/** 라이트박스: #111 지면(Hopper `--color-surface-accent-resting`)에 흰 글자 */
export function Lightbox({ items, index, onIndex, onClose, cardTitle, tz }: Props) {
  const { t } = useTranslation()
  const { notify } = useToast()
  const report = useErrorReporter()
  const { patch, remove } = useMediaMutations()
  const m = items[index]

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose()
      if (e.key === 'ArrowLeft' && index > 0) onIndex(index - 1)
      if (e.key === 'ArrowRight' && index < items.length - 1) onIndex(index + 1)
    }
    document.addEventListener('keydown', onKey)
    const prev = document.body.style.overflow
    document.body.style.overflow = 'hidden'
    return () => {
      document.removeEventListener('keydown', onKey)
      document.body.style.overflow = prev
    }
  }, [index, items.length, onClose, onIndex])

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
  const del = async () => {
    if (!window.confirm(t('gallery.deleteConfirm'))) return
    try {
      await remove.mutateAsync(m.id)
      notify(t('gallery.deleted'), 'ok')
      if (items.length <= 1) onClose()
      else onIndex(Math.max(0, index - 1))
    } catch (e) {
      report(e, 'media')
    }
  }

  const btn =
    'flex h-12 w-12 items-center justify-center rounded-full text-[26px] text-on-scrim hover:bg-scrim-hover'
  return (
    <div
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
            <Icon src={m.is_favorite ? heart : heartOutline} />
          </button>
          {m.original_url ? (
            <a
              href={m.original_url}
              target="_blank"
              rel="noreferrer"
              aria-label={t('gallery.original')}
              className={btn}
            >
              <Icon src={openOutline} />
            </a>
          ) : null}
          <button type="button" onClick={del} aria-label={t('common.delete')} className={btn}>
            <Icon src={trashOutline} />
          </button>
          <button
            type="button"
            onClick={onClose}
            aria-label={t('common.close')}
            className={btn}
            data-testid="lightbox-close"
          >
            <Icon src={closeIcon} />
          </button>
        </div>
      </div>
      <div className="relative flex min-h-0 flex-1 items-center justify-center px-4">
        <button
          type="button"
          onClick={() => onIndex(index - 1)}
          disabled={index === 0}
          aria-label={t('gallery.prev')}
          className={`${btn} absolute left-2 z-10`}
        >
          <Icon src={chevronBack} />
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
          className={`${btn} absolute right-2 z-10`}
        >
          <Icon src={chevronForward} />
        </button>
      </div>
      <div className="px-4 pt-3 pb-[calc(16px+env(safe-area-inset-bottom))] lg:px-8">
        <p className="font-mono text-sub text-gray-10">
          {formatDateTime(m.taken_at ?? m.created_at, m.taken_tz ?? tz)}
          {m.place_label ? ` · ${m.place_label}` : ''}
        </p>
        {cardTitle(m) ? <p className="text-body font-medium">{cardTitle(m)}</p> : null}
        {m.ai_caption ? <p className="text-sub text-gray-10">{m.ai_caption}</p> : null}
        {m.ai_tags.length > 0 ? (
          <p className="mt-1 text-caption text-gray-20">
            {m.ai_tags.map((x) => `#${x}`).join(' ')}
          </p>
        ) : null}
      </div>
    </div>
  )
}
