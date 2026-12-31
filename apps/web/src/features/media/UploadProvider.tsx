import {
  createContext,
  lazy,
  Suspense,
  useCallback,
  useContext,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { useMatch } from 'react-router'
import { qk, useTrips } from '@/api/hooks'
import { useToast } from '@/components/Toast'
import { Button } from '@/components/ui'
import { errorText } from '@/hooks/useErrorReporter'
import { i18nComplete } from '@/app/i18n'
import type { UploadStage } from './upload'

// 올리는 코드와 여행 선택 시트는 첫 화면에 넣지 않고 쓸 때 받는다
const loadTripSheet = () => import('./UploadTripSheet')
const UploadTripSheet = lazy(loadTripSheet)

type ItemState = 'queued' | UploadStage | 'done' | 'duplicate' | 'error'
interface UploadItem {
  id: number
  file: File
  tripId: string
  state: ItemState
}
type Source = 'camera' | 'picker'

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

/**
 * 사진과 동영상 올리기. 여행 화면에서는 그 여행에 올리고, 그 밖의 화면에서는 올릴 여행을 먼저 고른다.
 * `tripId`는 처음 골라 둘 여행이다.
 */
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
  const inTrip = useMatch('/trips/:tripId/*') !== null
  const trips = useTrips().data ?? []
  const [items, setItems] = useState<UploadItem[]>([])
  const [choosing, setChoosing] = useState<Source | null>(null)
  /** 시트를 한 번이라도 열었다. 닫을 때 방문 기록과 초점을 되돌리도록 그 뒤로는 계속 둔다 */
  const [sheetUsed, setSheetUsed] = useState(false)
  const [chosen, setChosen] = useState<string | undefined>()
  const seq = useRef(0)
  const cameraRef = useRef<HTMLInputElement>(null)
  const pickerRef = useRef<HTMLInputElement>(null)
  const target =
    !inTrip && chosen && trips.some((x) => x.id === chosen) ? chosen : (tripId ?? undefined)

  const run = useCallback(
    async (entries: UploadItem[]) => {
      const setState = (id: number, state: ItemState) =>
        setItems((cur) => cur.map((i) => (i.id === id ? { ...i, state } : i)))
      const mod = await import('./upload').catch(() => null)
      if (!mod) {
        entries.forEach((e) => setState(e.id, 'error'))
        notify(t('upload.networkError'), 'error')
        return
      }
      const { UploadError, uploadMediaFile } = mod
      const finished = new Set<number>()
      // 모바일 회선을 고려해 한 번에 2개까지 올린다
      const queue = [...entries]
      const worker = async () => {
        for (let e = queue.shift(); e; e = queue.shift()) {
          const { id, file } = e
          try {
            const r = await uploadMediaFile(e.tripId, file, (s) => setState(id, s))
            setState(id, r.duplicate ? 'duplicate' : 'done')
            finished.add(id)
          } catch (err) {
            setState(id, 'error')
            const reason =
              err instanceof UploadError ? t(`upload.${err.reason}`) : errorText(t, err)
            notify(`${file.name}: ${reason}`, 'error')
          }
        }
      }
      await Promise.all([worker(), worker()])
      await qc.invalidateQueries({ queryKey: qk.media })
      if (finished.size > 0) notify(t('upload.done', { count: finished.size }), 'ok')
      // 실패한 파일은 다시 올릴 수 있도록 남긴다
      window.setTimeout(() => setItems((cur) => cur.filter((i) => !finished.has(i.id))), 4000)
    },
    [qc, notify, t],
  )

  const onChange = (e: React.ChangeEvent<HTMLInputElement>) => {
    const files = Array.from(e.target.files ?? [])
    e.target.value = ''
    if (!target || files.length === 0) return
    const entries = files.map((file) => ({
      id: ++seq.current,
      file,
      tripId: target,
      state: 'queued' as ItemState,
    }))
    setItems((cur) => [...cur, ...entries])
    void run(entries)
  }

  const retry = () => {
    const failed = items
      .filter((i) => i.state === 'error')
      .map((i) => ({ ...i, state: 'queued' as ItemState }))
    setItems((cur) => cur.map((i) => failed.find((f) => f.id === i.id) ?? i))
    void run(failed)
  }

  const needsChoice = !inTrip && trips.length > 1
  const api = useMemo<UploadApi>(() => {
    const open = (source: Source) => () => {
      if (!tripId) notify(t('upload.noTrip'), 'error')
      else if (needsChoice)
        // 받지 못한 파일을 lazy가 기억하면 다시 열 수 없으므로 받은 뒤에 그린다
        void Promise.all([loadTripSheet(), i18nComplete]).then(
          () => {
            setSheetUsed(true)
            setChoosing(source)
          },
          () => notify(t('common.loadFailed'), 'error'),
        )
      else (source === 'camera' ? cameraRef : pickerRef).current?.click()
    }
    return { canUpload: !!tripId, openCamera: open('camera'), openPicker: open('picker') }
  }, [tripId, needsChoice, notify, t])

  /** 올리는 곳이 섞일 수 있으므로 여행마다 묶어 이름을 보인다 */
  const groups = [...new Set(items.map((i) => i.tripId))].map((id) => ({
    id,
    title: trips.find((x) => x.id === id)?.title,
    items: items.filter((i) => i.tripId === id),
  }))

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
      {sheetUsed ? (
        <Suspense fallback={null}>
          <UploadTripSheet
            open={choosing !== null}
            onClose={() => setChoosing(null)}
            trips={trips}
            value={target ?? ''}
            onChange={setChosen}
            confirmLabel={choosing === 'camera' ? t('nav.camera') : t('upload.button')}
            onConfirm={() => {
              ;(choosing === 'camera' ? cameraRef : pickerRef).current?.click()
              setChoosing(null)
            }}
          />
        </Suspense>
      ) : null}
      {items.length > 0 ? (
        <div
          role="status"
          aria-live="polite"
          data-testid="upload-tray"
          className="elevation-float fixed bottom-[var(--float-bottom)] left-4 right-20 z-[9000] max-h-[40dvh] overflow-auto rounded-card border border-line bg-bg-raised p-4 sm:left-auto sm:right-24 sm:w-[340px] lg:right-8"
        >
          <p className="text-sub font-semibold">{t('upload.title')}</p>
          {groups.map((g) => (
            <section key={g.id} className="mt-2">
              {g.title ? (
                <h2 className="truncate text-sub text-muted" data-testid="upload-target">
                  {g.title}
                </h2>
              ) : null}
              <ul className="mt-1 flex flex-col gap-1">
                {g.items.map((i) => (
                  <li key={i.id} className="flex items-center justify-between gap-2 text-caption">
                    <span className="truncate">{i.file.name}</span>
                    <span
                      className={`shrink-0 ${
                        i.state === 'error'
                          ? 'text-error'
                          : i.state === 'done' || i.state === 'duplicate'
                            ? 'text-success-text'
                            : 'text-muted'
                      }`}
                    >
                      {t(`upload.state.${i.state}`)}
                    </span>
                  </li>
                ))}
              </ul>
            </section>
          ))}
          {items.some((i) => i.state === 'error') ? (
            <div className="mt-3 flex gap-2">
              <Button size="sm" variant="outline" onClick={retry} data-testid="upload-retry">
                {t('upload.retry')}
              </Button>
              <Button
                size="sm"
                onClick={() => setItems((cur) => cur.filter((i) => i.state !== 'error'))}
              >
                {t('common.close')}
              </Button>
            </div>
          ) : null}
        </div>
      ) : null}
    </Ctx.Provider>
  )
}

export function useUpload(): UploadApi {
  return useContext(Ctx)
}
