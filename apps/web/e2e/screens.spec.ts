import { expect, test, type Page } from '@playwright/test'
import {
  editCard,
  expectContractClean,
  login,
  mockIds,
  mockStats,
  ongoingTripId,
  openTrips,
  resetMock,
  shot,
} from './helpers'

/** 설계서 8.3의 모든 화면을 시드 데이터로 열어 스크린숏을 남긴다. 데스크톱 1440x900, 모바일 390x844, 펼친 접는 폰 840x900 */
test.beforeEach(async ({ page, request }) => {
  await resetMock(request)
  await login(page, 'x509')
})

const vis = (page: Page, id: string) => page.locator(`[data-testid="${id}"]:visible`)

test('오늘: 다음 일정, 다가오는 여행, 남은 날과 4단계 메뉴만 보인다', async ({
  page,
  request,
}, info) => {
  await expect(page.getByTestId('next-card')).toBeVisible()
  await expect(page.getByTestId('upcoming-trip').first()).toContainText(/출발까지 \d+일/)
  await expect(page.getByRole('navigation', { name: '주 메뉴' }).getByRole('link')).toHaveText(
    info.project.name === 'fold'
      ? ['', '', '', '', '', '']
      : ['오늘', '여행', '사진', '장소', '가계부', '설정'],
  )
  await shot(page, info, 'today')
  await page.getByTestId('today-calendar').click()
  await expect(page.getByTestId('calendar-page')).toBeVisible()
  await expect(page.getByTestId('calendar-trip').first()).toBeVisible()
  await shot(page, info, 'calendar')
  await expectContractClean(request)
})

for (const lang of ['ko', 'ja'] as const)
  test(`아래 메뉴 6개는 320px와 390px에서 넘치거나 줄지 않는다(${lang})`, async ({
    page,
  }, info) => {
    test.skip(info.project.name !== 'mobile', '640px 미만에만 아래 메뉴가 있다')
    await page.evaluate((l) => localStorage.setItem('journey:lang', l), lang)
    for (const width of [390, 320]) {
      await page.setViewportSize({ width, height: 844 })
      await page.goto('/places')
      await expect(page.getByTestId('place-list')).toBeVisible()
      await expect(page.locator('html')).toHaveAttribute('lang', lang)
      const links = page.getByTestId('bottom-nav').getByRole('link')
      await expect(links).toHaveText(
        lang === 'ko'
          ? ['오늘', '여행', '사진', '장소', '가계부', '설정']
          : ['今日', '旅行', '写真', '場所', '家計簿', '設定'],
      )
      const size = await page.evaluate(() => {
        const nav = document.querySelector('[data-testid=bottom-nav]')!
        const box = nav.getBoundingClientRect()
        return {
          page: document.documentElement.scrollWidth - document.documentElement.clientWidth,
          outside: box.left < 0 || box.right > innerWidth,
          cut: [...nav.querySelectorAll('span')]
            .filter((e) => e.scrollWidth > e.clientWidth)
            .map((e) => e.textContent),
        }
      })
      expect(size, `${lang} ${width}px`).toEqual({ page: 0, outside: false, cut: [] })
      await shot(page, info, `nav-${lang}-${width}`)
    }
  })

test('여행 목록: 진행·예정 여정과 갤러리 아카이브, 달력 링크', async ({ page, request }, info) => {
  await openTrips(page)
  await expect(page.getByTestId('trips-calendar')).toHaveAttribute('href', '/calendar')
  await expect(page.getByTestId('trip-card')).toHaveCount(2)
  await shot(page, info, 'home-current')
  await vis(page, 'tab-archive').click()
  await expect(page.getByTestId('archive')).toBeVisible()
  await expect(page.getByTestId('archive').locator('img').first()).toBeVisible()
  await shot(page, info, 'home-archive')
  await vis(page, 'tab-current').click()
  await page.getByTestId('new-trip').click()
  await expect(page.getByTestId('trip-form')).toBeVisible()
  await shot(page, info, 'home-new-trip')
  await expectContractClean(request)
})

