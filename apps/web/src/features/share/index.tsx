import { lazy, Suspense, useState } from 'react'
import type { ShareSheetProps } from './types'

export type { ShareSheetProps, ShareTarget } from './types'

const Lazy = lazy(() => import('./ShareSheet'))

/** 공유 시트. 처음 열 때 받고, 닫을 때 방문 기록과 초점을 되돌리도록 그 뒤로는 계속 둔다 */
export function ShareSheet(props: ShareSheetProps) {
  const [used, setUsed] = useState(props.open)
  if (props.open && !used) setUsed(true)
  return used ? (
    <Suspense fallback={null}>
      <Lazy {...props} />
    </Suspense>
  ) : null
}
