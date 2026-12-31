import type { ComponentType } from 'react'
import { useTranslation } from 'react-i18next'
import { Route, Routes } from 'react-router'
import { AppShell } from '@/components/AppShell'
import { ForbiddenPage } from '@/pages/ForbiddenPage'
import { HomePage } from '@/pages/HomePage'
import { lazyPage } from './lazyPage'
import { PageFrame } from './PageFrame'
import { RequireAuth } from './RequireAuth'

// 첫 화면에는 오늘과 공통 부품만 넣고 나머지는 화면마다 나눠 받는다(문서 03 「웹 코드 구성」)
const TripLayout = lazyPage(() => import('./TripLayout').then((m) => m.TripLayout))
const TripsPage = lazyPage(() => import('@/pages/TripsPage').then((m) => m.TripsPage))
const PlanPage = lazyPage(() => import('@/pages/PlanPage').then((m) => m.PlanPage))
const TripLedgerPage = lazyPage(() =>
  import('@/pages/TripLedgerPage').then((m) => m.TripLedgerPage),
)
const TripChecklistPage = lazyPage(() =>
  import('@/pages/TripChecklistPage').then((m) => m.TripChecklistPage),
)
const GalleryPage = lazyPage(() => import('@/pages/GalleryPage').then((m) => m.GalleryPage))
const GuidePage = lazyPage(() => import('@/pages/GuidePage').then((m) => m.GuidePage))
const CalendarPage = lazyPage(() => import('@/pages/CalendarPage').then((m) => m.CalendarPage))
const SettingsPage = lazyPage(() => import('@/pages/SettingsPage').then((m) => m.SettingsPage))
const CalendarCallbackPage = lazyPage(() =>
  import('@/pages/CalendarCallbackPage').then((m) => m.CalendarCallbackPage),
)
const LoginPage = lazyPage(() => import('@/pages/LoginPage').then((m) => m.LoginPage))
const NotFoundPage = lazyPage(() => import('@/pages/NotFoundPage').then((m) => m.NotFoundPage))

const page = (Page: ComponentType) => (
  <PageFrame>
    <Page />
  </PageFrame>
)

function Shell() {
  const { t } = useTranslation()
  return <AppShell skipLabel={t('nav.skip')} />
}

/** 뒤 단계의 주소(/ledger, /places 등)는 그 단계에서 넣는다. 그때까지는 없는 주소로 처리한다 */
export function AppRoutes() {
  return (
    <Routes>
      <Route path="login" element={page(LoginPage)} />
      <Route path="forbidden" element={page(ForbiddenPage)} />
      <Route element={<RequireAuth />}>
        <Route element={<Shell />}>
          <Route index element={page(HomePage)} />
          <Route path="trips" element={page(TripsPage)} />
          <Route path="trips/:tripId" element={page(TripLayout)}>
            <Route index element={page(PlanPage)} />
            <Route path="ledger" element={page(TripLedgerPage)} />
            <Route path="checklist" element={page(TripChecklistPage)} />
            <Route path="gallery" element={page(GalleryPage)} />
            <Route path="guide" element={page(GuidePage)} />
          </Route>
          <Route path="calendar" element={page(CalendarPage)} />
          <Route path="gallery" element={page(GalleryPage)} />
          <Route path="settings" element={page(SettingsPage)} />
          <Route path="settings/calendar/callback" element={page(CalendarCallbackPage)} />
          <Route path="*" element={page(NotFoundPage)} />
        </Route>
      </Route>
    </Routes>
  )
}
