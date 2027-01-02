import { Route, Routes, useLocation } from 'react-router'
import { lazyPage } from './lazyPage'

const GalleryPage = lazyPage(() => import('@/pages/GalleryPage').then((m) => m.GalleryPage))
const CleanupPage = lazyPage(() => import('@/pages/CleanupPage').then((m) => m.CleanupPage))
const MediaPage = lazyPage(() => import('@/pages/MediaPage').then((m) => m.MediaPage))
const AlbumsPage = lazyPage(() => import('@/pages/AlbumsPage').then((m) => m.AlbumsPage))
const AlbumPage = lazyPage(() => import('@/pages/AlbumPage').then((m) => m.AlbumPage))
const NotFoundPage = lazyPage(() => import('@/pages/NotFoundPage').then((m) => m.NotFoundPage))

/**
 * `/gallery/*`, `/trips/:tripId/gallery/*`, `/media/*`, `/albums/*`의 하위 주소. 테두리(PageFrame)는 routes.tsx가 씌운다.
 * 하위 Routes의 경로는 바깥 경로를 뺀 상대 주소이므로 주소마다 나눠 적는다.
 */
export function MediaRoutes() {
  const root = useLocation().pathname.split('/')[1]
  if (root === 'media')
    return (
      <Routes>
        <Route path=":mediaId" element={<MediaPage />} />
        <Route path="*" element={<NotFoundPage />} />
      </Routes>
    )
  if (root === 'albums')
    return (
      <Routes>
        <Route index element={<AlbumsPage />} />
        <Route path=":albumId" element={<AlbumPage />} />
        <Route path="*" element={<NotFoundPage />} />
      </Routes>
    )
  return (
    <Routes>
      <Route index element={<GalleryPage />} />
      <Route path="cleanup" element={<CleanupPage />} />
      <Route path="*" element={<NotFoundPage />} />
    </Routes>
  )
}
