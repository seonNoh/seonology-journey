import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from 'react'

type Kind = 'info' | 'ok' | 'error'
export interface ToastAction {
  label: string
  onAction: () => void
}
export interface ToastOptions {
  /** 되돌리기처럼 알림 안에서 바로 할 일. 한 번 누르면 알림이 닫힌다 */
  action?: ToastAction
  durationMs?: number
}
interface ToastItem {
  id: number
  kind: Kind
  text: string
  action?: ToastAction
}

interface ToastApi {
  notify: (text: string, kind?: Kind, options?: ToastOptions) => void
}

/** 되돌리기 버튼이 있는 알림이 떠 있는 시간. 지연 삭제의 대기 시간도 이 값을 쓴다 */
export const UNDO_MS = 5000

const Ctx = createContext<ToastApi>({ notify: () => {} })

const tone: Record<Kind, string> = {
  info: 'text-text',
  ok: 'text-success-text',
  error: 'text-error',
}

export function ToastProvider({ children }: { children: ReactNode }) {
  const [items, setItems] = useState<ToastItem[]>([])
  const seq = useRef(0)
  const timers = useRef(new Map<number, number>())

  const dismiss = useCallback((id: number) => {
    window.clearTimeout(timers.current.get(id))
    timers.current.delete(id)
    setItems((cur) => cur.filter((t) => t.id !== id))
  }, [])

  const notify = useCallback(
    (text: string, kind: Kind = 'info', { action, durationMs }: ToastOptions = {}) => {
      const id = ++seq.current
      setItems((cur) => [...cur.slice(-3), { id, kind, text, action }])
      const ms = durationMs ?? (action ? UNDO_MS : kind === 'error' ? 8000 : 4000)
      timers.current.set(
        id,
        window.setTimeout(() => dismiss(id), ms),
      )
    },
    [dismiss],
  )

  useEffect(() => {
    const pending = timers.current
    return () => pending.forEach((t) => window.clearTimeout(t))
  }, [])

  const api = useMemo(() => ({ notify }), [notify])
  return (
    <Ctx.Provider value={api}>
      {children}
      <div
        aria-live="polite"
        className="pointer-events-none fixed inset-x-4 bottom-[var(--float-bottom)] z-[10000] flex flex-col items-center gap-2"
      >
        {items.map((t) => (
          <div
            key={t.id}
            role={t.kind === 'error' ? 'alert' : 'status'}
            data-testid="toast"
            className={`elevation-float pointer-events-auto flex min-h-12 max-w-[560px] animate-rise items-center gap-2 rounded-button border border-line bg-bg-raised px-4 text-sub font-medium ${tone[t.kind]}`}
          >
            <span className="py-3">{t.text}</span>
            {t.action ? (
              <button
                type="button"
                data-testid="toast-action"
                onClick={() => {
                  dismiss(t.id)
                  t.action?.onAction()
                }}
                className="motion-press -mr-2 min-h-12 shrink-0 rounded-input px-3 font-semibold text-brand-text hover:bg-bg-weak"
              >
                {t.action.label}
              </button>
            ) : null}
          </div>
        ))}
      </div>
    </Ctx.Provider>
  )
}

export function useToast(): ToastApi {
  return useContext(Ctx)
}
