import { useState } from 'react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter, Outlet, useLocation, useNavigate, type NavigateFunction } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

const stub = vi.hoisted(() => (name: string) => () => <p data-testid="page">{name}</p>)
const layout = vi.hoisted(() => ({ mounts: 0 }))
const shell = vi.hoisted(() => ({ features: undefined as readonly string[] | undefined }))
vi.mock('./RequireAuth', () => ({ RequireAuth: () => <Outlet /> }))
vi.mock('@/components/AppShell', () => ({
  AppShell: ({ skipLabel, features }: { skipLabel?: string; features?: readonly string[] }) => {
    shell.features = features
    return (
      <>
        <a href="#main-content">{skipLabel}</a>
        <Outlet />
      </>
    )
  },
}))
vi.mock('./TripLayout', () => ({
  TripLayout: () => {
    useState(() => layout.mounts++)
    return <Outlet />
  },
}))
vi.mock('@/pages/TodayPage', () => ({ TodayPage: stub('today') }))
vi.mock('@/pages/TripsPage', () => ({ TripsPage: stub('trips') }))
vi.mock('@/pages/PlanPage', () => ({ PlanPage: stub('plan') }))
vi.mock('@/pages/TripLedgerPage', () => ({ TripLedgerPage: stub('trip-ledger') }))
vi.mock('@/pages/TripChecklistPage', () => ({ TripChecklistPage: stub('trip-checklist') }))
vi.mock('@/pages/GalleryPage', () => ({ GalleryPage: stub('gallery') }))
vi.mock('@/pages/CleanupPage', () => ({ CleanupPage: stub('cleanup') }))
vi.mock('@/pages/MediaPage', () => ({ MediaPage: stub('media') }))
vi.mock('@/pages/AlbumsPage', () => ({ AlbumsPage: stub('albums') }))
vi.mock('@/pages/AlbumPage', () => ({ AlbumPage: stub('album') }))
vi.mock('@/pages/GuidePage', () => ({
  GuidePage: () => {
    throw new Error('chunk')
  },
}))
vi.mock('@/pages/CalendarPage', () => ({ CalendarPage: stub('calendar') }))
vi.mock('@/pages/SettingsPage', () => ({ SettingsPage: stub('settings') }))
vi.mock('@/pages/CalendarCallbackPage', () => ({ CalendarCallbackPage: stub('callback') }))
vi.mock('@/pages/LedgerPage', () => ({ LedgerPage: stub('ledger') }))
vi.mock('@/pages/LedgerNewPage', () => ({ LedgerNewPage: stub('ledger-new') }))
vi.mock('@/pages/TransactionDetailPage', () => ({
  TransactionDetailPage: stub('transaction-detail'),
}))
vi.mock('@/pages/LedgerBudgetsPage', () => ({ LedgerBudgetsPage: stub('ledger-budgets') }))
vi.mock('@/pages/LedgerSettlementPage', () => ({ LedgerSettlementPage: stub('ledger-settlement') }))
vi.mock('@/pages/LedgerSettingsPage', () => ({ LedgerSettingsPage: stub('ledger-settings') }))
vi.mock('@/pages/LedgerPricesPage', () => ({ LedgerPricesPage: stub('ledger-prices') }))
vi.mock('@/pages/ReviewPage', () => ({ ReviewPage: stub('review') }))
vi.mock('@/pages/ReceiptPage', () => ({ ReceiptPage: stub('receipt') }))
vi.mock('@/pages/PlacesPage', () => ({ PlacesPage: stub('places') }))
vi.mock('@/pages/PlaceDetailPage', () => ({ PlaceDetailPage: stub('place-detail') }))
vi.mock('@/pages/VisitedMapPage', () => ({ VisitedMapPage: stub('visited-map') }))
vi.mock('@/pages/TimelineImportPage', () => ({ TimelineImportPage: stub('timeline-import') }))
vi.mock('@/pages/DiscoverPage', () => ({ DiscoverPage: stub('discover') }))
vi.mock('@/pages/LoginPage', () => ({ LoginPage: stub('login') }))
vi.mock('@/pages/ForbiddenPage', () => ({ ForbiddenPage: stub('forbidden') }))
vi.mock('@/pages/NotFoundPage', () => ({ NotFoundPage: stub('not-found') }))

import i18n from './i18n'
import { AppRoutes } from './routes'

