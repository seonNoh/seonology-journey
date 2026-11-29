import {
  createContext,
  useCallback,
  useContext,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { qk } from '@/api/hooks'
import { useToast } from '@/components/Toast'
import { PosterError } from './poster'
import { uploadMediaFile, type UploadStage } from './upload'

type ItemState = 'queued' | UploadStage | 'done' | 'duplicate' | 'error'
interface UploadItem {
  id: number
  name: string
  state: ItemState
}

interface UploadApi {
  /** 사진 한 장 즉시 촬영(모바일은 카메라가 열린다) */
  openCamera: () => void
  /** 여러 파일 선택 */
  openPicker: () => void
  canUpload: boolean
}

const Ctx = createContext<UploadApi>({
  openCamera: () => {},
  openPicker: () => {},
  canUpload: false,
})

export function UploadProvider({
  tripId,
  children,
}: {
  tripId: string | undefined
  children: ReactNode
}) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const { notify } = useToast()
  const [items, setItems] = useState<UploadItem[]>([])
  const seq = useRef(0)
  const cameraRef = useRef<HTMLInputElement>(null)
  const pickerRef = useRef<HTMLInputElement>(null)

  const patch = useCallback(
    (id: number, state: ItemState) =>
      setItems((cur) => cur.map((i) => (i.id === id ? { ...i, state } : i))),
    [],
  )

  const enqueue = useCallback(
    async (files: File[]) => {
      if (!tripId || files.length === 0) return
      const entries = files.map((f) => ({ id: ++seq.current, file: f }))
      setItems((cur) => [
        ...cur,
        ...entries.map((e) => ({ id: e.id, name: e.file.name, state: 'queued' as ItemState })),
      ])
      let ok = 0
      // 모바일 회선을 고려해 한 번에 2개까지 올린다
      const queue = [...entries]
      const worker = async () => {
        for (let e = queue.shift(); e; e = queue.shift()) {
          try {
            const r = await uploadMediaFile(tripId, e.file, (s) => patch(e.id, s))
            patch(e.id, r.duplicate ? 'duplicate' : 'done')
            ok++
          } catch (err) {
            patch(e.id, 'error')
            const reason =
              err instanceof PosterError
                ? t('upload.posterFailed')
                : err instanceof Error
                  ? err.message
                  : t('common.error')
            notify(`${e.file.name}: ${reason}`, 'error')
          }
        }
      }
      await Promise.all([worker(), worker()])
      await qc.invalidateQueries({ queryKey: qk.media })
      if (ok > 0) notify(t('upload.done', { count: ok }), 'ok')
      window.setTimeout(
        () => setItems((cur) => cur.filter((i) => !entries.some((e) => e.id === i.id))),
        4000,
      )
    },
    [tripId, patch, qc, notify, t],
  )

  const onChange = (e: React.ChangeEvent<HTMLInputElement>) => {
    const files = Array.from(e.target.files ?? [])
    e.target.value = ''
    void enqueue(files)
  }

  const api = useMemo<UploadApi>(
    () => ({
      canUpload: !!tripId,
      openCamera: () => (tripId ? cameraRef.current?.click() : notify(t('upload.noTrip'), 'error')),
      openPicker: () => (tripId ? pickerRef.current?.click() : notify(t('upload.noTrip'), 'error')),
    }),
    [tripId, notify, t],
  )

  const active = items.length > 0
  return (
    <Ctx.Provider value={api}>
      {children}
      <input
        ref={cameraRef}
        type="file"
        accept="image/*"
        capture="environment"
        className="hidden"
        onChange={onChange}
        data-testid="camera-input"
      />
      <input
        ref={pickerRef}
        type="file"
        accept="image/*,video/*"
        multiple
        className="hidden"
        onChange={onChange}
        data-testid="upload-input"
      />
      {active ? (
        <div
          role="status"
          aria-live="polite"
          data-testid="upload-tray"
          className="fixed inset-x-4 z-[9000] rounded-card border border-line-soft bg-white p-3 bottom-[calc(72px+env(safe-area-inset-bottom))] lg:inset-x-auto lg:bottom-6 lg:right-8 lg:w-[340px]"
        >
          <p className="mb-2 text-sub font-medium">{t('upload.title')}</p>
          <ul className="flex flex-col gap-1">
            {items.map((i) => (
              <li key={i.id} className="flex items-center justify-between gap-2 text-caption">
                <span className="truncate">{i.name}</span>
                <span
                  className={`font-mono ${i.state === 'error' ? 'text-danger' : i.state === 'done' || i.state === 'duplicate' ? 'text-ok' : 'text-gray-80'}`}
                >
                  {t(`upload.state.${i.state}`)}
                </span>
              </li>
            ))}
          </ul>
        </div>
      ) : null}
    </Ctx.Provider>
  )
}

export function useUpload(): UploadApi {
  return useContext(Ctx)
}
