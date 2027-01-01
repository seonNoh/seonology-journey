import { useLayoutEffect, useRef, useState, type PointerEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Icon } from '@/components/Icon'
import { Button } from '@/components/ui'
import { isPdfPage, scrollTopFor, type OriginalPage } from './original'

const ZOOMS = [1, 1.5, 2, 3] as const
/** 품목을 골랐을 때의 배율 */
const LINE_ZOOM = 1
/** 이 시간 안에 새 주소도 실패하면 기한이 아니라 형식 문제로 본다 */
const RENEW_GAP_MS = 60_000

export interface LineFocus {
  /** 원본의 위치(0~1). `lineRatio`의 값 */
  ratio: number
  /** 같은 줄을 다시 눌러도 움직이도록 누를 때마다 바꾼다 */
  token: number
}

const linkClass =
  'motion-press inline-flex min-h-12 items-center gap-2 rounded-button px-3 text-sub font-semibold text-brand-text hover:bg-bg-weak'

function PdfPage({ page, index }: { page: OriginalPage; index: number }) {
  const { t } = useTranslation()
  return (
    <div className="flex h-full min-h-0 flex-col" data-testid="original-pdf">
      <div className="flex shrink-0 flex-wrap items-center gap-1 border-b border-line px-2">
        <a href={page.url} target="_blank" rel="noopener noreferrer" className={linkClass}>
          <Icon name="external-link" size={16} />
          {t('receipt.original.open')}
        </a>
        <a href={page.url} download className={linkClass}>
          <Icon name="file-text" size={16} />
          {t('receipt.original.download')}
        </a>
      </div>
      <object
        data={page.url}
        type="application/pdf"
        aria-label={t('receipt.original.page', { page: index + 1 })}
        className="min-h-0 w-full flex-1 bg-bg-weak"
      >
        <p className="p-6 text-body text-muted">{t('receipt.original.noPdf')}</p>
      </object>
    </div>
  )
}

/**
 * 영수증 원본. 사진은 여러 쪽을 이어서 보이고 확대하거나 끌어서 옮긴다. PDF는 브라우저의 보기를 쓴다.
 * `focus`를 주면 확대하고 그 위치로 스크롤한다.
 */