let nav: NavigateFunction
function Where() {
  nav = useNavigate()
  const { pathname, search } = useLocation()
  return <p data-testid="where">{pathname + search}</p>
}
const open = (path: string) =>
  render(
    <QueryClientProvider client={new QueryClient()}>
      <MemoryRouter initialEntries={[path]}>
        <Where />
        <AppRoutes />
      </MemoryRouter>
    </QueryClientProvider>,
  )

beforeEach(async () => {
  await i18n.changeLanguage('ko')
  layout.mounts = 0
})
afterEach(() => vi.restoreAllMocks())

describe('웹 주소', () => {
  it.each([
    ['/', 'today'],
    ['/trips', 'trips'],
    ['/trips?tab=archive', 'trips'],
    ['/trips/t1?day=d&card=c&cat=dining&view=board', 'plan'],
    ['/trips/t1/ledger', 'trip-ledger'],
    ['/trips/t1/checklist', 'trip-checklist'],
    ['/trips/t1/gallery', 'gallery'],
    ['/trips/t1/gallery/cleanup', 'cleanup'],
    ['/calendar?month=2026-12', 'calendar'],
    ['/gallery?type=video&q=a', 'gallery'],
    ['/gallery/cleanup', 'cleanup'],
    ['/media/m1', 'media'],
    ['/albums', 'albums'],
    ['/albums/a1', 'album'],
    ['/settings?trip=t1#sec-jobs', 'settings'],
    ['/settings/calendar/callback?code=a&state=b', 'callback'],
    ['/ledger?month=2027-01&category=c&trip=t&payer=seon', 'ledger'],
    ['/ledger/new', 'ledger-new'],
    ['/ledger/01900000-0000-7000-8000-000000000001', 'transaction-detail'],
    ['/ledger/budgets', 'ledger-budgets'],
    ['/ledger/settlement', 'ledger-settlement'],
    ['/ledger/settings?tab=rules', 'ledger-settings'],
    ['/ledger/prices?q=a', 'ledger-prices'],
    ['/review?scan=s1', 'review'],
    ['/receipts/r1', 'receipt'],
    ['/places?status=wished&category=cafe', 'places'],
    ['/places/01900000-0000-7000-8000-000000000001', 'place-detail'],
    ['/places/map?country=JP&pref=01', 'visited-map'],
    ['/places/import', 'timeline-import'],
    ['/discover?kind=nearby', 'discover'],
    ['/login', 'login'],
    ['/forbidden', 'forbidden'],
  ])('%s', async (path, page) => {
    open(path)
    expect((await screen.findByTestId('page')).textContent).toBe(page)
  })

  it.each([
    '/ledger/recurring',
    '/ledger/import',
    '/receipts',
    '/household',
    '/places/p1/edit',
    '/discover/nearby',
    '/search?q=a',
    '/recaps/2026',
    '/gallery/shares',
    '/media',
    '/media/m1/edit',
    '/albums/a1/edit',
    '/s/token',
    '/trips/t1/recap',
  ])('뒤 단계의 주소 %s는 없는 주소이다', async (path) => {
    open(path)
    expect(await screen.findByTestId('page')).toHaveTextContent('not-found')
  })

  it('옛 주소 /?tab=archive는 여행 목록으로 옮긴다', async () => {
    open('/?tab=archive')
    expect(await screen.findByText('trips')).toBeInTheDocument()
    expect(screen.getByTestId('where')).toHaveTextContent('/trips?tab=archive')
  })

  it('장소와 가계부 메뉴를 켠다', async () => {
    open('/')
    await screen.findByTestId('page')
    expect(shell.features).toEqual(['places', 'ledger'])
  })

  it('건너뛰기 링크의 문구를 언어에 맞춰 넘긴다', async () => {
    await i18n.changeLanguage('ja')
    open('/')
    expect(screen.getByRole('link', { name: '本文へスキップ' })).toBeInTheDocument()
  })

  it('여행 안에서 메뉴를 옮겨도 여행 틀(실시간 연결)을 다시 만들지 않는다', async () => {
    open('/trips/t1')
    await screen.findByText('plan')
    const before = layout.mounts
    await act(async () => nav('/trips/t1/ledger'))
    expect(await screen.findByText('trip-ledger')).toBeInTheDocument()
    expect(layout.mounts).toBe(before)
  })

  it('한 화면이 실패하면 안내를 보이고, 다른 주소로 가면 다시 그린다', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => {})
    open('/trips/t1/guide')
    expect(await screen.findByTestId('page-failed')).toHaveTextContent('화면을 불러오지 못했습니다')
    await act(async () => nav('/trips/t1/ledger'))
    await waitFor(() => expect(screen.getByTestId('page')).toHaveTextContent('trip-ledger'))
  })
})
