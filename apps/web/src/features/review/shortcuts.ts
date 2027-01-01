import { useEffect, useRef } from 'react'

export type Command =
  | 'next'
  | 'previous'
  | 'confirm'
  | 'total'
  | 'edit'
  | 'exclude'
  | 'later'
  | 'retry'
  | 'undo'
  | 'pick1'
  | 'pick2'
  | 'pick3'

/** 자판의 자리(`code`)로 읽는다. 한글이나 일본어 입력 상태에서도 같은 자리의 키가 동작한다 */
const CODES: Record<string, Command> = {
  KeyJ: 'next',
  ArrowDown: 'next',
  KeyK: 'previous',
  ArrowUp: 'previous',
  Enter: 'confirm',
  NumpadEnter: 'confirm',
  KeyC: 'confirm',
  KeyS: 'total',
  KeyE: 'edit',
  KeyX: 'exclude',
  Delete: 'exclude',
  KeyL: 'later',
  KeyR: 'retry',
  KeyZ: 'undo',
  Digit1: 'pick1',
  Digit2: 'pick2',
  Digit3: 'pick3',
}

/** 화면에 안내하는 순서 */
export const SHORTCUTS = [
  { keys: ['J', 'K'], name: 'move' },
  { keys: ['Enter', 'C'], name: 'confirm' },
  { keys: ['S'], name: 'total' },
  { keys: ['E'], name: 'edit' },
  { keys: ['X', 'Delete'], name: 'exclude' },
  { keys: ['L'], name: 'later' },
  { keys: ['R'], name: 'retry' },
  { keys: ['1', '2', '3'], name: 'pick' },
  { keys: ['Z'], name: 'undo' },
] as const

/** 입력 중이거나 창이 열려 있으면 null이다. 버튼과 링크의 Enter는 그 버튼이 처리한다 */
export function commandOf(e: KeyboardEvent): Command | null {
  if (e.ctrlKey || e.metaKey || e.altKey || e.shiftKey || e.defaultPrevented) return null
  const command = CODES[e.code]
  if (!command) return null
  // 누르고 있어서 다음 카드까지 확정하지 않게 한다. 이동은 이어서 할 수 있다
  if (e.repeat && command !== 'next' && command !== 'previous') return null
  const el = e.target instanceof Element ? e.target : null
  if (el?.closest('input,select,textarea,[contenteditable="true"]')) return null
  if (command === 'confirm' && e.code !== 'KeyC' && el?.closest('button,a[href]')) return null
  // 원본을 자판으로 스크롤하는 중
  if (e.code.startsWith('Arrow') && el?.closest('[role="region"][tabindex="0"]')) return null
  if (document.querySelector('[aria-modal="true"]') || el?.closest('[role="menu"]')) return null
  return command
}

export function useShortcuts(run: (command: Command) => void) {
  const latest = useRef(run)
  useEffect(() => {
    latest.current = run
  })
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      const command = commandOf(e)
      if (!command) return
      e.preventDefault()
      latest.current(command)
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [])
}
