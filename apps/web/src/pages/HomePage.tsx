import { Navigate, useSearchParams } from 'react-router'
import { TodayPage } from './TodayPage'

/** `/`. 지난 여행을 열던 옛 주소 `/?tab=archive`는 여행 목록으로 옮긴다 */
export function HomePage() {
  const [sp] = useSearchParams()
  if (sp.get('tab') === 'archive') return <Navigate to="/trips?tab=archive" replace />
  return <TodayPage />
}
