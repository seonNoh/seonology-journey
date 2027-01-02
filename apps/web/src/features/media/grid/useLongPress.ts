import { useEffect, useRef, type MouseEvent, type PointerEvent } from 'react'

const HOLD_MS = 500
/** 이보다 많이 움직이면 길게 누르기가 아니라 스크롤이다 */
const MOVE_PX = 10

const mediaIdOf = (target: EventTarget) =>
  (target as Element).closest?.('[data-media-id]')?.getAttribute('data-media-id') ?? undefined

/** 사진을 길게 누르면 그 사진의 번호로 부른다. 사진마다 달지 않고 격자에 한 번 단다 */
export function useLongPress(onLongPress: ((mediaId: string) => void) | undefined) {
  const timer = useRef<number | undefined>(undefined)
  const start = useRef({ x: 0, y: 0 })
  const fired = useRef(false)
  const cancel = () => window.clearTimeout(timer.current)
  useEffect(() => () => window.clearTimeout(timer.current), [])
  if (!onLongPress) return {}
  return {
    onPointerDown: (e: PointerEvent) => {
      cancel()
      fired.current = false
      const id = mediaIdOf(e.target)
      if (!id || e.button !== 0) return
      start.current = { x: e.clientX, y: e.clientY }
      timer.current = window.setTimeout(() => {
        fired.current = true
        onLongPress(id)
      }, HOLD_MS)
    },
    onPointerMove: (e: PointerEvent) => {
      if (Math.hypot(e.clientX - start.current.x, e.clientY - start.current.y) > MOVE_PX) cancel()
    },
    onPointerUp: cancel,
    onPointerCancel: cancel,
    onPointerLeave: cancel,
    // 손을 뗄 때 오는 누르기로 사진이 열리거나 선택이 풀리지 않게 한다
    onClickCapture: (e: MouseEvent) => {
      if (!fired.current) return
      fired.current = false
      e.preventDefault()
      e.stopPropagation()
    },
    // 휴대폰의 이미지 메뉴가 선택을 가로막지 않게 한다. 마우스 오른쪽 버튼의 메뉴는 그대로 둔다
    onContextMenu: (e: MouseEvent) => {
      if ((e.nativeEvent as globalThis.PointerEvent).pointerType === 'touch' || fired.current)
        e.preventDefault()
    },
  }
}
