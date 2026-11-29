import {
  createContext,
  useCallback,
  useContext,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from 'react'

type Kind = 'info' | 'ok' | 'error'
interface ToastItem {
  id: number
  kind: Kind
  text: string
}

interface ToastApi {
  notify: (text: string, kind?: Kind) => void
}

const Ctx = createContext<ToastApi>({ notify: () => {} })

export function ToastProvider({ children }: { children: ReactNode }) {
  const [items, setItems] = useState<ToastItem[]>([])
  const seq = useRef(0)
  const notify = useCallback((text: string, kind: Kind = 'info') => {
    const id = ++seq.current
    setItems((cur) => [...cur.slice(-3), { id, kind, text }])
    window.setTimeout(
      () => setItems((cur) => cur.filter((t) => t.id !== id)),
      kind === 'error' ? 8000 : 4000,
    )
  }, [])
  const api = useMemo(() => ({ notify }), [notify])
  const tone: Record<Kind, string> = {
    info: 'border-line-soft bg-white text-gray-100',
    ok: 'border-ok bg-ok-tint text-ok',
    error: 'border-danger bg-white text-danger',
  }
  return (
    <Ctx.Provider value={api}>
      {children}
      <div
        aria-live="polite"
        className="pointer-events-none fixed inset-x-4 z-[10000] flex flex-col items-center gap-2 bottom-[calc(72px+env(safe-area-inset-bottom))] lg:bottom-6"
      >
        {items.map((t) => (
          <div
            key={t.id}
            role={t.kind === 'error' ? 'alert' : 'status'}
            data-testid="toast"
            className={`pointer-events-auto max-w-[560px] rounded-card border px-4 py-3 text-sub font-medium ${tone[t.kind]}`}
          >
            {t.text}
          </div>
        ))}
      </div>
    </Ctx.Provider>
  )
}

export function useToast(): ToastApi {
  return useContext(Ctx)
}
