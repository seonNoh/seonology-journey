import { Route, Routes, useMatch } from 'react-router'
import { lazyPage } from './lazyPage'

const PlacesPage = lazyPage(() => import('@/pages/PlacesPage').then((m) => m.PlacesPage))
const PlaceDetailPage = lazyPage(() =>
  import('@/pages/PlaceDetailPage').then((m) => m.PlaceDetailPage),
)
const VisitedMapPage = lazyPage(() =>
  import('@/pages/VisitedMapPage').then((m) => m.VisitedMapPage),
)
const TimelineImportPage = lazyPage(() =>
  import('@/pages/TimelineImportPage').then((m) => m.TimelineImportPage),
)
const DiscoverPage = lazyPage(() => import('@/pages/DiscoverPage').then((m) => m.DiscoverPage))
const NotFoundPage = lazyPage(() => import('@/pages/NotFoundPage').then((m) => m.NotFoundPage))

/** `/places/*`와 `/discover/*`의 하위 주소. 테두리(PageFrame)는 routes.tsx가 씌운다 */
export function PlaceRoutes() {
  const discover = useMatch('/discover/*')
  // 하위 Routes의 경로는 바깥 경로를 뺀 상대 주소이므로 두 주소를 나눠 적는다
  return discover ? (
    <Routes>
      <Route index element={<DiscoverPage />} />
      <Route path="*" element={<NotFoundPage />} />
    </Routes>
  ) : (
    <Routes>
      <Route index element={<PlacesPage />} />
      <Route path="map" element={<VisitedMapPage />} />
      <Route path="import" element={<TimelineImportPage />} />
      <Route path=":placeId" element={<PlaceDetailPage />} />
      <Route path="*" element={<NotFoundPage />} />
    </Routes>
  )
}
