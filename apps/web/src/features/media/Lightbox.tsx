import { useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { useTranslation } from 'react-i18next'
import { useMediaDetail, useMediaMutations } from '@/api/media'
import type { MediaItem } from '@/api/types'
import { Icon } from '@/components/Icon'
import { useModalLayer } from '@/components/modalLayer'
import { Sheet } from '@/components/Sheet'
import { useDeferredDelete } from '@/features/trips/deferredDelete'
import { useErrorReporter } from '@/hooks/useErrorReporter'
import { formatDateTime } from '@/lib/format'
import { isTyping } from './grid/keys'
import { MediaInfo } from './grid/MediaInfo'
import { MediaSheets, type MediaSheetKind } from './grid/MediaSheets'
import { MediaStage } from './grid/MediaStage'

interface Props {
  items: MediaItem[]
  index: number
  onIndex: (i: number) => void
  onClose: () => void
  cardTitle: (m: MediaItem) => string | undefined
  tz: string
  /** `items`가 전체의 일부이면 그 앞에 있는 사진의 수와 전체 수. 순서 표시에만 쓴다 */
  offset?: number
  total?: number
  /** 동영상을 시작할 시각. 없으면 문장 검색에 맞은 장면(`match_ms`)부터 재생한다 */
  startMs?: number
}

/**
 * 크게 보기. 뒤로 가기와 Escape로 닫고 좌우 화살표로 넘기며 F로 즐겨찾기를 바꾼다.
 * 삭제하면 목록에서 바로 빠지고 5초 안에 되돌릴 수 있다. `items`는 삭제를 기다리는 사진을 뺀 목록이다.
 */
export function Lightbox({
  items,
  index,
  onIndex,
  onClose,
  cardTitle,
  tz,
  offset = 0,
  total = items.length,
  startMs,
}: Props) {
  const { t } = useTranslation()
  const report = useErrorReporter()
  const { patch, remove } = useMediaMutations()
  const deleteLater = useDeferredDelete()
  const ref = useRef<HTMLDivElement>(null)
  const m = items[index]
  const [info, setInfo] = useState(false)
  const [sheet, setSheet] = useState<MediaSheetKind | null>(null)
  const covered = info || sheet !== null
  const detail = useMediaDetail(info ? m?.id : undefined).data
  useModalLayer(!!m, ref, onClose, '[data-testid="lightbox-close"]')

  const go = (i: number) => {
    if (i >= 0 && i < items.length) onIndex(i)
  }
  const toggleFavorite = async () => {
    if (!m || patch.isPending) return
    try {
      await patch.mutateAsync({
        id: m.id,
        body: { version: m.version, is_favorite: !m.is_favorite },
      })
    } catch (e) {
      report(e, 'media')
    }
  }

  const onKey = useRef<(e: KeyboardEvent) => void>(() => {})
  useEffect(() => {
    onKey.current = (e) => {
      if (!m || covered || isTyping(e)) return
      if (e.key === 'ArrowLeft') go(index - 1)
      if (e.key === 'ArrowRight') go(index + 1)
      if (e.key.toLowerCase() === 'f' && !e.repeat) void toggleFavorite()
    }
  })
  useEffect(() => {
    const listener = (e: KeyboardEvent) => onKey.current(e)
    document.addEventListener('keydown', listener)
    return () => document.removeEventListener('keydown', listener)
  }, [])

  if (!m) return null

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
    <>
      <div
        ref={ref}
        role="dialog"
        aria-modal="true"
        aria-label={t('gallery.lightbox')}
        className="fixed inset-0 z-[9999] flex flex-col bg-scrim text-on-scrim"
        data-testid="lightbox"
      >
        <div className="flex items-center justify-between px-4 pt-[calc(8px+env(safe-area-inset-top))]">
          <span className="font-mono text-sub" data-testid="lightbox-count">
            {offset + index + 1} / {total}
          </span>
          <div className="flex items-center gap-1">
            <button
              type="button"
              onClick={() => void toggleFavorite()}
              aria-pressed={m.is_favorite}
              aria-label={t('gallery.favorite')}
              className={btn}
              data-testid="lightbox-favorite"
            >
              <Icon name={m.is_favorite ? 'heart-filled' : 'heart'} size={24} />
            </button>
            <button
              type="button"
              onClick={() => setInfo(true)}
              aria-label={t('gallery.info.title')}
              className={btn}
              data-testid="lightbox-info"
            >
              <Icon name="info" size={24} />
            </button>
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
            onClick={() => go(index - 1)}
            disabled={index === 0}
            aria-label={t('gallery.prev')}
            className={`${btn} absolute left-2 z-10 bg-scrim`}
          >
            <Icon name="chevron-left" size={24} />
          </button>
          <MediaStage
            item={m}
            active={!covered}
            onSwipe={(step) => go(index + step)}
            startMs={startMs}
          />
          <button
            type="button"
            onClick={() => go(index + 1)}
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
      </div>
      <div className="text-text">
        <Sheet open={info} onClose={() => setInfo(false)} title={t('gallery.info.title')}>
          <MediaInfo
            media={detail?.media.id === m.id ? { ...m, ...detail.media } : m}
            detail={detail}
            cardTitle={cardTitle(m)}
            tz={tz}
            onSheet={setSheet}
          />
        </Sheet>
        <MediaSheets media={m} detail={detail} open={sheet} onClose={() => setSheet(null)} />
      </div>
    </>,
    document.body,
  )
}
