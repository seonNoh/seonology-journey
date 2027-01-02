import {
  useCallback,
  useEffect,
  useRef,
  useState,
  type PointerEvent,
  type SyntheticEvent,
} from 'react'
import { useTranslation } from 'react-i18next'
import { fetchMediaDetail } from '@/api/media'
import type { MediaItem, MediaVariant } from '@/api/types'
import { Icon } from '@/components/Icon'

const MAX_SCALE = 5
const STEP = 1.6
const DOUBLE = 2.5
/** 이만큼 옆으로 밀면 다음 사진으로 넘긴다 */
const SWIPE_PX = 60

const FIT = { scale: 1, x: 0, y: 0 }

interface StageProps {
  item: MediaItem
  /** 다른 창이 위에 있으면 단축키를 받지 않는다 */
  active: boolean
  /** 1이면 다음, -1이면 이전 */
  onSwipe?: (step: 1 | -1) => void
}

/** 사진 확대: 두 손가락, 두 번 누르기, 버튼, `+`와 `-` 키. 확대하지 않은 상태에서 옆으로 밀면 넘긴다 */
function ZoomPhoto({ item: m, active, onSwipe }: StageProps) {
  const { t } = useTranslation()
  const box = useRef<HTMLDivElement>(null)
  const img = useRef<HTMLImageElement>(null)
  const [view, setView] = useState(FIT)
  const points = useRef(new Map<number, { x: number; y: number }>())
  /** 한 손가락으로 시작한 위치. 두 손가락을 대면 넘기지 않는다 */
  const swipe = useRef<{ x: number; y: number } | null>(null)

  /** 화면의 (cx, cy)에 있는 점을 그대로 두고 확대한다. 사진이 화면 밖으로 완전히 나가지 않게 막는다 */
  const zoom = useCallback((factor: number, cx?: number, cy?: number, dx = 0, dy = 0) => {
    const b = box.current?.getBoundingClientRect()
    const i = img.current
    if (!b || !i) return
    setView((old) => {
      const scale = Math.min(MAX_SCALE, Math.max(1, old.scale * factor))
      if (scale === 1) return FIT
      const px = (cx ?? b.left + b.width / 2) - (b.left + b.width / 2)
      const py = (cy ?? b.top + b.height / 2) - (b.top + b.height / 2)
      const k = scale / old.scale
      const maxX = Math.max(0, (i.offsetWidth * scale - b.width) / 2)
      const maxY = Math.max(0, (i.offsetHeight * scale - b.height) / 2)
      const within = (v: number, max: number) => Math.min(max, Math.max(-max, v))
      return {
        scale,
        x: within(px - (px - old.x) * k + dx, maxX),
        y: within(py - (py - old.y) * k + dy, maxY),
      }
    })
  }, [])

  useEffect(() => {
    if (!active) return
    const onKey = (e: KeyboardEvent) => {
      if (e.ctrlKey || e.metaKey || e.altKey) return
      if (e.key === '+' || e.key === '=') zoom(STEP)
      if (e.key === '-') zoom(1 / STEP)
      if (e.key === '0') setView(FIT)
    }
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
  }, [active, zoom])

  useEffect(() => {
    const el = box.current
    if (!el) return
    // 트랙패드로 벌리면 ctrl이 눌린 휠로 온다. 화면 전체가 확대되는 것을 막아야 하므로 직접 단다
    const onWheel = (e: WheelEvent) => {
      if (!e.ctrlKey) return
      e.preventDefault()
      zoom(Math.exp(-e.deltaY / 100), e.clientX, e.clientY)
    }
    el.addEventListener('wheel', onWheel, { passive: false })
    return () => el.removeEventListener('wheel', onWheel)
  }, [zoom])

  const onPointerDown = (e: PointerEvent) => {
    if ((e.target as Element).closest('button')) return
    points.current.set(e.pointerId, { x: e.clientX, y: e.clientY })
    swipe.current =
      points.current.size === 1 && view.scale === 1 && e.pointerType !== 'mouse'
        ? { x: e.clientX, y: e.clientY }
        : null
    if (view.scale > 1 || points.current.size > 1) box.current?.setPointerCapture(e.pointerId)
  }
  const onPointerMove = (e: PointerEvent) => {
    const old = points.current.get(e.pointerId)
    if (!old) return
    const now = { x: e.clientX, y: e.clientY }
    const other = [...points.current].find(([id]) => id !== e.pointerId)?.[1]
    points.current.set(e.pointerId, now)
    if (other) {
      const was = Math.hypot(old.x - other.x, old.y - other.y)
      const is = Math.hypot(now.x - other.x, now.y - other.y)
      if (was > 0) zoom(is / was, (now.x + other.x) / 2, (now.y + other.y) / 2)
    } else if (view.scale > 1) zoom(1, undefined, undefined, now.x - old.x, now.y - old.y)
  }
  const onPointerEnd = (e: PointerEvent) => {
    const from = swipe.current
    if (from && e.type === 'pointerup') {
      const dx = e.clientX - from.x
      if (Math.abs(dx) > SWIPE_PX && Math.abs(dx) > Math.abs(e.clientY - from.y) * 2)
        onSwipe?.(dx < 0 ? 1 : -1)
    }
    swipe.current = null
    points.current.delete(e.pointerId)
  }

  const btn =
    'flex h-12 w-12 items-center justify-center rounded-pill bg-scrim text-on-scrim hover:bg-scrim-hover'
  return (
    <div
      ref={box}
      data-testid="zoom-stage"
      data-scale={view.scale.toFixed(2)}
      onPointerDown={onPointerDown}
      onPointerMove={onPointerMove}
      onPointerUp={onPointerEnd}
      onPointerCancel={onPointerEnd}
      onDoubleClick={(e) => {
        if ((e.target as Element).closest('button')) return
        if (view.scale > 1) setView(FIT)
        else zoom(DOUBLE, e.clientX, e.clientY)
      }}
      className={`relative flex h-full w-full items-center justify-center overflow-hidden ${
        view.scale > 1 ? 'cursor-grab touch-none' : 'touch-pan-y'
      }`}
    >
      <img
        ref={img}
        src={m.thumb_lg_url ?? m.thumb_sm_url ?? m.original_url}
        alt={m.ai_caption ?? ''}
        draggable={false}
        className="max-h-full max-w-full select-none object-contain"
        style={{ transform: `translate(${view.x}px, ${view.y}px) scale(${view.scale})` }}
        data-testid="lightbox-image"
      />
      <div className="absolute bottom-2 right-2 flex gap-1">
        <button
          type="button"
          onClick={() => zoom(1 / STEP)}
          disabled={view.scale === 1}
          aria-label={t('gallery.zoomOut')}
          data-testid="zoom-out"
          className={btn}
        >
          <Icon name="minus" size={24} />
        </button>
        <button
          type="button"
          onClick={() => zoom(STEP)}
          disabled={view.scale === MAX_SCALE}
          aria-label={t('gallery.zoomIn')}
          data-testid="zoom-in"
          className={btn}
        >
          <Icon name="plus" size={24} />
        </button>
      </div>
    </div>
  )
}