test('여정 플랜: 시간축·카테고리 보드·일자·후보', async ({ page, request }, info) => {
  const id = await ongoingTripId(request)
  await page.goto(`/trips/${id}`)
  await expect(page.getByTestId('card-tile').first()).toBeVisible()
  // 640px 이상은 일정 오른쪽에 지도를 둔다. 좁은 화면은 `주변 지도`에서 본다
  if (info.project.name !== 'mobile') await expect(page.getByTestId('map')).toBeVisible()
  await shot(page, info, 'plan-timeline')
  await page.getByTestId('view-board').click()
  await expect(page.getByTestId('board')).toBeVisible()
  await shot(page, info, 'plan-board')
  await page.getByTestId('view-timeline').click()
  await page.getByTestId('day-2').click()
  await expect(page.getByTestId('day-note')).toBeVisible()
  await shot(page, info, 'plan-day2')
  if (info.project.name !== 'desktop') {
    await page.getByTestId('trip-edit-mobile').click()
    await expect(page.getByTestId('trip-form')).toBeVisible()
    await page.getByRole('button', { name: '취소' }).click()
  }
  await page.getByTestId('cat-transit').click()
  await expect(
    page.locator('[data-testid="card-tile"][data-category="transit"]').first(),
  ).toBeVisible()
  await expect(page.getByTestId('odpt-notice').first()).toContainText('공공교통 오픈데이터센터')
  await expect(page.getByTestId('odpt-notice').first()).toContainText('보증하지 않습니다')
  await shot(page, info, 'plan-transit-odpt')
  await page.getByTestId('day-unassigned').click()
  await page.getByTestId('cat-all').click()
  await expect(page.getByTestId('card-tile')).toHaveCount(3)
  await shot(page, info, 'plan-unassigned')
  await expectContractClean(request)
})

test('카드 편집 시트와 추가 메뉴, 바우처 업로드', async ({ page, request }, info) => {
  const id = await ongoingTripId(request)
  await page.goto(`/trips/${id}`)
  await page.getByTestId('day-2').click()
  await editCard(page, '신주쿠 → 하코네유모토')
  if (info.project.name !== 'mobile') {
    // 목록에서 고른 카드의 핀으로 지도를 옮긴다
    const card = (await mockIds(request)).cards.find((c) => c.title === '신주쿠 → 하코네유모토')!
    await expect(page.getByTestId('map')).toHaveAttribute('data-focus-id', card.id)
  }
  await expect(page.getByTestId('f-title')).toHaveValue('신주쿠 → 하코네유모토')
  await expect(page.getByTestId('card-form').getByTestId('odpt-notice')).toBeVisible()
  await shot(page, info, 'card-sheet-edit')
  await page.getByRole('button', { name: '취소' }).click()
  await page.getByTestId('add-card').click()
  await expect(page.getByTestId('add-menu')).toBeVisible()
  await shot(page, info, 'add-menu')
  await page.getByTestId('add-voucher').click()
  await expect(page.getByTestId('voucher-section')).toBeVisible()
  await page.getByTestId('voucher-input').setInputFiles({
    name: 'voucher.png',
    mimeType: 'image/png',
    buffer: Buffer.from('mock voucher'),
  })
  await expect(page.getByTestId('f-title')).toHaveValue('노조미 15호 도쿄 → 신오사카')
  await expect(page.getByTestId('f-ref')).toHaveValue('EX-4471-20')
  await shot(page, info, 'card-sheet-voucher-filled')
  await expectContractClean(request)
})

test('교통 경로 검색과 교통 카드로 추가, 숙소·장소 검색', async ({ page, request }, info) => {
  const id = await ongoingTripId(request)
  await page.goto(`/trips/${id}`)
  // 항공편 교통 카드에는 Google 지도 길찾기를 붙이지 않는다.
  await expect(
    page
      .getByTestId('card-tile')
      .filter({ hasText: '인천 → 하네다' })
      .getByTestId('card-google-maps'),
  ).toHaveCount(0)
  await page.getByTestId('add-card').click()
  await page.getByTestId('add-transit-search').click()
  await expect(page.getByTestId('transit-sheet')).toBeVisible()
  await page.getByTestId('transit-origin').fill('신주쿠')
  await page.getByTestId('station-option').first().click()
  await page.getByTestId('transit-dest').fill('하코네')
  await page.getByTestId('station-option').first().click()
  // 일본 대중교통은 서버 검색 없이 Google 지도 길찾기로 연다.
  await expect(page.getByTestId('transit-run')).toHaveCount(0)
  await expect(page.getByTestId('transit-google-maps')).toHaveAttribute(
    'href',
    'https://www.google.com/maps/dir/?api=1&origin=35.6896%2C139.7006&destination=35.2326%2C139.1074&travelmode=transit',
  )
  await shot(page, info, 'transit-search-japan')

  await page.getByTestId('transit-country-KR').click()
  await expect(page.getByTestId('transit-google-maps')).toHaveCount(0)
  await page.getByTestId('transit-origin').fill('서울')
  await page.getByTestId('station-option').first().click()
  await page.getByTestId('transit-dest').fill('강남')
  await page.getByTestId('station-option').first().click()
  await page.getByTestId('transit-run').click()
  await expect(page.getByTestId('route-result')).toHaveCount(2)
  await shot(page, info, 'transit-search')
  const before = await page.getByTestId('card-tile').count()
  const links = await page.getByTestId('card-google-maps').count()
  await page.getByTestId('route-add').first().click()
  await expect(page.getByTestId('transit-sheet')).toBeHidden()
  await expect(page.getByTestId('card-tile')).toHaveCount(before + 1)
  await expect(page.getByTestId('card-google-maps')).toHaveCount(links + 1)

  await page.getByTestId('add-card').click()
  await page.getByTestId('add-lodging-search').click()
  await page.getByTestId('lodging-query').fill('하코네')
  await page.getByTestId('lodging-run').click()
  await expect(page.getByTestId('lodging-result')).toHaveCount(1)
  await shot(page, info, 'lodging-search')
  await page.getByTestId('lodging-add').click()
  await expect(page.getByTestId('lodging-sheet')).toBeHidden()

  await page.getByTestId('add-card').click()
  await page.getByTestId('add-visit_candidate').click()
  await page.getByTestId('place-query').fill('시부야')
  await page.getByTestId('place-run').click()
  await expect(page.getByTestId('place-result').first()).toBeVisible()
  await shot(page, info, 'place-search')
  await expectContractClean(request)
})

