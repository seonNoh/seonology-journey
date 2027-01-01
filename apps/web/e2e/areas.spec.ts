import { expect, test, type Page } from '@playwright/test'
import { expectContractClean, login, ongoingTripId, resetMock, shot } from './helpers'

// 공통 설정의 WebGL 흉내(SwiftShader)는 Google 지도용이다. 이 화면은 SVG만 쓰고, 그 설정에서는 전국의 경로를 그리는 데 몇 분이 걸린다
test.use({ launchOptions: { args: ['--disable-gpu'] } })

test.beforeEach(async ({ request }) => {
  await resetMock(request)
})

/** 지도 화면을 여는 동안의 요청과 오류 */
function watch(page: Page) {
  const urls: string[] = []
  const errors: string[] = []
  page.on('request', (r) => urls.push(r.url()))
  page.on('console', (m) => m.type() === 'error' && errors.push(`console: ${m.text()}`))
  page.on('pageerror', (e) => errors.push(`page: ${e.message}`))
  page.on('response', (r) => r.status() >= 400 && errors.push(`${r.status()} ${r.url()}`))
  return {
    errors,
    boundaries: () => [
      ...new Set(urls.flatMap((u) => /\/areas\/([\w-]+)\.topojson/.exec(u)?.[1] ?? [])),
    ],
    /** Google 서버로 간 요청과 지도 부품의 코드 묶음 */
    googleMaps: () =>
      urls.filter(
        (u) =>
          /^https?:\/\/[^/]*(google|gstatic|ggpht)/i.test(u) ||
          /\/assets\/(maps|LazyMap|(Google|Mock)\w*Map\w*)-/.test(u),
      ),
  }
}

const noOverflow = async (page: Page, name: string) =>
  expect(
    await page.evaluate(
      () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
    ),
    `${name} 가로 넘침(px)`,
  ).toBeLessThanOrEqual(0)

const map = (page: Page) => page.getByTestId('area-map')
const viewBox = async (page: Page) =>
  (await map(page).getAttribute('viewBox'))!.split(' ').map(Number) as [
    number,
    number,
    number,
    number,
  ]

/** 지역의 가장 큰 폴리곤 안쪽. 바운딩 박스의 가운데는 지역 밖일 수 있어 그 점에 있는 요소를 확인한다 */
async function tapArea(page: Page, code: string) {
  await map(page).scrollIntoViewIfNeeded()
  const at = await page.locator(`[data-code="${code}"]`).evaluate((el) => {
    const r = el.getBoundingClientRect()
    for (let i = 1; i < 20; i++)
      for (let j = 1; j < 20; j++) {
        const x = r.left + (r.width * i) / 20
        const y = r.top + (r.height * j) / 20
        if (document.elementFromPoint(x, y) === el) return { x, y }
      }
    return null
  })
  expect(at, `지도에서 ${code}를 누를 수 있는 점`).not.toBeNull()
  await page.mouse.click(at!.x, at!.y)
}

test('처음에는 도쿄도만 받고, 지역을 누르면 방문과 지출을 보인다', async ({
  page,
  request,
}, info) => {
  await login(page)
  const seen = watch(page)
  await page.goto('/places/map')
  await expect(map(page)).toBeVisible()
  await expect(page.getByTestId('area-pref')).toHaveValue('13')
  await page.waitForLoadState('networkidle')
  expect(seen.boundaries()).toEqual(['jp-13'])
  await noOverflow(page, '도쿄도')
  await shot(page, info, 'areas-tokyo', { fullPage: true })

  // 본토에 맞춰져 있어 신주쿠구를 바로 누를 수 있다
  await tapArea(page, '13104')
  const detail = page.getByTestId('area-detail')
  await expect(detail.getByRole('heading', { level: 2 })).toHaveText('신주쿠구')
  await expect(page.getByTestId('area-visits')).toHaveText(/^\d+회$/)
  await expect(page.getByTestId('area-spent')).toHaveText(/^[\d,]+엔$/)
  await expect(page.getByTestId('area-places').getByTestId('place-row').first()).toBeVisible()
  const row = page.locator('[data-area-code="13104"]')
  await expect(row).toContainText((await page.getByTestId('area-visits').textContent())!)
  await expect(row).toContainText((await page.getByTestId('area-spent').textContent())!)
  await noOverflow(page, '상세')
  await shot(page, info, 'areas-detail', { fullPage: true })

  // 미정 지역은 그리되 누르는 대상이 아니다
  await expect(page.locator('[data-unassigned="13000"]')).toBeAttached()
  await expect(page.locator('[data-code="13000"]')).toHaveCount(0)
  expect(seen.errors).toEqual([])
  await expectContractClean(request)
})

