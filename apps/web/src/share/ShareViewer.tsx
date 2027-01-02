import { useEffect, useRef, useState, type MouseEvent } from 'react'
import { createPortal } from 'react-dom'
import { useTranslation } from 'react-i18next'
import { ChevronLeft, ChevronRight, Download, X } from 'lucide-react'
import { useModalLayer } from '@/components/modalLayer'
import { formatLongDate } from '@/lib/format'
import type { PublicShareItem } from './api'
import type { ShareStore } from './store'

interface Props {
  store: ShareStore
  items: PublicShareItem[]
  hasMore: boolean
  index: number
  onIndex: (index: number) => void
  onClose: () => void
}

const button =
  'flex h-12 w-12 items-center justify-center rounded-pill text-on-scrim hover:bg-scrim-hover'

/** 공유 화면의 크게 보기. 본 앱의 `Lightbox`는 로그인 코드로 이어지므로 쓰지 않는다 */
export function ShareViewer({ store, items, hasMore, index, onIndex, onClose }: Props) {
  const { t, i18n } = useTranslation()
  const ref = useRef<HTMLDivElement>(null)
  /** 다시 읽어도 열리지 않은 주소 */
  const [broken, setBroken] = useState<string | null>(null)
  const item = items[index]
  useModalLayer(!!item, ref, onClose, '[data-testid="share-close"]')

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'ArrowLeft' && index > 0) onIndex(index - 1)
      if (e.key === 'ArrowRight' && index < items.length - 1) onIndex(index + 1)
    }
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
  }, [index, items.length, onIndex])

  if (!item) return null

  const onError = async () => {
    if (!(await store.refresh(item.id))) setBroken(item.view_url)
  }
  /** 오래 열어 둔 화면에서는 주소가 만료되어 오류 화면으로 이동하므로 새 주소를 받은 뒤 내려받는다 */
  const download = async (e: MouseEvent) => {
    if (!store.isStale(item.id)) return
    e.preventDefault()
    const url = (await store.current(item.id))?.original_url
    if (url && !store.isStale(item.id)) window.location.assign(url)
    else setBroken(item.view_url)
  }

  return createPortal(
    <div
      ref={ref}
      role="dialog"
      aria-modal="true"
      aria-label={t('viewer')}
      className="fixed inset-0 z-[9999] flex flex-col bg-scrim text-on-scrim"
      data-testid="share-viewer"
    >
      <div className="flex items-center justify-between px-4 pt-[calc(8px+env(safe-area-inset-top))]">
        <span className="text-sub tabular-nums" data-testid="share-position">
          {index + 1} / {items.length}
          {hasMore ? '+' : ''}
        </span>
        <div className="flex items-center gap-1">
          {item.original_url ? (
            <a
              href={item.original_url}
              rel="noreferrer"
              onClick={download}
              aria-label={t('download')}
              className={button}
              data-testid="share-download"
            >
              <Download size={24} strokeWidth={2} aria-hidden />
            </a>
          ) : null}
          <button
            type="button"
            onClick={onClose}
            aria-label={t('close')}
            className={button}
            data-testid="share-close"
          >
            <X size={24} strokeWidth={2} aria-hidden />
          </button>
        </div>
      </div>
      <div className="relative flex min-h-0 flex-1 items-center justify-center px-4">
        <button
          type="button"
          onClick={() => onIndex(index - 1)}
          disabled={index === 0}
          aria-label={t('previous')}
          className={`${button} absolute left-2 z-10 bg-scrim`}
          data-testid="share-previous"
        >
          <ChevronLeft size={24} strokeWidth={2} aria-hidden />
        </button>
        {broken === item.view_url ? (
          <p role="alert" className="px-12 text-center text-body">
            {t('failed')}
          </p>
        ) : item.kind === 'video' ? (
          // 목록에서 누른 동작으로 열리므로 바로 재생한다. 막히면 기본 재생 버튼으로 시작한다
          <video
            key={item.id}
            src={item.view_url}
            poster={item.thumb_url}
            controls
            autoPlay
            playsInline
            onError={onError}
            className="max-h-full max-w-full object-contain"
            aria-label={t('video')}
            data-testid="share-video"
          />
        ) : (
          <img
            key={item.id}
            src={item.view_url}
            alt=""
            onError={onError}
            className="max-h-full max-w-full object-contain"
            data-testid="share-image"
          />
        )}
        <button
          type="button"
          onClick={() => onIndex(index + 1)}
          disabled={index >= items.length - 1}
          aria-label={t('next')}
          className={`${button} absolute right-2 z-10 bg-scrim`}
          data-testid="share-next"
        >
          <ChevronRight size={24} strokeWidth={2} aria-hidden />
        </button>
      </div>
      <p className="min-h-5 px-4 pt-3 pb-[calc(16px+env(safe-area-inset-bottom))] text-sub tabular-nums lg:px-8">
        {item.taken_on ? formatLongDate(item.taken_on, i18n.language) : ''}
      </p>
    </div>,
    document.body,
  )
}
