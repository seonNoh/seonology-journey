import {
  createContext,
  lazy,
  Suspense,
  useCallback,
  useContext,
  useMemo,
  useRef,
  useState,
  type ChangeEvent,
  type ReactNode,
} from 'react'
import { useTranslation } from 'react-i18next'
import { useMatch } from 'react-router'
import { useTrips } from '@/api/trips'
import { i18nComplete } from '@/app/i18n'
import { useToast } from '@/components/Toast'
import type { UploadBatch, UploadSource } from './upload/types'

// 진행 목록, 여행 선택, 올리는 코드는 첫 화면에 넣지 않고 쓸 때 받는다
const loadManager = () => import('./upload/UploadManager')
const UploadManager = lazy(loadManager)
/** 화면 파일을 받지 못했을 때 「다시 시도」를 누를 수 있는 시간 */
const RETRY_MS = 15_000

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
 * 파일 선택 창은 누른 동작 안에서 열어야 하므로 입력 칸은 여기에 두고, 고른 파일은 `UploadManager`에 넘긴다.
 */
export function UploadProvider({
  tripId,
  children,
}: {
  tripId: string | undefined
  children: ReactNode
}) {
  const { t } = useTranslation()
  const { notify } = useToast()
  const inTrip = useMatch('/trips/:tripId/*') !== null
  const trips = useTrips().data ?? []
  /** 한 번 쓴 뒤에는 계속 둔다. 올리는 중인 파일과 시트의 방문 기록을 잃지 않는다 */
  const [used, setUsed] = useState(false)
  const [batches, setBatches] = useState<UploadBatch[]>([])
  const [choosing, setChoosing] = useState<UploadSource | null>(null)
  const [chosen, setChosen] = useState<string | undefined>()
  const seq = useRef(0)
  const cameraRef = useRef<HTMLInputElement>(null)
  const pickerRef = useRef<HTMLInputElement>(null)
  const target = !inTrip && chosen && trips.some((x) => x.id === chosen) ? chosen : tripId

  const withManager = useCallback(
    (then: () => void) => {
      // 받지 못한 파일을 lazy가 기억하면 다시 열 수 없으므로 받은 뒤에 그린다
      const run = (): void =>
        void Promise.all([loadManager(), i18nComplete]).then(
          () => {
            setUsed(true)
            then()
          },
          () =>
            notify(t('common.loadFailed'), 'error', {
              durationMs: RETRY_MS,
              action: { label: t('common.retry'), onAction: run },
            }),
        )
      run()
    },
    [notify, t],
  )

  const pick = (source: UploadSource) =>
    (source === 'camera' ? cameraRef : pickerRef).current?.click()

  const onChange = (e: ChangeEvent<HTMLInputElement>) => {
    const files = Array.from(e.target.files ?? [])
    e.target.value = ''
    if (!target || files.length === 0) return
    const batch = { id: ++seq.current, tripId: target, files }
    withManager(() => setBatches((cur) => [...cur, batch]))
  }
  const onTaken = useCallback(
    (id: number) => setBatches((cur) => cur.filter((b) => b.id !== id)),
    [],
  )

  const needsChoice = !inTrip && trips.length > 1
  const api = useMemo<UploadApi>(() => {
    const open = (source: UploadSource) => () => {
      if (!tripId) notify(t('upload.noTrip'), 'error')
      else if (needsChoice) withManager(() => setChoosing(source))
      else pick(source)
    }
    return { canUpload: !!tripId, openCamera: open('camera'), openPicker: open('picker') }
  }, [tripId, needsChoice, withManager, notify, t])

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
      {used ? (
        <Suspense fallback={null}>
          <UploadManager
            batches={batches}
            onTaken={onTaken}
            trips={trips}
            choosing={choosing}
            tripId={target ?? ''}
            onTripChange={setChosen}
            onPick={pick}
            onCloseChooser={() => setChoosing(null)}
          />
        </Suspense>
      ) : null}
    </Ctx.Provider>
  )
}

export function useUpload(): UploadApi {
  return useContext(Ctx)
}
