import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ApiError } from '@/api/client'
import { createDownload } from '@/api/downloads'
import { fetchMediaDetail } from '@/api/media'
import type { DownloadCreateRequest, DownloadResult } from '@/api/types'
import { Progress } from '@/components/Progress'
import { Sheet } from '@/components/Sheet'
import { Button, ErrorNotice } from '@/components/ui'
import { formatBytes, zipName } from './filename'
import { saveFilePicker, type DownloadSource, type SaveProgress, type SaveResult } from './types'

export type { DownloadSource } from './types'

export interface DownloadSheetProps {
  open: boolean
  onClose: () => void
  source: DownloadSource
}

/** 원본을 내려받는 시트. 저장 창이 있으면 브라우저가 zip을 만들고, 없으면 서버가 만든 zip을 받는다 */
export function DownloadSheet({ open, onClose, source }: DownloadSheetProps) {
  const { t } = useTranslation()
  const [saving, setSaving] = useState(false)
  return (
    <Sheet
      open={open}
      onClose={onClose}
      title={t('download.title')}
      dirty={saving}
      confirmDiscardMessage={t('download.closeMessage')}
    >
      <DownloadBody source={source} onClose={onClose} onSaving={setSaving} />
    </Sheet>
  )
}

type Failure = 'network' | 'space' | 'absent' | 'expired' | 'failed'

type Phase =
  | { name: 'ready'; failure?: Failure; stopped?: boolean }
  | { name: 'saving'; progress: SaveProgress | null }
  | { name: 'saved'; result: SaveResult }
  /** 원본의 주소나 서버 zip을 기다리는 중 */
  | { name: 'asking' }
  | { name: 'links'; result: DownloadResult }

function failureOf(e: unknown): Failure {
  if (e instanceof DOMException && e.name === 'QuotaExceededError') return 'space'
  // fetch가 연결에 실패하면 TypeError를 던진다
  if ((e instanceof ApiError && e.code === 'NETWORK') || e instanceof TypeError) return 'network'
  return 'failed'
}

function requestOf(source: DownloadSource): DownloadCreateRequest {
  if (source.kind === 'trip') return { trip_id: source.tripId }
  if (source.kind === 'album') return { album_id: source.albumId }
  return { media_ids: [...new Set(source.mediaIds)] }
}