test('한국 경계는 고를 때 받고, 장소 링크에서 돌아오면 고른 지역이 남는다', async ({
  page,
}, info) => {
  await login(page)
  const seen = watch(page)
  await page.goto('/places/map?area=13104')
  const detail = page.getByTestId('area-detail')
  await page.getByTestId('area-places-link').click()
  await expect(page).toHaveURL(/\/places\?area=13104$/)
  await page.goBack()
  await expect(detail.getByRole('heading', { level: 2 })).toHaveText('신주쿠구')
  await expect(map(page)).toBeVisible()
  expect(seen.boundaries()).toEqual(['jp-13'])

  await page.getByTestId('area-country-KR').click()
  await expect(page.locator('[data-code="KR-11110"]')).toBeVisible()
  expect(seen.boundaries()).toEqual(['jp-13', 'kr'])
  await noOverflow(page, '한국')
  await shot(page, info, 'areas-korea', { fullPage: true })
  expect(seen.errors).toEqual([])
})

test('지도만 여는 동안 Google 지도 요청이 0건이다', async ({ page, request }) => {
  await login(page)
  const seen = watch(page)
  await page.goto('/places/map?area=13104')
  await expect(page.getByTestId('area-detail')).toBeVisible()
  await page.getByTestId('area-country-KR').click()
  await expect(page.locator('[data-code="KR-11110"]')).toBeVisible()
  await page.waitForLoadState('networkidle')
  expect(seen.googleMaps()).toEqual([])

  // 지도를 쓰는 화면에서는 같은 조건이 걸린다. 걸리지 않으면 위의 0건은 뜻이 없다
  await page.goto(`/trips/${await ongoingTripId(request)}/guide`)
  await expect.poll(() => seen.googleMaps().length).toBeGreaterThan(0)
})

test('전국은 방문한 도도부현부터 받고, 확대와 이동이 동작한다', async ({ page }, info) => {
  await login(page)
  const seen = watch(page)
  await page.goto('/places/map')
  await expect(map(page)).toBeVisible()
  await page.getByTestId('area-pref').selectOption('all')
  await expect.poll(() => seen.boundaries().length, { timeout: 60_000 }).toBe(47)
  await expect(page.getByTestId('area-loading')).toHaveCount(0)
  await expect(page.locator('[data-code]')).toHaveCount(1892)
  await expect(page.locator('[data-unassigned]')).toHaveCount(7)

  // 방문한 도도부현이 모두 나머지보다 먼저이다
  const visited = await page
    .getByTestId('area-list')
    .locator('[data-area-code]')
    .evaluateAll((els) => [
      ...new Set(els.map((e) => `jp-${e.getAttribute('data-area-code')!.slice(0, 2)}`)),
    ])
  expect(visited.length).toBeGreaterThan(1)
  expect(seen.boundaries().slice(0, visited.length).sort()).toEqual(visited.sort())
  await noOverflow(page, '전국')
  await shot(page, info, 'areas-nationwide', { fullPage: true })

  const before = await viewBox(page)
  await page.getByTestId('area-zoom-in').click()
  const zoomed = await viewBox(page)
  expect(zoomed[2]).toBeLessThan(before[2])
  // 지역 위에서 끌면 지도를 옮기고 지역을 고르지 않는다
  await map(page).scrollIntoViewIfNeeded()
  const box = (await map(page).boundingBox())!
  const [cx, cy] = [box.x + box.width / 2, box.y + box.height / 2]
  await page.mouse.move(cx, cy)
  await page.mouse.down()
  await page.mouse.move(cx - 80, cy, { steps: 5 })
  await page.mouse.up()
  expect((await viewBox(page))[0]).toBeGreaterThan(zoomed[0])
  await expect(page.getByTestId('area-detail')).toHaveCount(0)
  await page.getByTestId('area-zoom-reset').click()
  expect(await viewBox(page)).toEqual(before)
})

