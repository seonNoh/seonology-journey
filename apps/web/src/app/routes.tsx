import type { ComponentType } from 'react'
import { useTranslation } from 'react-i18next'
import { Route, Routes } from 'react-router'
import { AppShell } from '@/components/AppShell'
import type { NavFeature } from '@/components/nav'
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
const GuidePage = lazyPage(() => import('@/pages/GuidePage').then((m) => m.GuidePage))
const CalendarPage = lazyPage(() => import('@/pages/CalendarPage').then((m) => m.CalendarPage))
const SettingsPage = lazyPage(() => import('@/pages/SettingsPage').then((m) => m.SettingsPage))
const CalendarCallbackPage = lazyPage(() =>
  import('@/pages/CalendarCallbackPage').then((m) => m.CalendarCallbackPage),
)
const LedgerPage = lazyPage(() => import('@/pages/LedgerPage').then((m) => m.LedgerPage))
const LedgerNewPage = lazyPage(() => import('@/pages/LedgerNewPage').then((m) => m.LedgerNewPage))
const TransactionDetailPage = lazyPage(() =>
  import('@/pages/TransactionDetailPage').then((m) => m.TransactionDetailPage),
)
const LedgerBudgetsPage = lazyPage(() =>
  import('@/pages/LedgerBudgetsPage').then((m) => m.LedgerBudgetsPage),
)
const LedgerSettlementPage = lazyPage(() =>
  import('@/pages/LedgerSettlementPage').then((m) => m.LedgerSettlementPage),
)
const LedgerSettingsPage = lazyPage(() =>
  import('@/pages/LedgerSettingsPage').then((m) => m.LedgerSettingsPage),
)
const LedgerPricesPage = lazyPage(() =>
  import('@/pages/LedgerPricesPage').then((m) => m.LedgerPricesPage),
)
const ReviewPage = lazyPage(() => import('@/pages/ReviewPage').then((m) => m.ReviewPage))
const ReceiptPage = lazyPage(() => import('@/pages/ReceiptPage').then((m) => m.ReceiptPage))
// 사진, 한 장 보기, 앨범, 정리할 사진의 화면도 장소처럼 주소까지 한 파일로 묶는다
const MediaRoutes = lazyPage(() => import('./MediaRoutes').then((m) => m.MediaRoutes))
// 장소와 추천의 화면 다섯 개는 주소까지 한 파일로 묶어 첫 화면의 크기를 줄인다
const PlaceRoutes = lazyPage(() => import('./PlaceRoutes').then((m) => m.PlaceRoutes))
const LoginPage = lazyPage(() => import('@/pages/LoginPage').then((m) => m.LoginPage))
const NotFoundPage = lazyPage(() => import('@/pages/NotFoundPage').then((m) => m.NotFoundPage))

const page = (Page: ComponentType) => (
  <PageFrame>
    <Page />
  </PageFrame>
)

/** 이번 단계까지 켠 메뉴. 가계 현황은 6단계에서 켠다 */
const FEATURES: readonly NavFeature[] = ['places', 'ledger']

function Shell() {
  const { t } = useTranslation()
  return <AppShell skipLabel={t('nav.skip')} features={FEATURES} />
}

/** 뒤 단계의 주소(/household, /search 등)는 그 단계에서 넣는다. 그때까지는 없는 주소로 처리한다 */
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
            <Route path="gallery/*" element={page(MediaRoutes)} />
            <Route path="guide" element={page(GuidePage)} />
          </Route>
          <Route path="calendar" element={page(CalendarPage)} />
          <Route path="gallery/*" element={page(MediaRoutes)} />
          <Route path="media/*" element={page(MediaRoutes)} />
          <Route path="albums/*" element={page(MediaRoutes)} />
          <Route path="ledger" element={page(LedgerPage)} />
          <Route path="ledger/new" element={page(LedgerNewPage)} />
          <Route path="ledger/budgets" element={page(LedgerBudgetsPage)} />
          <Route path="ledger/settlement" element={page(LedgerSettlementPage)} />
          <Route path="ledger/settings" element={page(LedgerSettingsPage)} />
          <Route path="ledger/prices" element={page(LedgerPricesPage)} />
          {/* 6단계의 주소. 적어 두지 않으면 거래 ID로 읽는다 */}
          <Route path="ledger/recurring" element={page(NotFoundPage)} />
          <Route path="ledger/import" element={page(NotFoundPage)} />
          <Route path="ledger/:id" element={page(TransactionDetailPage)} />
          <Route path="review" element={page(ReviewPage)} />
          <Route path="receipts/:receiptId" element={page(ReceiptPage)} />
          <Route path="places/*" element={page(PlaceRoutes)} />
          <Route path="discover/*" element={page(PlaceRoutes)} />
          <Route path="settings" element={page(SettingsPage)} />
          <Route path="settings/calendar/callback" element={page(CalendarCallbackPage)} />
          <Route path="*" element={page(NotFoundPage)} />
        </Route>
      </Route>
    </Routes>
  )
}