function DownloadBody({
  source,
  onClose,
  onSaving,
}: {
  source: DownloadSource
  onClose: () => void
  onSaving: (on: boolean) => void
}) {
  const { t } = useTranslation()
  const [phase, setPhase] = useState<Phase>({ name: 'ready' })
  const running = useRef<AbortController | null>(null)
  const saving = phase.name === 'saving'
  const single = source.kind === 'media' && source.mediaIds.length === 1 ? source.mediaIds[0] : null

  /** 닫기 전에 묻는 상태를 화면과 함께 바꾼다. 따로 바꾸면 그사이에 누른 닫기가 묻지 않고 지나간다 */
  const show = (next: Phase) => {
    setPhase(next)
    onSaving(next.name === 'saving')
  }

  useEffect(
    () => () => {
      running.current?.abort()
      onSaving(false)
    },
    [onSaving],
  )

  useEffect(() => {
    if (!saving) return
    const warn = (e: BeforeUnloadEvent) => e.preventDefault()
    window.addEventListener('beforeunload', warn)
    return () => window.removeEventListener('beforeunload', warn)
  }, [saving])

  /** 앞의 작업을 끝내고 새 작업을 시작한다. 중단한 작업의 결과는 화면에 반영하지 않는다 */
  async function run(first: Phase, work: (signal: AbortSignal) => Promise<Phase>) {
    running.current?.abort()
    const controller = new AbortController()
    running.current = controller
    show(first)
    let next: Phase
    try {
      next = await work(controller.signal)
    } catch (e) {
      next = controller.signal.aborted
        ? { name: 'ready', stopped: true }
        : { name: 'ready', failure: failureOf(e) }
    }
    if (running.current === controller) show(next)
  }

  async function save() {
    let handle
    try {
      // 누른 동작 안에서 바로 불러야 저장 창이 열린다
      handle = await saveFilePicker()!({
        suggestedName: zipName(source.title),
        types: [{ accept: { 'application/zip': ['.zip'] } }],
      })
    } catch (e) {
      // 사용자가 저장 창을 닫았다
      if (!(e instanceof DOMException && e.name === 'AbortError'))
        setPhase({ name: 'ready', failure: 'failed' })
      return
    }
    await run({ name: 'saving', progress: null }, async (signal) => {
      const { saveZip } = await import('./saveZip')
      const result = await saveZip(handle, source, signal, (progress) => {
        if (!signal.aborted) setPhase({ name: 'saving', progress })
      })
      return result.files > 0 ? { name: 'saved', result } : { name: 'ready', failure: 'absent' }
    })
  }

  const askServer = () =>
    run({ name: 'asking' }, async (signal) => {
      const result = await createDownload(requestOf(source), signal)
      return result.items.length > 0
        ? { name: 'links', result }
        : { name: 'ready', failure: 'absent' }
    })

  const openFile = (id: string) =>
    run({ name: 'asking' }, async (signal) => {
      const { original_url } = await fetchMediaDetail(id, signal)
      signal.throwIfAborted()
      if (!original_url) return { name: 'ready', failure: 'absent' }
      // 주소에 내려받을 이름이 들어 있어 화면은 그대로 있고 파일만 받는다
      const link = document.createElement('a')
      link.href = original_url
      link.rel = 'noreferrer'
      link.click()
      return { name: 'ready' }
    })

  if (phase.name === 'saving') {
    const p = phase.progress
    return (
      <div className="flex flex-col gap-4" data-testid="download-saving">
        {p ? (
          <Progress
            label={t('download.saving')}
            value={p.totalBytes ? p.bytes : p.files}
            max={p.totalBytes || p.totalFiles}
            valueText={`${t('download.files', { done: p.files, total: p.totalFiles })} · ${
              p.totalBytes
                ? `${formatBytes(p.bytes)} / ${formatBytes(p.totalBytes)}`
                : formatBytes(p.bytes)
            }`}
          />
        ) : (
          <p role="status" className="text-body text-muted">
            {t('download.preparing')}
          </p>
        )}
        <Skipped count={p?.skipped ?? 0} />
        <p className="text-sub text-muted">{t('download.keepOpen')}</p>
        <Button
          variant="danger"
          block
          onClick={() => running.current?.abort()}
          data-testid="download-stop"
        >
          {t('download.stop')}
        </Button>
      </div>
    )
  }

  if (phase.name === 'saved')
    return (
      <div className="flex flex-col gap-4" data-testid="download-saved">
        <p role="status" className="text-body">
          {t('download.saved', {
            count: phase.result.files,
            size: formatBytes(phase.result.bytes),
          })}
        </p>
        <Skipped count={phase.result.skipped} />
        <Button variant="primary" block onClick={onClose}>
          {t('common.close')}
        </Button>
      </div>
    )

  if (phase.name === 'links')
    return (
      <div className="flex flex-col gap-4" data-testid="download-links">
        <p role="status" className="text-body">
          {t('download.linksReady')}
        </p>
        <ul className="flex flex-col gap-2">
          {phase.result.items.map((file) => (
            <li key={file.url}>
              <a
                href={file.url}
                rel="noreferrer"
                data-testid="download-link"
                onClick={(e) => {
                  // 만료된 주소를 열면 앱 대신 오류 응답이 보인다
                  if (Date.parse(file.expires_at) > Date.now()) return
                  e.preventDefault()
                  setPhase({ name: 'ready', failure: 'expired' })
                }}
                className="motion-press flex min-h-14 flex-col justify-center gap-1 rounded-button border border-brand-text bg-bg-raised px-4 py-2 text-brand-text hover:bg-brand-weak"
              >
                <span className="break-all text-body font-semibold">{file.file_name}</span>
                <span className="text-sub text-muted">
                  {t('download.fileInfo', {
                    count: file.item_count,
                    size: formatBytes(file.byte_size),
                  })}
                </span>
              </a>
            </li>
          ))}
        </ul>
        <Skipped count={phase.result.skipped_count} />
        <p className="text-sub text-muted">{t('download.linksExpire')}</p>
      </div>
    )

  const asking = phase.name === 'asking'
  const picker = !!saveFilePicker()
  return (
    <div className="flex flex-col gap-4" data-testid="download-ready">
      {phase.name === 'ready' && phase.failure ? (
        <ErrorNotice text={t(`download.failure.${phase.failure}`)} />
      ) : null}
      {phase.name === 'ready' && phase.stopped ? (
        <p role="status" className="text-body">
          {t('download.stopped')}
        </p>
      ) : null}
      <p className="text-body">{t(picker ? 'download.introSave' : 'download.introServer')}</p>
      <div className="flex flex-col gap-2">
        {single ? (
          <Button
            variant="primary"
            block
            disabled={asking}
            onClick={() => void openFile(single)}
            data-testid="download-file"
          >
            {t('download.file')}
          </Button>
        ) : null}
        {picker ? (
          <Button
            variant={single ? 'outline' : 'primary'}
            block
            disabled={asking}
            onClick={() => void save()}
            data-testid="download-save"
          >
            {t('download.save')}
          </Button>
        ) : null}
        <Button
          variant={picker || single ? 'outline' : 'primary'}
          block
          disabled={asking}
          onClick={() => void askServer()}
          data-testid="download-server"
        >
          {t('download.server')}
        </Button>
      </div>
      {asking ? (
        <p role="status" className="text-sub text-muted">
          {t('download.asking')}
        </p>
      ) : null}
    </div>
  )
}

function Skipped({ count }: { count: number }) {
  const { t } = useTranslation()
  return count > 0 ? (
    <p className="text-sub text-muted" data-testid="download-skipped">
      {t('download.skipped', { count })}
    </p>
  ) : null
}