export function OriginalViewer({
  pages,
  focus = null,
  onExpired,
  className = '',
}: {
  pages: readonly OriginalPage[]
  focus?: LineFocus | null
  /** 서명 주소의 기한이 지났을 때 새 주소를 받는다 */
  onExpired?: () => Promise<unknown>
  className?: string
}) {
  const { t } = useTranslation()
  const scroller = useRef<HTMLDivElement>(null)
  const drag = useRef<{ x: number; y: number; left: number; top: number } | null>(null)
  const [zoom, setZoom] = useState(0)
  const [loaded, setLoaded] = useState(0)
  /** 새 주소를 받은 횟수. 주소가 같아도 다시 받도록 그림의 key에 넣는다 */
  const [attempt, setAttempt] = useState(0)
  const [notImage, setNotImage] = useState(false)
  const renewing = useRef(false)
  const renewedAt = useRef(0)
  const [seen, setSeen] = useState(focus?.token)
  if (focus?.token !== seen) {
    setSeen(focus?.token)
    if (focus && zoom < LINE_ZOOM) setZoom(LINE_ZOOM)
  }

  const ratio = focus?.ratio
  const token = focus?.token
  useLayoutEffect(() => {
    const el = scroller.current
    if (!el || ratio === undefined) return
    el.scrollTop = scrollTopFor(ratio, el.scrollHeight, el.clientHeight)
    // 배율을 바꾼 직후와 그림을 받은 뒤에는 높이가 달라져 다시 맞춘다
  }, [ratio, token, zoom, loaded])

  if (pages.length === 0)
    return (
      <div className={`flex items-center justify-center p-6 text-body text-muted ${className}`}>
        {t('receipt.original.none')}
      </div>
    )

  if (notImage || pages.some(isPdfPage))
    return (
      <div className={`flex flex-col ${className}`} data-testid="original-viewer">
        {pages.map((p, i) => (
          <PdfPage key={p.page} page={p} index={i} />
        ))}
      </div>
    )

  /** 한 번은 새 주소를 받는다. 새 주소도 한 장도 열리지 않으면 형식을 모르는 PDF로 보고 연다 */
  const onImageError = async () => {
    if (renewing.current) return
    if (Date.now() - renewedAt.current < RENEW_GAP_MS) {
      if (loaded === 0) setNotImage(true)
      return
    }
    renewing.current = true
    renewedAt.current = Date.now()
    try {
      await onExpired?.()
    } finally {
      renewing.current = false
      setAttempt((n) => n + 1)
    }
  }

  const onPointerDown = (e: PointerEvent<HTMLDivElement>) => {
    // 손가락은 브라우저의 스크롤을 그대로 쓴다
    if (e.pointerType !== 'mouse' || e.button !== 0) return
    const el = e.currentTarget
    drag.current = { x: e.clientX, y: e.clientY, left: el.scrollLeft, top: el.scrollTop }
    el.setPointerCapture?.(e.pointerId)
  }
  const onPointerMove = (e: PointerEvent<HTMLDivElement>) => {
    const from = drag.current
    if (!from) return
    e.currentTarget.scrollLeft = from.left - (e.clientX - from.x)
    e.currentTarget.scrollTop = from.top - (e.clientY - from.y)
  }
  const endDrag = () => {
    drag.current = null
  }

  return (
    <div className={`flex flex-col ${className}`} data-testid="original-viewer">
      <div className="flex shrink-0 items-center gap-1 border-b border-line px-2">
        <Button
          variant="ghost"
          size="sm"
          className="w-12"
          disabled={zoom === 0}
          onClick={() => setZoom((z) => z - 1)}
          aria-label={t('receipt.original.zoomOut')}
        >
          <Icon name="minus" size={20} />
        </Button>
        <span className="w-14 text-center text-sub tabular-nums" aria-live="polite">
          {`${Math.round(ZOOMS[zoom] * 100)}%`}
        </span>
        <Button
          variant="ghost"
          size="sm"
          className="w-12"
          disabled={zoom === ZOOMS.length - 1}
          onClick={() => setZoom((z) => z + 1)}
          aria-label={t('receipt.original.zoomIn')}
        >
          <Icon name="plus" size={20} />
        </Button>
        {focus ? (
          <span className="min-w-0 truncate text-caption text-muted">
            {t('receipt.original.approx')}
          </span>
        ) : null}
      </div>
      <div
        ref={scroller}
        role="region"
        aria-label={t('receipt.original.title')}
        tabIndex={0}
        data-testid="original-scroll"
        onPointerDown={onPointerDown}
        onPointerMove={onPointerMove}
        onPointerUp={endDrag}
        onPointerCancel={endDrag}
        className="min-h-0 flex-1 cursor-grab overflow-auto bg-bg-weak p-4 active:cursor-grabbing"
      >
        <div
          className="relative mx-auto"
          style={{ width: `calc(min(100%, 480px) * ${ZOOMS[zoom]})` }}
        >
          {pages.map((p, i) => (
            <img
              key={`${attempt}-${p.page}`}
              src={p.url}
              alt={t('receipt.original.page', { page: i + 1 })}
              draggable={false}
              onLoad={() => setLoaded((n) => n + 1)}
              onError={() => void onImageError()}
              className="block w-full select-none"
            />
          ))}
          {focus ? (
            <div
              aria-hidden
              data-testid="original-band"
              className="motion-change pointer-events-none absolute inset-x-0 h-12 -translate-y-1/2 rounded-cell border-2 border-brand-text"
              style={{ top: `${focus.ratio * 100}%` }}
            />
          ) : null}
        </div>
      </div>
    </div>
  )
}

/** 좁은 화면에서 품목 아래에 보이는 원본 조각 */
export function OriginalCrop({
  page,
  ratio,
  className = 'h-28',
}: {
  page: OriginalPage | undefined
  /** 가운데에 둘 위치. 없으면 맨 위를 보인다 */
  ratio?: number
  className?: string
}) {
  const [broken, setBroken] = useState<string | null>(null)
  const pdf = !page || isPdfPage(page) || broken === page.url
  return (
    <div
      aria-hidden
      data-testid="original-crop"
      className={`relative overflow-hidden rounded-input border border-line bg-bg-weak ${className}`}
    >
      {pdf ? (
        <span className="flex h-full items-center justify-center text-icon-soft">
          <Icon name={page ? 'file-text' : 'receipt'} size={24} />
        </span>
      ) : (
        <img
          src={page.url}
          alt=""
          draggable={false}
          onError={() => setBroken(page.url)}
          className="absolute inset-x-0 w-full select-none"
          style={
            ratio === undefined
              ? { top: 0 }
              : { top: '50%', transform: `translateY(-${ratio * 100}%)` }
          }
        />
      )}
    </div>
  )
}
