import { expect, test } from '@playwright/test'
import { stubPushSubscription } from './push-helpers'
import {
  APP,
  expectContractClean,
  login,
  MOCK,
  mockConfig,
  mockIds,
  mockStats,
  ongoingTripId,
  openTrips,
  resetMock,
  shot,
} from './helpers'

/**
 * W2: 확정된 서버 API에 맞춘 동작.
 * Google 캘린더(서버가 만든 state), 실패 작업 재시도, 하이라이트, Web Push, 위치 공유의 배터리,
 * WebSocket 4401 재연결, Refresh Token 회전, 새 여정의 기타 국가.
 */
test.beforeEach(async ({ request }) => {
  await resetMock(request)
})

const guideUrl = (id: string, project: string) =>
  project === 'mobile' ? `/trips/${id}/guide` : `/trips/${id}`

test('캘린더 콜백: 서버가 발급하지 않은 state는 연결되지 않고, 거부 응답은 안내한다', async ({
  page,
  request,
}) => {
  await login(page)
  await page.goto('/settings/calendar/callback?code=abc&state=forged-state')
  await expect(page.getByTestId('calendar-callback')).toContainText('입력값을 확인해 주세요')
  // 웹은 받은 값을 그대로 보낸다. 검증은 서버가 한다
  expect((await mockStats(request)).api.calendarConnectBodies).toEqual([
    { code: 'abc', state: 'forged-state' },
  ])
  await page.goto('/settings/calendar/callback?error=access_denied')
  await expect(page.getByTestId('calendar-callback')).toContainText(
    'Google에서 연결을 거부했습니다',
  )
  await page.goto('/settings')
  await expect(page.getByTestId('calendar-connect')).toBeVisible()
  await expectContractClean(request)
})

