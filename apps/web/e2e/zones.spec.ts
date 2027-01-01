import { expect, test, type Page } from '@playwright/test'
import { SEED_ZONE } from './mock-server/places-seed'
import { expectContractClean, login, mockIds, resetMock, shot } from './helpers'

/** 기록 제외 구역과 확인함의 방문, 일정 위치 */
test.beforeEach(async ({ request }) => {
  await resetMock(request)
})

const noOverflow = async (page: Page, name: string) => {
  const over = await page.evaluate(
    () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
  )
  expect(over, `${name} 가로 넘침(px)`).toBeLessThanOrEqual(0)
}

test('구역을 현재 위치로 추가하고 삭제한다. 좌표는 화면에 나오지 않는다', async ({
  page,
  request,
}, info) => {
  await login(page)
  await page.goto('/settings#sec-zones')
  const section = page.locator('#sec-zones')
  await expect(section).toBeInViewport()
  const rows = section.getByTestId('zone-row')
  // 상대의 구역은 보이지 않는다
  await expect(rows).toHaveCount(1)
  await expect(rows.first()).toContainText('연습 구역')
  await expect(rows.first()).toContainText('300m')

  await section.getByTestId('zone-add').click()
  await section.getByTestId('zone-label').fill('시험 구역')
  await section.getByTestId('zone-here').click()
  await expect(section.getByTestId('zone-located')).toContainText('현재 위치를 읽었습니다')
  await section.getByTestId('zone-radius').selectOption('500')
  await noOverflow(page, '구역 추가')
  await shot(page, info, 'zones-form')
  const html = await section.innerHTML()
  // 브라우저의 시험용 위치(playwright.config.ts)와 저장된 구역
  for (const n of ['35.690', '139.701', SEED_ZONE.lat.toFixed(3), SEED_ZONE.lng.toFixed(3)])
    expect(html).not.toContain(n)
  const saved = page.waitForResponse(
    (r) => r.request().method() === 'POST' && r.url().endsWith('/private-zones'),
  )
  await section.getByTestId('zone-save').click()
  expect(await (await saved).json()).toMatchObject({
    label: '시험 구역',
    geom: { lat: 35.6905, lng: 139.7019 },
    radius_m: 500,
  })
  await expect(rows).toHaveCount(2)

  await rows.filter({ hasText: '시험 구역' }).getByTestId('zone-remove').click()
  await page.getByTestId('confirm-ok').click()
  await expect(rows).toHaveCount(1)
  await page.reload()
  await expect(rows).toHaveCount(1)
  await expectContractClean(request)
})

test('일본어 구역 화면에 한글 문구가 없다', async ({ page }, info) => {
  await page.addInitScript(() => localStorage.setItem('journey:lang', 'ja'))
  await login(page)
  await page.goto('/settings#sec-zones')
  const section = page.locator('#sec-zones')
  // 저장된 이름은 한글이므로 지우고 본다
  await section.getByTestId('zone-remove').click()
  await page.getByTestId('confirm-ok').click()
  await expect(section.getByTestId('zones-empty')).toBeVisible()
  await section.getByTestId('zone-add').click()
  expect(await section.innerHTML()).not.toMatch(/[\uac00-\ud7af]/)
  await noOverflow(page, 'ja 구역')
  await shot(page, info, 'ja-zones-form')
})

test('확인함에서 방문의 후보를 고르고, 일정 카드의 위치를 정한다', async ({
  page,
  request,
}, info) => {
  const errors: string[] = []
  page.on('console', (m) => m.type() === 'error' && errors.push(m.text()))
  page.on('pageerror', (e) => errors.push(e.message))
  await login(page)
  await page.goto('/review?kind=visit')
  const card = page.getByTestId('review-card')
  await expect(card).toHaveAttribute('data-kind', 'visit')
  const openVisits = (await mockIds(request)).visits.filter((v) => v.state === 'suggested')
  expect(openVisits.length).toBeGreaterThan(1)

  // 후보가 3곳인 방문을 찾아 두 번째 후보로 확정한다
  const places = card.getByTestId('review-place')
  for (let i = 0; i < openVisits.length; i++) {
    await expect(card.getByTestId('review-visit-time')).toBeVisible()
    if ((await places.count()) === 3) break
    await page.keyboard.press('j')
  }
  await expect(places).toHaveCount(3)
  await expect(places.first()).toHaveAttribute('aria-pressed', 'true')
  await page.keyboard.press('2')
  await expect(places.nth(1)).toHaveAttribute('aria-pressed', 'true')
  await noOverflow(page, '방문')
  await shot(page, info, 'review-visit', { fullPage: true })
  const patched = page.waitForResponse((r) => r.request().method() === 'PATCH', {
    timeout: 20_000,
  })
  await page.keyboard.press('c')
  const sent = await (await patched).json()
  expect(sent).toMatchObject({ state: 'confirmed', place_id: expect.any(String) })
  await expect
    .poll(async () => (await mockIds(request)).visits.filter((v) => v.state === 'suggested').length)
    .toBe(openVisits.length - 1)

  await page.goto('/review?kind=card_place')
  await expect(card).toHaveAttribute('data-kind', 'card_place')
  await expect(card.getByTestId('review-exclude')).toHaveCount(0)
  await noOverflow(page, '일정 위치')
  await shot(page, info, 'review-card-place', { fullPage: true })
  await card.getByTestId('place-query').fill('라멘')
  await card.getByTestId('place-run').click()
  const located = page.waitForResponse((r) => r.request().method() === 'PATCH', {
    timeout: 20_000,
  })
  await card.getByTestId('place-result').first().click()
  expect(await (await located).json()).toMatchObject({ geom: { lat: expect.any(Number) } })
  await expect(page.getByTestId('review-filter-card_place')).toContainText('0')
  await page.waitForLoadState('networkidle')
  await page.reload()
  await expect(page.getByTestId('review-filter-card_place')).toContainText('0')
  expect(errors).toEqual([])
  await expectContractClean(request)
})
