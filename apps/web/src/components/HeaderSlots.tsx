import { createContext, useCallback, useContext, useMemo, useState, type ReactNode } from 'react'
import { createPortal } from 'react-dom'

type Slot = 'title' | 'center' | 'right'
type Els = Partial<Record<Slot, HTMLElement | null>>

interface Value {
  els: Els
  register: (slot: Slot, el: HTMLElement | null) => void
}

const Ctx = createContext<Value>({ els: {}, register: () => {} })

export function HeaderSlotsProvider({ children }: { children: ReactNode }) {
  const [els, setEls] = useState<Els>({})
  const register = useCallback(
    (slot: Slot, el: HTMLElement | null) =>
      setEls((cur) => (cur[slot] === el ? cur : { ...cur, [slot]: el })),
    [],
  )
  const value = useMemo(() => ({ els, register }), [els, register])
  return <Ctx.Provider value={value}>{children}</Ctx.Provider>
}

export function SlotOutlet({ slot, className }: { slot: Slot; className?: string }) {
  const { register } = useContext(Ctx)
  // ref 함수가 렌더마다 바뀌면 React가 null → 요소로 다시 불러 상태가 계속 바뀐다. 안정된 함수를 쓴다.
  const ref = useCallback((el: HTMLDivElement | null) => register(slot, el), [register, slot])
  return <div ref={ref} className={className} />
}

/** 페이지가 상단 바의 지정 칸에 내용을 넣는다 */
export function HeaderPortal({ slot, children }: { slot: Slot; children: ReactNode }) {
  const { els } = useContext(Ctx)
  const el = els[slot]
  return el ? createPortal(children, el) : null
}
