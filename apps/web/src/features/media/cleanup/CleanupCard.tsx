import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import type { CleanupGroup, MediaItem } from '@/api/types'
import { Card } from '@/components/Card'
import { ConfirmDialog } from '@/components/ConfirmDialog'
import { Badge, Button } from '@/components/ui'
import { CheckMark, MediaThumb } from '@/features/media/albums/MediaThumb'
import { Lightbox } from '@/features/media/Lightbox'
import { formatDateTime } from '@/lib/format'
import { bytesOf, formatBytes, isLocked, isPaired, trashOf } from './model'

interface Props {
  group: CleanupGroup
  /** 이 화면에서 지운 사진을 뺀 목록 */
  items: MediaItem[]
  busy: boolean
  onTrash: (items: MediaItem[]) => void
}

const NONE: ReadonlyMap<string, boolean> = new Map()

/** 정리할 사진 한 묶음. 사진을 누르면 남길지 지울지 바뀐다 */
export function CleanupCard({ group, items, busy, onTrash }: Props) {
  const { t } = useTranslation()
  const [picked, setPicked] = useState(NONE)
  const [asking, setAsking] = useState(false)
  const [viewer, setViewer] = useState<number | null>(null)
  const paired = isPaired(group)
  const trash = trashOf(group, items, picked)
  const going = new Set(trash.map((m) => m.id))
  const size = formatBytes(bytesOf(trash))
  const free = items.filter((m) => !isLocked(m))
  const allPicked = free.length > 0 && free.every((m) => going.has(m.id))
  const noneLeft = paired && trash.length === items.length

  const label = (m: MediaItem) =>
    [
      t(m.media_type === 'video' ? 'cleanup.video' : 'cleanup.photo'),
      formatDateTime(m.taken_at ?? m.created_at, m.taken_tz ?? 'Asia/Tokyo'),
      formatBytes(m.byte_size),
      m.is_favorite ? t('cleanup.favorite') : m.primary_locked ? t('cleanup.locked') : null,
      t(going.has(m.id) ? 'cleanup.trash' : 'cleanup.keep'),
    ]
      .filter(Boolean)
      .join(' ')

  return (
    <Card
      as="section"
      className="flex flex-col gap-4"
      data-testid="cleanup-group"
      data-kind={group.kind}
    >
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div className="flex flex-col gap-1">
          <h2 className="text-title">{t(`cleanup.kind.${group.kind}`)}</h2>
          <p className="text-sub tabular-nums text-muted" data-testid="cleanup-summary">
            {t('cleanup.summary', { total: items.length, keep: items.length - trash.length })}
            {trash.length > 0 ? ` · ${t('cleanup.saving', { size })}` : ''}
          </p>
        </div>
        <div className="flex gap-2">
          {paired || free.length === 0 ? null : (
            <Button
              size="sm"
              onClick={() => setPicked(new Map(free.map((m) => [m.id, !allPicked])))}
              data-testid="cleanup-all"
            >
              {t(allPicked ? 'cleanup.clear' : 'cleanup.selectAll')}
            </Button>
          )}
          <Button size="sm" onClick={() => setViewer(0)} data-testid="cleanup-view">
            {t('cleanup.view')}
          </Button>
        </div>
      </div>
      <ul className="grid grid-cols-3 gap-2 sm:grid-cols-4 lg:grid-cols-6">
        {items.map((m) => {
          const out = going.has(m.id)
          return (
            <li key={m.id} className="flex min-w-0 flex-col gap-1">
              <button
                type="button"
                disabled={isLocked(m)}
                aria-pressed={out}
                aria-label={label(m)}
                onClick={() => setPicked((cur) => new Map(cur).set(m.id, !out))}
                data-testid="cleanup-item"
                data-media-id={m.id}
                // 즐겨찾기는 고를 수 없을 뿐 흐리게 보일 이유가 없다
                className="relative block aspect-square w-full overflow-hidden rounded-cell bg-bg-weak disabled:opacity-100"
              >
                <MediaThumb media={m}>
                  <Badge tone={out ? 'danger' : 'neutral'} className="absolute left-1 top-1">
                    {t(out ? 'cleanup.trash' : 'cleanup.keep')}
                  </Badge>
                  {isLocked(m) ? null : <CheckMark on={out} />}
                </MediaThumb>
              </button>
              <span className="text-caption tabular-nums text-muted" aria-hidden>
                {formatBytes(m.byte_size)}
              </span>
              {group.kind === 'blurry' || m.ai_score !== undefined ? (
                <span
                  className="text-caption tabular-nums text-muted"
                  data-testid="cleanup-quality"
                >
                  {group.kind === 'blurry'
                    ? t('cleanup.blurred')
                    : t('cleanup.score', { n: Math.round(m.ai_score! * 100) })}
                </span>
              ) : null}
            </li>
          )
        })}
      </ul>
      {noneLeft ? <p className="text-sub text-error">{t('cleanup.keepOne')}</p> : null}
      <Button
        variant={paired ? 'primary' : 'danger'}
        className="self-start"
        disabled={busy || trash.length === 0 || noneLeft}
        onClick={() => setAsking(true)}
        data-testid="cleanup-run"
      >
        {paired ? t('cleanup.keepBest') : t('cleanup.trashSelected', { n: trash.length })}
      </Button>
      <ConfirmDialog
        open={asking}
        tone="danger"
        title={t('cleanup.confirmTitle', { n: trash.length })}
        message={t('cleanup.confirmBody', { size })}
        confirmLabel={t('cleanup.confirm')}
        cancelLabel={t('common.cancel')}
        onCancel={() => setAsking(false)}
        onConfirm={() => {
          setAsking(false)
          onTrash(trash)
        }}
      />
      {viewer !== null && items[viewer] ? (
        <Lightbox
          items={items}
          index={viewer}
          onIndex={setViewer}
          onClose={() => setViewer(null)}
          cardTitle={() => undefined}
          tz="Asia/Tokyo"
        />
      ) : null}
    </Card>
  )
}
