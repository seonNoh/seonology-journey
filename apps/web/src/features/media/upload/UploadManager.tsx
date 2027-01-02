import { useEffect, useRef, useState, useSyncExternalStore } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { qk } from '@/api/keys'
import { mediaRelatedKeys, refreshMedia } from '@/api/mediaCache'
import type { MediaItem } from '@/api/types'
import { useToast } from '@/components/Toast'
import { Button } from '@/components/ui'
import { setHidden } from '@/features/trips/deletedIds'
import { UploadQueue } from './queue'
import type { UploadManagerProps } from './types'
import { UploadRow } from './UploadRow'
import UploadTripSheet from './UploadTripSheet'

/** 여러 장을 올리는 동안 목록을 한 장마다 다시 읽지 않도록 모으는 시간 */
const REFRESH_MS = 1000

/** 올린 사진을 모아 캐시에 반영한다 */
function useMediaRefresh() {
  const qc = useQueryClient()
  const uploaded = useRef(new Map<string, MediaItem>())
  const timer = useRef(0)
  return (media: MediaItem) => {
    uploaded.current.set(media.id, media)
    timer.current ||= window.setTimeout(() => {
      timer.current = 0
      const changes = uploaded.current
      uploaded.current = new Map()
      void refreshMedia(qc, changes)
    }, REFRESH_MS)
  }
}

/** 고른 파일을 올리고 진행 목록을 보인다. `UploadProvider`가 처음 쓸 때 받아 계속 둔다 */
export default function UploadManager({
  batches,
  onTaken,
  trips,
  choosing,
  tripId,
  onTripChange,
  onPick,
  onCloseChooser,
}: UploadManagerProps) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const { notify } = useToast()
  const [queue] = useState(() => new UploadQueue())
  const items = useSyncExternalStore(queue.subscribe, queue.getItems)
  const refresh = useMediaRefresh()

  // 아래 효과가 묶음을 넘기기 전에 정해야 한다
  useEffect(() => {
    queue.handlers = {
      onDone: refresh,
      onDuplicate: (mediaId) => {
        if (!mediaId) return
        // 휴지통에 있던 사진이면 서버가 되살렸다
        setHidden(mediaId, false)
        for (const queryKey of [qk.media, ...mediaRelatedKeys()])
          void qc.invalidateQueries({ queryKey })
      },
      onIdle: (count) => {
        if (count > 0) notify(t('uploadQueue.done', { count }), 'ok')
      },
    }
  })

  useEffect(() => {
    for (const batch of batches) {
      queue.add(batch)
      onTaken(batch.id)
    }
  }, [batches, onTaken, queue])

  /** 올리는 곳이 섞일 수 있으므로 여행마다 묶어 이름을 보인다 */
  const groups = [...new Set(items.map((i) => i.tripId))].map((id) => ({
    id,
    title: trips.find((x) => x.id === id)?.title,
    items: items.filter((i) => i.tripId === id),
  }))
  const failed = items.filter((i) => i.state === 'error')

  return (
    <>
      <UploadTripSheet
        open={choosing !== null}
        onClose={onCloseChooser}
        trips={trips}
        value={tripId}
        onChange={onTripChange}
        confirmLabel={choosing === 'camera' ? t('nav.camera') : t('upload.button')}
        onConfirm={() => {
          if (choosing) onPick(choosing)
          onCloseChooser()
        }}
      />
      {items.length > 0 ? (
        // 진행률이 바뀔 때마다 읽지 않도록 알림 영역으로 두지 않는다. 완료는 알림이, 실패는 그 파일의 줄이 읽어 준다
        <div
          role="region"
          aria-label={t('uploadQueue.title')}
          data-testid="upload-tray"
          className="elevation-float fixed bottom-[var(--float-bottom)] left-4 right-20 z-[9000] max-h-[40dvh] overflow-auto rounded-card border border-line bg-bg-raised p-4 sm:left-auto sm:right-24 sm:w-[340px] lg:right-8"
        >
          <p className="text-sub font-semibold">{t('uploadQueue.title')}</p>
          {groups.map((g) => (
            <section key={g.id} className="mt-2">
              {g.title ? (
                <h2 className="truncate text-sub text-muted" data-testid="upload-target">
                  {g.title}
                </h2>
              ) : null}
              <ul className="mt-1 flex flex-col gap-2">
                {g.items.map((i) => (
                  <UploadRow key={i.id} item={i} queue={queue} />
                ))}
              </ul>
            </section>
          ))}
          {failed.length > 0 ? (
            <div className="mt-3 flex gap-2">
              {failed.some((i) => i.retryable) ? (
                <Button
                  size="sm"
                  variant="outline"
                  onClick={() => queue.retryFailed()}
                  data-testid="upload-retry"
                >
                  {t('uploadQueue.retry')}
                </Button>
              ) : null}
              <Button size="sm" onClick={() => queue.dismissFailed()} data-testid="upload-dismiss">
                {t('common.close')}
              </Button>
            </div>
          ) : null}
        </div>
      ) : null}
    </>
  )
}