test('두 손가락으로 벌리면 확대하고 지역을 고르지 않는다', async ({ page, hasTouch }) => {
  test.skip(!hasTouch, '터치 화면만 시험한다')
  await login(page)
  await page.goto('/places/map')
  await expect(map(page)).toBeVisible()
  await map(page).scrollIntoViewIfNeeded()
  const box = (await map(page).boundingBox())!
  const [x, y] = [box.x + box.width / 2, box.y + box.height / 2]
  const before = await viewBox(page)
  const cdp = await page.context().newCDPSession(page)
  const touch = (type: 'touchStart' | 'touchMove' | 'touchEnd', gap?: number) =>
    cdp.send('Input.dispatchTouchEvent', {
      type,
      touchPoints:
        gap === undefined
          ? []
          : [
              { x: x - gap, y, id: 0 },
              { x: x + gap, y, id: 1 },
            ],
    })
  await touch('touchStart', 30)
  for (const gap of [40, 50, 60]) await touch('touchMove', gap)
  await touch('touchEnd')
  // 사이가 두 배로 벌어지면 보이는 폭은 절반이 되고 가운데는 그대로이다
  await expect.poll(async () => (await viewBox(page))[2] / before[2]).toBeCloseTo(0.5, 1)
  const after = await viewBox(page)
  expect(Math.abs(after[0] + after[2] / 2 - (before[0] + before[2] / 2))).toBeLessThan(
    before[2] * 0.05,
  )
  await expect(page.getByTestId('area-detail')).toHaveCount(0)
})

test('자판만으로 목록에서 지역을 고르고 닫는다', async ({ page }) => {
  await login(page)
  await page.goto('/places/map')
  const row = page.getByTestId('area-row').first()
  await row.focus()
  await page.keyboard.press('Enter')
  const heading = page.getByTestId('area-detail').getByRole('heading', { level: 2 })
  await expect(heading).toBeFocused()
  await expect(heading).toBeInViewport()
  await page.keyboard.press('Tab')
  await expect(page.getByTestId('area-close')).toBeFocused()
  await page.keyboard.press('Enter')
  await expect(page.getByTestId('area-detail')).toHaveCount(0)
  await expect(row).toBeFocused()
})

test('금액 숨김을 켜면 지출을 가린다', async ({ page }) => {
  await page.route('**/api/v1/me/settings', async (route) => {
    if (route.request().method() !== 'GET') return route.continue()
    const response = await route.fetch()
    await route.fulfill({ response, json: { ...(await response.json()), hide_amounts: true } })
  })
  await login(page)
  await page.goto('/places/map?area=13104')
  await expect(page.getByTestId('area-spent')).toHaveText('•••••')
  expect(await page.getByTestId('visited-map-page').innerText()).not.toMatch(/\d엔/)
})

for (const theme of ['light', 'dark'] as const)
  test(`일본어 ${theme} 화면에 한글 문구가 없다`, async ({ page }, info) => {
    await page.addInitScript((mode) => {
      localStorage.setItem('journey:lang', 'ja')
      localStorage.setItem('journey:theme', mode)
    }, theme)
    await login(page)
    const seen = watch(page)
    for (const path of ['/places/map?area=13104', '/places/map?country=KR&area=KR-11110']) {
      await page.goto(path)
      await expect(page.locator('html')).toHaveAttribute('lang', 'ja')
      await expect(page.locator('html')).toHaveAttribute('data-theme', theme)
      await expect(page.getByTestId('area-detail')).toBeVisible()
      await expect(map(page)).toBeVisible()
      await page.waitForLoadState('networkidle')
      await noOverflow(page, path)
      // 한국의 지역 이름과 장소 이름은 저장된 자료라 한글일 수 있다
      const korean = await page.getByTestId('visited-map-page').evaluate((root, korea) => {
        const clone = root.cloneNode(true) as HTMLElement
        clone.querySelectorAll('[data-testid=area-places]').forEach((e) => e.remove())
        if (korea)
          clone
            .querySelectorAll(
              '#area-detail-title, #area-detail-title + p, [data-testid=area-list] span.truncate, #area-unvisited-list, svg title',
            )
            .forEach((e) => e.remove())
        const attributes = [...clone.querySelectorAll('[aria-label],[title]')].flatMap((e) => [
          e.getAttribute('aria-label') ?? '',
          e.getAttribute('title') ?? '',
        ])
        return [clone.textContent ?? '', ...attributes].filter((s) => /[\uac00-\ud7af]/.test(s))
      }, path.includes('KR'))
      expect(korean, path).toEqual([])
      await shot(page, info, `areas-ja-${theme}-${path.includes('KR') ? 'kr' : 'jp'}`, {
        fullPage: true,
      })
    }
    expect(seen.errors).toEqual([])
  })