test('현장 가이드: 다음 출발 카운트다운, 주변 방문 예정, 현지어 주소, 위치 공유', async ({
  page,
  request,
}, info) => {
  const id = await ongoingTripId(request)
  await page.goto(`/trips/${id}`)
  if (info.project.name === 'mobile') {
    await page.getByTestId('trip-nav-guide').click()
    await expect(page).toHaveURL(/\/guide$/)
  }
  await expect(page.getByTestId('guide-countdown')).toHaveText(/^\d{1,2}:\d{2}(:\d{2})?$/)
  await expect(page.getByTestId('guide-nearby')).toBeVisible()
  await expect(page.getByTestId('guide-partner')).toBeVisible()
  await shot(page, info, 'guide')
  await page.getByTestId('guide-address').click()
  await expect(page.getByTestId('local-address')).toBeVisible()
  await expect(page.getByTestId('local-address')).toContainText('新宿グランベルホテル')
  await shot(page, info, 'guide-address')
  await page.getByRole('button', { name: '닫기' }).first().click()
  // 위치 공유를 켜면 `presence.location`이 서버로 간다
  await page.getByRole('switch', { name: /위치 공유/ }).click()
  await expect
    .poll(async () => (await mockStats(request)).ws.locationsReceived, { timeout: 10_000 })
    .toBeGreaterThan(0)
  await expectContractClean(request)
})

test('갤러리: 일자·장소·테마·베스트 축, 검색, 라이트박스', async ({ page, request }, info) => {
  const id = await ongoingTripId(request)
  await page.goto(`/trips/${id}/gallery`)
  await expect(page.getByTestId('photo-item').first()).toBeVisible()
  await expect(page.getByTestId('photo-group').first()).toBeVisible()
  await shot(page, info, 'gallery-day')
  await page.getByTestId('axis-place').click()
  await expect(page.getByTestId('map')).toBeVisible()
  await shot(page, info, 'gallery-place')
  await page.getByTestId('axis-theme').click()
  await page.getByTestId('theme-food').click()
  await expect(page.getByTestId('photo-item')).toHaveCount(2)
  await shot(page, info, 'gallery-theme')
  await page.getByTestId('axis-best').click()
  await shot(page, info, 'gallery-best')
  await page.getByTestId('axis-day').click()
  await page.getByTestId('gallery-search').fill('라멘')
  await page.getByTestId('gallery-search-run').click()
  await expect(page.getByTestId('photo-item')).toHaveCount(1)
  await shot(page, info, 'gallery-search')
  await page.getByTestId('photo-item').first().click()
  await expect(page.getByTestId('lightbox')).toBeVisible()
  await shot(page, info, 'lightbox')
  await page.getByTestId('lightbox-favorite').click()
  await page.keyboard.press('Escape')
  await expectContractClean(request)
})