test('실패한 작업: 플랜 화면 안내, 설정의 원인 표시와 재시도', async ({ page, request }, info) => {
  await login(page)
  const id = await ongoingTripId(request)
  await page.goto(`/trips/${id}`)
  const banner = page.getByTestId('failed-jobs-banner')
  await expect(banner).toContainText('2건')
  await banner.click()
  await expect(page).toHaveURL(/\/settings\?trip=[0-9a-f-]+#sec-jobs$/)

  const jobs = page.getByTestId('failed-job')
  await expect(jobs).toHaveCount(2)
  await expect(jobs.nth(0)).toContainText('사진 AI 분석')
  await expect(jobs.nth(0)).toContainText('외부 서비스에 연결할 수 없었습니다.')
  await expect(jobs.nth(0)).toContainText('6회 시도')
  await expect(jobs.nth(1)).toContainText('캘린더 일정 동기화')
  await expect(jobs.nth(1)).toContainText('요청 한도를 넘었습니다')
  await page.getByTestId('failed-jobs-section').scrollIntoViewIfNeeded()
  await shot(page, info, 'failed-jobs')

  await jobs.nth(0).getByTestId('failed-job-retry').click()
  await expect(
    page.getByTestId('toast').filter({ hasText: '다시 시도를 접수했습니다.' }),
  ).toBeVisible()
  await expect(jobs).toHaveCount(1)
  await jobs.nth(0).getByTestId('failed-job-retry').click()
  await expect(page.getByTestId('failed-jobs-empty')).toBeVisible()
  const stats = await mockStats(request)
  expect(stats.retriedJobs).toHaveLength(2)

  await page.goto(`/trips/${id}`)
  await expect(page.getByTestId('day-all')).toBeVisible()
  await expect(page.getByTestId('failed-jobs-banner')).toHaveCount(0)
  await expectContractClean(request)
})

test('갤러리: 하이라이트는 서버가 정한 순서로 보이고, 없는 여정에서는 보이지 않는다', async ({
  page,
  request,
}, info) => {
  await login(page)
  const id = await ongoingTripId(request)
  const ids = await mockIds(request)
  await page.goto(`/trips/${id}/gallery?axis=best`)
  const hl = page.getByTestId('highlights')
  await expect(hl).toBeVisible()
  const alts = await hl
    .locator('img')
    .evaluateAll((imgs) => imgs.map((i) => (i as HTMLImageElement).alt))
  expect(alts).toEqual(ids.highlights[id])
  expect(alts).toHaveLength(3)
  await shot(page, info, 'gallery-highlights')
  await hl.getByTestId('photo-item').nth(1).click()
  await expect(page.getByTestId('lightbox')).toBeVisible()
  await expect(page.getByTestId('lightbox-image')).toHaveAttribute('alt', alts[1]!)
  await page.keyboard.press('Escape')
  // 베스트 컷 축에서만 보인다
  await page.getByTestId('axis-day').click()
  await expect(page.getByTestId('highlights')).toHaveCount(0)

  const planning = ids.trips.find((t) => t.status === 'planning')!
  await page.goto(`/trips/${planning.id}/gallery?axis=best`)
  await expect(page.getByText('사진이 없습니다')).toBeVisible()
  await expect(page.getByTestId('highlights')).toHaveCount(0)
  await expectContractClean(request)
})

test('Web Push: 권한은 버튼을 눌렀을 때만 묻고, 등록·접속 연결·로그아웃 삭제가 이어진다', async ({
  page,
  context,
  request,
}, info) => {
  await context.grantPermissions(['notifications'], { origin: APP })
  await stubPushSubscription(page)
  await login(page)
  const id = await ongoingTripId(request)

  // 화면을 둘러보는 동안에는 권한 요청·서비스 워커 등록·푸시 API 호출이 없다
  await page.goto(`/trips/${id}`)
  await expect(page.getByTestId('day-all')).toBeVisible()
  await page.goto('/settings')
  await expect(page.getByTestId('push-enable')).toBeVisible()
  expect(
    await page.evaluate(
      () => (window as never as { __permissionRequests: number }).__permissionRequests,
    ),
  ).toBe(0)
  expect(
    await page.evaluate(async () => (await navigator.serviceWorker.getRegistrations()).length),
  ).toBe(0)
  expect((await mockStats(request)).pushDevices).toHaveLength(0)
  await shot(page, info, 'settings-push-off')

  await page.getByTestId('push-enable').click()
  await expect(page.getByTestId('push-enabled')).toBeVisible()
  await shot(page, info, 'settings-push-on')
  expect(
    await page.evaluate(
      () => (window as never as { __permissionRequests: number }).__permissionRequests,
    ),
  ).toBe(1)

  // 서버에 등록된 값
  const stats = await mockStats(request)
  expect(stats.pushDevices).toHaveLength(1)
  const dev = stats.pushDevices[0] as {
    id: string
    provider: string
    endpoint: string
    p256dh: string
    auth: string
  }
  expect(dev.provider).toBe('web_push')
  expect(dev.endpoint).toMatch(/^https:\/\/push\.example\.test\/send\//)
  expect(dev.p256dh).toBeTruthy()
  expect(dev.auth).toBeTruthy()
  // 구독에 쓴 applicationServerKey는 서버가 알려준 VAPID 공개키(65바이트 P-256)와 같다
  const key = await page.evaluate(
    () => (window as never as { __subscribeKey: number[] }).__subscribeKey,
  )
  const vapid = Array.from(Buffer.from((await mockIds(request)).vapidPublicKey, 'base64url'))
  expect(key).toHaveLength(65)
  expect(key).toEqual(vapid)
  // 서비스 워커
  const sw = await page.evaluate(async () => {
    const reg = await navigator.serviceWorker.getRegistration('/sw.js')
    return reg?.scope ?? null
  })
  expect(sw).toBe(`${APP}/`)

  // WebSocket 접속에 기기 ID를 싣는다(서버가 접속 중인 기기에는 푸시를 보내지 않는다)
  await page.goto(`/trips/${id}`)
  await expect
    .poll(async () => (await mockStats(request)).ws.log.at(-1)?.deviceId ?? null)
    .toBe(dev.id)

  // 로그아웃: 서버 등록 삭제 + 구독 해제 + 로컬 기록 삭제
  await page.goto('/settings')
  await page.getByTestId('logout').click()
  await expect(page).toHaveURL(/\/login$/)
  const after = await mockStats(request)
  expect(after.pushDevices).toHaveLength(0)
  expect(await page.evaluate(() => localStorage.getItem('journey:push-device'))).toBeNull()
  expect(await page.evaluate(() => sessionStorage.getItem('__fake_push_sub'))).toBeNull()
  await expectContractClean(request)
})

test('Web Push: 알림 권한이 막혀 있으면 안내하고 등록하지 않는다', async ({ page, request }) => {
  await stubPushSubscription(page)
  await login(page)
  await page.goto('/settings')
  await page.getByTestId('push-enable').click()
  await expect(page.getByText('브라우저에서 알림이 차단되어 있습니다').first()).toBeVisible()
  expect((await mockStats(request)).pushDevices).toHaveLength(0)
})

test('위치 공유: 배터리 정보가 있으면 보내고, 없으면 보내지 않는다', async ({
  page,
  request,
}, info) => {
  await login(page)
  const id = await ongoingTripId(request)
  await page.goto(guideUrl(id, info.project.name))
  await expect(page.getByTestId('guide-partner')).toContainText('64%')
  await page.getByRole('switch', { name: /위치 공유/ }).click()
  await expect
    .poll(async () => (await mockStats(request)).ws.locations.length, { timeout: 10_000 })
    .toBeGreaterThan(0)
  const sent = (await mockStats(request)).ws.locations[0]!
  expect(typeof sent.battery_pct).toBe('number')
  expect(sent.battery_pct as number).toBeGreaterThanOrEqual(0)
  expect(sent.battery_pct as number).toBeLessThanOrEqual(100)
  await expectContractClean(request)
})

test('위치 공유: Battery API가 없는 브라우저는 battery_pct를 보내지 않는다', async ({
  page,
  request,
}, info) => {
  await page.addInitScript(() => {
    Object.defineProperty(navigator, 'getBattery', { value: undefined, configurable: true })
  })
  await login(page)
  const id = await ongoingTripId(request)
  await page.goto(guideUrl(id, info.project.name))
  await page.getByRole('switch', { name: /위치 공유/ }).click()
  await expect
    .poll(async () => (await mockStats(request)).ws.locations.length, { timeout: 10_000 })
    .toBeGreaterThan(0)
  const sent = (await mockStats(request)).ws.locations[0]!
  expect(Object.keys(sent)).not.toContain('battery_pct')
  expect(sent).toMatchObject({ accuracy_m: expect.any(Number), recorded_at: expect.any(String) })
  // 서버가 정의대로 받았다(값이 없어도 유효한 presence.location)
  await expectContractClean(request)
})

test('상대 배터리: 값이 없으면 표시하지 않고, 0%는 표시한다', async ({ page, request }, info) => {
  await mockConfig(request, { partnerBattery: null })
  await login(page)
  const id = await ongoingTripId(request)
  await page.goto(guideUrl(id, info.project.name))
  const partner = page.getByTestId('guide-partner')
  await expect(partner).toBeVisible()
  await expect(partner).toContainText('35.6905')
  await expect(partner).not.toContainText('%')
  await shot(page, info, 'guide-partner-no-battery')

  await mockConfig(request, { partnerBattery: 0 })
  await page.reload()
  await expect(page.getByTestId('guide-partner')).toContainText('0%')
  await expectContractClean(request)
})

test('WebSocket: 4401로 닫히면 토큰을 갱신하고 기다리지 않고 다시 연결하며, 다른 종료는 백오프한다', async ({
  page,
  request,
}) => {
  await login(page)
  const id = await ongoingTripId(request)
  await page.goto(`/trips/${id}`)
  // 화면을 처음 그리는 동안은 브라우저가 멈춰 재연결이 늦어진다. 다 그린 뒤에 끊어 재연결에 걸린 시간만 잰다
  await expect(page.getByTestId('card-tile').first()).toBeVisible()
  await expect(page.getByTestId('map').or(page.getByTestId('trip-nav-guide')).first()).toBeVisible()
  await page.waitForLoadState('networkidle')
  await expect.poll(async () => (await mockStats(request)).ws.log.length).toBe(1)
  const first = await mockStats(request)

  await request.post(`${MOCK}/__mock/ws-close`, { data: { code: 4401 } })
  await expect.poll(async () => (await mockStats(request)).ws.log.length).toBe(2)
  const second = await mockStats(request)
  const closed4401 = second.ws.closes.find((c) => c.code === 4401)!
  const gap = second.ws.log[1]!.at - closed4401.at
  expect(gap, '4401 뒤 재연결 지연(ms)').toBeLessThan(800)
  expect(second.ws.log[1]!.tokenId, '갱신한 새 토큰으로 접속').not.toBe(first.ws.log[0]!.tokenId)
  expect(second.oidc.grants.refresh_token).toBeGreaterThan(first.oidc.grants.refresh_token)
  expect(second.oidc.rejectedRefresh).toBe(0)

  // 다른 종료 코드: 지금의 지수 백오프(첫 재시도 1초)
  await new Promise((r) => setTimeout(r, 3500)) // 4401 연속 재연결 방지 간격(3초)이 지난 뒤
  await request.post(`${MOCK}/__mock/ws-close`, { data: { code: 1011 } })
  await expect.poll(async () => (await mockStats(request)).ws.log.length).toBe(3)
  const third = await mockStats(request)
  const closed1011 = third.ws.closes.find((c) => c.code === 1011)!
  expect(third.ws.log[2]!.at - closed1011.at, '1011 뒤 재연결 지연(ms)').toBeGreaterThanOrEqual(900)
  await expectContractClean(request)
})

test('Refresh Token 회전: 만료가 가까운 때 요청이 몰려도 갱신은 한 번만 나간다', async ({
  page,
  request,
}) => {
  await mockConfig(request, { accessTtlSec: 32 })
  await login(page, 'x509')
  await openTrips(page)
  await expect(page.getByTestId('trip-card').first()).toBeVisible()
  const base = (await mockStats(request)).oidc.grants.refresh_token
  await page.waitForTimeout(3000) // 유효 시간이 30초 아래로 내려간 뒤
  // 여정 화면은 여러 조회와 WebSocket 접속을 동시에 시작한다
  await page.getByTestId('trip-card').first().click()
  await expect(page.getByTestId('day-all')).toBeVisible()
  await expect(page.getByTestId('card-tile').first()).toBeVisible()
  await expect.poll(async () => (await mockStats(request)).ws.connections).toBeGreaterThan(0)
  const s = await mockStats(request)
  expect(s.oidc.grants.refresh_token - base).toBe(1)
  expect(s.oidc.rejectedRefresh).toBe(0)
  expect(s.api.unauthorized).toBe(0)
})

test('새 여정: 기타 국가를 고르면 시간대를 직접 입력한다', async ({ page, request }) => {
  await login(page)
  await openTrips(page)
  await page.getByTestId('new-trip').click()
  await page.getByTestId('t-title').fill('파리 여행')
  await page.getByTestId('t-start').fill('2027-05-01')
  await page.getByTestId('t-end').fill('2027-05-03')
  await page.getByTestId('t-country-JP').click() // 기본으로 켜진 일본을 끈다
  await page.getByTestId('t-country-OTHER').click()
  await expect(page.getByTestId('t-tz')).toBeVisible()
  await page.getByTestId('t-tz').fill('Mars/Olympus')
  await page.getByTestId('trip-save').click()
  await expect(page.getByText('시간대 이름이 올바르지 않습니다')).toBeVisible()
  await page.getByTestId('t-tz').fill('Europe/Paris')
  await page.getByTestId('trip-save').click()
  await expect(page).toHaveURL(/\/trips\/[0-9a-f-]+$/)
  const trip = (await mockIds(request)).trips.find((t) => t.title === '파리 여행')!
  expect(trip.countries).toEqual(['OTHER'])
  expect(trip.timezone).toBe('Europe/Paris')
  await expectContractClean(request)
})