/** HEVC와 MOV는 브라우저마다 재생 여부가 다르다. 재생할 수 없다고 답한 형식은 받아 보지 않는다 */
const UNSURE = /quicktime|hevc|hvc1|hev1|x-m4v|3gpp/i

function unplayable(mime: string): boolean {
  return UNSURE.test(mime) && document.createElement('video').canPlayType(mime) === ''
}

interface Source {
  url: string
  /** 휴대폰이나 서버가 만든 재생본 */
  converted: boolean
}

/** 재생본이 있으면 재생본, 없으면 브라우저가 재생할 수 있는 원본. 둘 다 없으면 null */
export function playbackSource(
  m: Pick<MediaItem, 'original_url' | 'original_state' | 'mime_type'>,
  variants: readonly MediaVariant[] = [],
): Source | null {
  const playback = variants.find((v) => v.kind === 'playback')
  if (playback) return { url: playback.url, converted: true }
  const stored = (m.original_state ?? 'stored') === 'stored'
  return stored && m.original_url && !unplayable(m.mime_type ?? '')
    ? { url: m.original_url, converted: false }
    : null
}

function VideoPlayer({ item: m, startMs }: { item: MediaItem; startMs?: number }) {
  const { t } = useTranslation()
  const [fresh, setFresh] = useState<Source | null>(null)
  const [failed, setFailed] = useState(false)
  const alive = useRef(true)
  useEffect(() => {
    alive.current = true
    return () => {
      alive.current = false
    }
  }, [])
  const source = fresh ?? playbackSource(m, m.variants)
  const poster = m.thumb_lg_url ?? m.thumb_sm_url

  /** 주소의 유효 시간이 지났을 수 있으므로 한 번만 새 주소를 받아 다시 재생한다 */
  const retry = async () => {
    if (fresh) return setFailed(true)
    const next = await fetchMediaDetail(m.id).then(
      (d) => playbackSource({ ...d.media, original_url: d.original_url ?? undefined }, d.variants),
      () => null,
    )
    if (!alive.current) return
    if (next && next.url !== source?.url) setFresh(next)
    else setFailed(true)
  }

  if (!source || failed) {
    const text =
      m.processing_status === 'failed'
        ? t('gallery.videoBroken')
        : source?.converted
          ? t('gallery.videoError')
          : t('gallery.needsConvert')
    return (
      <div
        className="flex max-h-full max-w-full flex-col items-center gap-4"
        data-testid="video-notice"
      >
        {poster ? (
          <img
            src={poster}
            alt={m.ai_caption ?? ''}
            className="min-h-0 max-w-full object-contain"
          />
        ) : null}
        <p role="status" className="shrink-0 text-center text-body">
          {text}
        </p>
      </div>
    )
  }

  const onLoadedMetadata = (e: SyntheticEvent<HTMLVideoElement>) => {
    const v = e.currentTarget
    // 소리만 재생할 수 있는 HEVC는 오류 없이 검은 화면이 된다
    if (!source.converted && v.videoWidth === 0) return setFailed(true)
    if (startMs) v.currentTime = startMs / 1000
  }
  return (
    // 목록에서 누른 동작으로 열리므로 바로 재생한다. 막히면 기본 재생 버튼으로 시작한다
    <video
      key={source.url}
      src={source.url}
      poster={poster}
      controls
      autoPlay
      playsInline
      onLoadedMetadata={onLoadedMetadata}
      onError={() => void retry()}
      className="max-h-full max-w-full object-contain"
      aria-label={t('gallery.video')}
      data-testid="lightbox-video"
    />
  )
}

/** 사진이나 동영상 한 장. 부모는 높이가 정해진 칸이어야 한다 */
export function MediaStage({ startMs, ...props }: StageProps & { startMs?: number }) {
  const { item } = props
  return item.media_type === 'video' ? (
    <VideoPlayer key={item.id} item={item} startMs={startMs ?? item.match_ms} />
  ) : (
    <ZoomPhoto key={item.id} {...props} />
  )
}
