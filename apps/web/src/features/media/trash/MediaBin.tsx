import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useMediaInfinite } from '@/api/media'
import type { MediaItem } from '@/api/types'
import { Button, ErrorNotice, Skeleton } from '@/components/ui'
import { CheckMark, MediaThumb } from '@/features/media/albums/MediaThumb'
import { errorText } from '@/hooks/useErrorReporter'
import { formatDateTime } from '@/lib/format'
import { useMediaTrash } from './useMediaTrash'

const KEEP_DAYS = 30
const DAY_MS = 86_400_000

/** 완전히 지워지기까지 남은 날. 휴지통에 30일 둔다 */
export const daysLeft = (deletedAt: string, now = Date.now()) =>
  Math.max(0, KEEP_DAYS - Math.floor((now - Date.parse(deletedAt)) / DAY_MS))

/** 휴지통의 사진과 동영상. 여러 장을 골라 복원한다 */
export function MediaBin() {
  const { t } = useTranslation()
  const query = useMediaInfinite({ deleted: true })
  const { restore, busy } = useMediaTrash()
  const [selected, setSelected] = useState<ReadonlySet<string>>(new Set())
  const items = useMemo(() => query.data?.pages.flatMap((p) => p.items) ?? [], [query.data])
  const chosen = items.filter((m) => selected.has(m.id))
  const all = items.length > 0 && chosen.length === items.length

  const toggle = (id: string) =>
    setSelected((cur) => {
      const next = new Set(cur)
      if (!next.delete(id)) next.add(id)
      return next
    })
  const run = async () => {
    const done = await restore(chosen)
    setSelected((cur) => new Set([...cur].filter((id) => !done.includes(id))))
  }
  const left = (m: MediaItem) =>
    m.deleted_at ? t('cleanup.bin.left', { n: daysLeft(m.deleted_at) }) : ''

  return (
    <div className="flex flex-col gap-3" data-testid="media-bin">
      <h3 className="text-body font-semibold">{t('cleanup.bin.title')}</h3>
      <p className="text-sub text-muted">{t('cleanup.bin.hint')}</p>
      {query.isError && !query.data ? (
        <ErrorNotice
          text={errorText(t, query.error)}
          onRetry={() => void query.refetch()}
          retryLabel={t('common.retry')}
        />
      ) : query.isLoading ? (
        <Skeleton className="h-24" />
      ) : items.length === 0 ? (
        <p className="text-body text-muted" data-testid="media-bin-empty">
          {t('cleanup.bin.empty')}
        </p>
      ) : (
        <>
          <div className="flex flex-wrap gap-2">
            <Button
              onClick={() => setSelected(all ? new Set() : new Set(items.map((m) => m.id)))}
              data-testid="media-bin-all"
            >
              {t(all ? 'cleanup.clear' : 'cleanup.selectAll')}
            </Button>
            <Button
              variant="outline"
              disabled={chosen.length === 0 || busy}
              onClick={() => void run()}
              data-testid="media-bin-restore"
            >
              {t('cleanup.bin.restore', { n: chosen.length })}
            </Button>
          </div>
          <ul
            className="grid grid-cols-3 gap-2 sm:grid-cols-4 lg:grid-cols-6"
            aria-label={t('cleanup.bin.select')}
          >
            {items.map((m) => (
              <li key={m.id} className="flex flex-col gap-1">
                <button
                  type="button"
                  aria-pressed={selected.has(m.id)}
                  aria-label={[
                    t(m.media_type === 'video' ? 'cleanup.video' : 'cleanup.photo'),
                    formatDateTime(m.taken_at ?? m.created_at, m.taken_tz ?? 'Asia/Tokyo'),
                    left(m),
                  ].join(' ')}
                  onClick={() => toggle(m.id)}
                  data-testid="media-bin-item"
                  data-media-id={m.id}
                  className="relative block aspect-square w-full overflow-hidden rounded-cell bg-bg-weak"
                >
                  <MediaThumb media={m}>
                    <CheckMark on={selected.has(m.id)} />
                  </MediaThumb>
                </button>
                <span className="text-caption tabular-nums text-muted" aria-hidden>
                  {left(m)}
                </span>
              </li>
            ))}
          </ul>
          {query.hasNextPage ? (
            <Button
              className="self-center"
              disabled={query.isFetchingNextPage}
              onClick={() => void query.fetchNextPage()}
              data-testid="media-bin-more"
            >
              {t('cleanup.more')}
            </Button>
          ) : null}
        </>
      )}
    </div>
  )
}
