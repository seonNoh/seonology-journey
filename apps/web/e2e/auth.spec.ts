import { expect, test } from '@playwright/test'
import {
  expectContractClean,
  login,
  mockConfig,
  mockStats,
  openTrips,
  resetMock,
  shot,
} from './helpers'

test.beforeEach(async ({ request }) => {
  await resetMock(request)
})

test('로그인 화면: Journey 제목과 두 버튼만 있다', async ({ page }, info) => {
  await page.goto('/')
  await expect(page).toHaveURL(/\/login$/)
  await expect(page).toHaveTitle('Journey')
  await expect(page.getByTestId('login-title')).toHaveText('Journey')
  await expect(page.getByRole('button')).toHaveCount(2)
  await expect(page.getByTestId('login-cert')).toHaveText('인증서로 로그인')
  await expect(page.getByTestId('login-password')).toHaveText('비밀번호로 로그인')
  await shot(page, info, 'login')
})

test('인증서 로그인: kc_idp_hint=x509-idp, PKCE S256, 토큰은 메모리에만 둔다', async ({
  page,
  request,
}) => {
  await login(page, 'x509')
  const s = await mockStats(request)
  const first = s.oidc.authRequests[0]!
  expect(first.idpHint).toBe('x509-idp')
  expect(first.codeChallengeMethod).toBe('S256')
  expect(first.responseType).toBe('code')
  expect(s.oidc.grants.authorization_code).toBe(1)

  const stored = await page.evaluate(
    () => JSON.stringify({ ...localStorage }) + JSON.stringify({ ...sessionStorage }),
  )
  expect(stored).not.toMatch(/eyJ/) // JWT 접두어
  expect(stored).not.toMatch(/access_token|refresh_token|id_token/)
  expect(await page.evaluate(() => document.cookie)).not.toMatch(/token/i)

  // 새로고침해도 SSO 확인(check-sso)으로 로그인 상태가 이어진다
  await page.reload()
  await expect(page.getByTestId('wordmark')).toBeVisible()
  await expect(page).not.toHaveURL(/login/)
  await expectContractClean(request)
})

test('비밀번호 로그인: IdP 힌트 없이 Keycloak 기본 로그인으로 간다', async ({ page, request }) => {
  await login(page, 'password')
  const s = await mockStats(request)
  expect(s.oidc.authRequests[0]!.idpHint).toBeNull()
  expect(s.oidc.authRequests[0]!.codeChallengeMethod).toBe('S256')
})

test('로그인하면 가려던 주소로 쿼리와 해시까지 돌아간다', async ({ page, request }) => {
  await page.goto('/calendar?month=2026-12#x')
  await expect(page).toHaveURL(/\/login$/)
  await page.getByTestId('login-cert').click()
  await expect(page).toHaveURL(/\/calendar\?month=2026-12#x$/)
  await expect(page.getByTestId('calendar-title')).toHaveText('2026년 12월')
  await expectContractClean(request)
})

test('허용되지 않은 계정은 접근 권한 없음 화면을 본다', async ({ page, request }, info) => {
  await mockConfig(request, { loginUser: 'intruder' })
  await page.goto('/')
  await page.getByTestId('login-cert').click()
  await expect(page.getByRole('heading', { name: '접근 권한이 없습니다' })).toBeVisible()
  await shot(page, info, 'forbidden')
  await page.getByTestId('forbidden-logout').click()
  await expect(page).toHaveURL(/\/login$/)
  expect((await mockStats(request)).oidc.logouts).toBe(1)
})

test('Access Token 만료 전에 Refresh Token으로 갱신하고 매번 회전한다', async ({
  page,
  request,
}) => {
  // 유효 시간 32초: 30초 전부터 갱신 대상이라 2초 뒤의 호출은 갱신을 거친다
  await mockConfig(request, { accessTtlSec: 32 })
  await login(page, 'x509')
  await openTrips(page)
  const card = page.getByTestId('trip-card')
  // 갱신은 API를 부를 때 일어난다. 새 화면을 열어 요청을 만들고, 그때마다 회전한 토큰을 쓴다
  for (let i = 0; i < 3; i++) {
    await page.waitForTimeout(2500)
    await card.nth(i % 2).click()
    await expect(page.getByTestId('day-all')).toBeVisible()
    await page.goBack()
    await expect(card.first()).toBeVisible()
  }
  const s = await mockStats(request)
  expect(s.oidc.grants.refresh_token).toBeGreaterThanOrEqual(2)
  expect(s.oidc.rejectedRefresh).toBe(0) // 회전한 새 토큰만 쓰므로 거절이 없다
  expect(s.api.unauthorized).toBe(0)
})

test('로그아웃하면 Keycloak 세션을 끊고 로그인 화면으로 돌아간다', async ({ page, request }) => {
  await login(page, 'password')
  await page.goto('/settings')
  await page.getByTestId('logout').click()
  await expect(page).toHaveURL(/\/login$/)
  expect((await mockStats(request)).oidc.logouts).toBe(1)
  await page.goto('/')
  await expect(page).toHaveURL(/\/login$/) // 세션 쿠키가 지워져 check-sso가 실패한다
})
