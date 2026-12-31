import type { ReactNode } from 'react'

/**
 * 두 칸 배치: 640px 이상은 왼쪽 360~420과 나머지 오른쪽, 좁으면 한 칸.
 * 좁은 화면에서 가려진 칸도 그대로 두어, 접거나 펼쳐도 고른 항목과 입력 중인 내용이 남는다.
 */
export function TwoPane({
  left,
  right,
  narrow = 'left',
  className = '',
}: {
  left: ReactNode
  right: ReactNode
  /** 한 칸일 때 보일 쪽. 항목을 고르면 right로 바꾼다 */
  narrow?: 'left' | 'right'
  className?: string
}) {
  return (
    <div
      data-testid="two-pane"
      className={`sm:grid sm:grid-cols-[minmax(360px,420px)_minmax(0,1fr)] ${className}`}
    >
      <div className={`min-w-0 ${narrow === 'left' ? '' : 'max-sm:hidden'}`}>{left}</div>
      <div
        className={`min-w-0 sm:border-l sm:border-line ${narrow === 'right' ? '' : 'max-sm:hidden'}`}
      >
        {right}
      </div>
    </div>
  )
}