test('설정: Google 캘린더 연결(콜백)·대상 선택·기본 알람, 지출, 체크리스트', async ({
  page,
  request,
}, info) => {
  const id = await ongoingTripId(request)
  // 인가 주소와 state는 서버(:authorize)가 만든다. Google 화면은 외부이므로 요청을 가로채 같은 state로 콜백에 돌려보낸다
  let authUrl: URL | null = null
  await page.route('https://accounts.google.com/**', async (route) => {
    authUrl = new URL(route.request().url())
    const back = new URL(authUrl.searchParams.get('redirect_uri')!)
    back.searchParams.set('code', 'mock-auth-code')
    back.searchParams.set('state', authUrl.searchParams.get('state')!)
    await route.fulfill({ status: 302, headers: { location: back.toString() } })
  })
  await page.goto(`/settings?trip=${id}`)
  await expect(page.getByTestId('calendar-connect')).toBeVisible()
  await shot(page, info, 'settings-top')
  await page.getByTestId('calendar-connect').click()
  await expect(page.getByTestId('calendar-target')).toBeVisible()
  expect(authUrl).not.toBeNull()
  const q = authUrl!.searchParams
  expect(q.get('client_id')).toBe('mock-google-client.apps.googleusercontent.com')
  expect(q.get('scope')!.split(' ').sort()).toEqual([
    'https://www.googleapis.com/auth/calendar.calendarlist.readonly',
    'https://www.googleapis.com/auth/calendar.events',
  ])
  expect(q.get('access_type')).toBe('offline')
  expect(q.get('redirect_uri')).toMatch(/\/settings\/calendar\/callback$/)
  const stats = await mockStats(request)
  // 웹은 받은 code·state를 그대로 넘긴다(state를 만들거나 redirectUri를 덧붙이지 않는다)
  expect(stats.api.calendarConnectBodies).toEqual([
    { code: 'mock-auth-code', state: q.get('state') },
  ])
  expect(q.get('state')).toMatch(/^[0-9a-f-]{36}\.[0-9a-f]{24}$/)

  await expect(page.getByTestId('calendar-retarget-note')).toContainText(
    '이전 캘린더에 만든 Journey 일정은 삭제',
  )
  await page.getByTestId('calendar-target').selectOption('travel')
  await expect(page.getByTestId('calendar-target')).toHaveValue('travel')
  await page
    .getByLabel('동기화', { exact: true })
    .first()
    .press('Space')
    .catch(() => undefined)
  await page.getByTestId('calendar-sync-now').click()
  await expect(page.getByTestId('toast').filter({ hasText: '동기화를 시작했습니다' })).toBeVisible()
  await page.getByTestId('alarm-defaults').scrollIntoViewIfNeeded()
  await page.locator('#alarm-transit').fill('90, 20')
  await page.getByTestId('alarm-save').click()
  await shot(page, info, 'settings-calendar')

  // 지출과 준비물은 여행 안의 화면이다. 설정에는 링크만 있다
  await page.getByTestId('settings-ledger').click()
  await expect(page).toHaveURL(new RegExp(`/trips/${id}/ledger$`))
  await expect(page.getByTestId('expense-totals')).toContainText('4,490')
  await expect(page.getByTestId('expense-totals')).toContainText('54,000')
  await page.getByTestId('expense-toggle').click()
  await page.getByTestId('ex-merchant').fill('라멘 이치란')
  await page.getByTestId('ex-amount').fill('1200')
  await page.getByTestId('ex-save').click()
  await expect(page.getByTestId('expense-totals')).toContainText('5,690')
  await shot(page, info, 'trip-ledger')

  await page.getByTestId('trip-nav-checklist').click()
  await expect(page).toHaveURL(new RegExp(`/trips/${id}/checklist$`))
  await page.getByTestId('check-input').fill('보조 배터리')
  await page.getByTestId('check-add').click()
  await expect(page.getByTestId('check-list')).toContainText('보조 배터리')
  await shot(page, info, 'trip-checklist')

  await page.goto(`/settings?trip=${id}`)
  await page.getByTestId('calendar-section').scrollIntoViewIfNeeded()
  await page.getByTestId('calendar-disconnect').click()
  await expect(page.getByTestId('calendar-disconnect-note')).toContainText('모두 삭제')
  await page.getByTestId('calendar-disconnect-confirm').click()
  await expect(page.getByTestId('calendar-connect')).toBeVisible()
  await expectContractClean(request)
})

test('언어 전환(일본어)과 없는 주소', async ({ page, request }, info) => {
  await page.goto('/settings')
  await page.getByTestId('lang-ja').click()
  await expect(page.getByRole('heading', { name: 'Google カレンダー' })).toBeVisible()
  await shot(page, info, 'settings-ja')
  await page.getByTestId('lang-ko').click()
  await page.goto('/no-such-page')
  await expect(page.getByRole('heading', { name: '페이지를 찾을 수 없습니다' })).toBeVisible()
  await shot(page, info, 'not-found')
  await expectContractClean(request)
})
