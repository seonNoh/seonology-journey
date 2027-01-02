import { useEffect, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import type { MediaItem } from '@/api/types'
import { Icon } from '@/components/Icon'
import { AlbumPickerSheet } from '@/features/media/albums/AlbumPickerSheet'
import { DownloadSheet } from '@/features/media/download/DownloadSheet'
import { useBatchActions } from './selection'

interface Props {
  items: ReadonlyMap<string, MediaItem>
  tripId?: string
  onClear: () => void
}

/** 고른 사진의 수와 일괄 처리. 격자가 밀리지 않도록 위쪽 막대를 덮는다 */
export function SelectionBar({ items, tripId, onClear }: Props) {
  const { t } = useTranslation()
  const { favorite, trash } = useBatchActions()
  const [busy, setBusy] = useState(false)
  const [sheet, setSheet] = useState<'album' | 'download' | null>(null)
  const list = [...items.values()]
  const ids = [...items.keys()]
  const allFavorite = list.length > 0 && list.every((m) => m.is_favorite)

  useEffect(() => {
    if (sheet) return
    const onKey = (e: KeyboardEvent) => {
      // 크게 보기나 시트가 열려 있으면 그쪽을 닫는다
      if (e.key === 'Escape' && !document.querySelector('[aria-modal="true"]')) onClear()
    }
    // 그쪽이 닫힌 뒤에 확인하면 선택까지 풀리므로 먼저 받는다
    document.addEventListener('keydown', onKey, { capture: true })
    return () => document.removeEventListener('keydown', onKey, { capture: true })
  }, [sheet, onClear])

  const run = async (action: () => Promise<boolean>) => {
    setBusy(true)
    const done = await action()
    setBusy(false)
    if (done) onClear()
  }
  const button = (testId: string, icon: ReactNode, label: string, onClick: () => void) => (
    <button
      type="button"
      onClick={onClick}
      disabled={busy || list.length === 0}
      aria-label={label}
      title={label}
      data-testid={testId}
      className="motion-press flex h-12 min-w-12 items-center justify-center gap-2 rounded-pill hover:bg-bg-weak active:bg-bg-soft lg:px-3"
    >
      {icon}
      <span className="hidden text-sub font-semibold lg:inline">{label}</span>
    </button>
  )

  return (
    <>
      <div
        role="toolbar"
        aria-label={t('gallery.select')}
        data-testid="selection-bar"
        className="fixed left-[var(--rail-w)] right-0 top-0 z-[999] border-b border-line bg-bg pt-[var(--safe-top)]"
      >
        <div className="mx-auto flex h-[var(--bar-h)] max-w-page items-center px-2 lg:px-8">
          <button
            type="button"
            onClick={onClear}
            aria-label={t('gallery.selectEnd')}
            data-testid="selection-clear"
            className="motion-press flex h-12 w-12 shrink-0 items-center justify-center rounded-pill hover:bg-bg-weak active:bg-bg-soft"
          >
            <Icon name="x" size={24} />
          </button>
          <span
            role="status"
            data-testid="selection-count"
            className="min-w-0 flex-1 truncate px-1 text-body font-semibold tabular-nums"
          >
            {t('gallery.photos', { total: list.length })}
          </span>
          {button(
            'selection-favorite',
            <Icon name={allFavorite ? 'heart-filled' : 'heart'} />,
            t(allFavorite ? 'gallery.unfavorite' : 'gallery.favorite'),
            () => void run(() => favorite(list, !allFavorite)),
          )}
          {button('selection-album', <Icon name="images" />, t('albums.add'), () =>
            setSheet('album'),
          )}
          {button('selection-download', <Icon name="download" />, t('download.title'), () =>
            setSheet('download'),
          )}
          {button(
            'selection-trash',
            <Icon name="trash-2" />,
            t('gallery.toTrash'),
            () => void run(() => trash(list)),
          )}
        </div>
      </div>
      <AlbumPickerSheet
        open={sheet === 'album'}
        onClose={() => setSheet(null)}
        mediaIds={ids}
        tripId={tripId}
        onAdded={() => {
          setSheet(null)
          onClear()
        }}
      />
      <DownloadSheet
        open={sheet === 'download'}
        onClose={() => setSheet(null)}
        source={{ kind: 'media', mediaIds: ids }}
      />
    </>
  )
}
