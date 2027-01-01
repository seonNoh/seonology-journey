import { expect, test, type Page, type Request } from '@playwright/test'
import { APP, expectContractClean, login, mockDiscover, mockIds, resetMock, shot } from './helpers'

/** 4단계 추천: 지금 주변, 이번 주말, 다시 갈 곳, 추천 제외와 되돌리기, 여행으로 만들기 */
test.beforeEach(async ({ request }) => {
  await resetMock(request)
})

async function noOverflow(page: Page, name: string): Promise<void> {
  const over = await page.evaluate(
    () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
  )
  expect(over, `${name} 가로 넘침(px)`).toBeLessThanOrEqual(0)
}

/** 「지금 주변」이 보낸 본문. `fetch(Request)`의 본문은 Playwright가 null로 돌려주므로 화면 안에서 복사한다 */
async function recordNearby(page: Page): Promise<() => Promise<Record<string, unknown>[]>> {
  await page.addInitScript(() => {
    const w = window as unknown as { nearbyBodies: unknown[] }
    w.nearbyBodies = []
    const send = window.fetch
    window.fetch = async (input, init) => {
      if (input instanceof Request && input.url.endsWith('/discover/nearby'))
        w.nearbyBodies.push(await input.clone().json())
      return send(input, init)
    }
  })
  return () =>
    page.evaluate(
      () => (window as unknown as { nearbyBodies: Record<string, unknown>[] }).nearbyBodies,
    )
}

async function findNearby(page: Page): Promise<void> {
  await page.goto('/discover?kind=nearby')
  await page.getByTestId('nearby-locate').click()
  await expect(page.getByTestId('nearby-results')).toBeVisible()
}

/** CORS 사전 요청(OPTIONS)은 뺀다 */
const isNearby = (r: Request) => r.method() === 'POST' && r.url().endsWith('/discover/nearby')
const isDismiss = (r: Request) => r.method() === 'POST' && r.url().endsWith('/dismiss')

test('지금 주변: 좌표는 본문에만 있고, 구역의 순서와 Google의 순서를 지킨다', async ({
  page,
  request,
}, info) => {
  await login(page)
  const bodies = await recordNearby(page)
  const seen: Request[] = []
  page.on('request', (r) => seen.push(r))
  await page.goto('/discover?kind=nearby')
  await expect(page.getByTestId('nearby-locate')).toBeVisible()
  expect(seen.filter(isNearby)).toHaveLength(0)

  await page.getByTestId('nearby-locate').click()
  const sections = page.getByTestId('nearby-results').locator('section')
  await expect(sections).toHaveCount(4)
  expect(
    await sections.evaluateAll((els) => els.map((e) => (e as HTMLElement).dataset.testid)),
  ).toEqual(['section-revisit', 'section-wished', 'section-new', 'section-google'])

  // 시험 위치는 35.6905, 139.7019이다
  expect(await bodies()).toEqual([
    { location: { lat: 35.691, lng: 139.702 }, mode: 'walk', max_minutes: 15 },
  ])
  for (const r of seen) expect(r.url()).not.toMatch(/35\.69|139\.70/)
  expect(page.url()).toBe(`${APP}/discover?kind=nearby`)

  const google = page.getByTestId('section-google')
  // 평점은 4.4, 3.9, 4.7이므로 평점순으로 다시 정렬하면 달라진다
  await expect(google.getByTestId('google-item')).toHaveText([
    /夜明けの灯台カフェ/,
    /クローバー製麺/,
    /港町書店/,
  ])
  await expect(google.getByTestId('attribution-google')).toHaveAttribute('translate', 'no')
  await expect(google.getByTestId('dismiss')).toHaveCount(0)
  await expect(google.getByTestId('reasons')).toHaveCount(0)
  await expect(page.getByTestId('nearby-weather').getByRole('link')).toHaveAttribute(
    'href',
    'https://open-meteo.com/',
  )
  await noOverflow(page, '지금 주변')
  await shot(page, info, 'discover-nearby')

  await page.getByTestId('travel-car-60').click()
  await expect
    .poll(async () => (await bodies()).at(-1))
    .toMatchObject({ mode: 'car', max_minutes: 60 })

  await mockDiscover(request, { google_exhausted: true })
  await page.getByTestId('mood-meal').click()
  await expect(page.getByTestId('nearby-results')).toBeVisible()
  await expect(page.getByTestId('section-google')).toHaveCount(0)
  await expect(page.getByTestId('recommend-item').first()).toBeVisible()
  await expectContractClean(request)
})

test('지금 주변: 지도의 핀을 누르면 목록의 같은 곳을 고른다', async ({ page }) => {
  await login(page)
  await findNearby(page)
  const item = page.getByTestId('recommend-item').last()
  const id = await item.getAttribute('data-place')
  const name = await item.getByTestId('place-row').locator('span.font-semibold').first().innerText()
  await page
    .getByTestId('map-marker')
    .and(page.getByLabel(name, { exact: true }))
    .dispatchEvent('click')
  await expect(page.locator(`[data-place="${id}"]`).getByTestId('place-row')).toHaveAttribute(
    'aria-current',
    'true',
  )
  await expect(item).toBeInViewport()
})

test('위치를 거부하면 다시 갈 곳과 이번 주말만 보인다', async ({ page, context }, info) => {
  await login(page)
  await context.clearPermissions()
  await page.goto('/discover')
  await page.getByTestId('nearby-locate').click()
  await expect(page.getByTestId('nearby-no-location')).toBeVisible()
  await expect(page.getByTestId('revisit-list')).toBeVisible()
  await expect(page.getByTestId('area-card').first()).toBeVisible()
  await expect(page.getByTestId('travel-walk-15')).toHaveCount(0)
  await noOverflow(page, '위치 거부')
  await shot(page, info, 'discover-denied')
})

test('추천에서 빼기: 되돌리면 보내지 않고, 5초가 지나면 장소 번호를 보낸다', async ({
  page,
  request,
}) => {
  await login(page)
  const sent: string[] = []
  page.on('request', (r) => {
    if (isDismiss(r)) sent.push(new URL(r.url()).pathname)
  })
  await page.goto('/discover?kind=revisit')
  const first = page.getByTestId('recommend-item').first()
  const id = (await first.getAttribute('data-place'))!
  const row = page.locator(`[data-testid=recommend-item][data-place="${id}"]`)

  await row.getByTestId('dismiss').click()
  await expect(row).toHaveCount(0)
  // 나타나는 동안에는 클릭이 기다리므로 부하가 크면 5초를 넘긴다
  await page.getByTestId('toast-action').dispatchEvent('click')
  await expect(row).toBeVisible()
  // 되돌린 요청이 늦게 나가지 않는지 대기 시간보다 오래 본다
  await page.waitForTimeout(5_500)
  expect(sent).toEqual([])

  await row.getByTestId('dismiss').click()
  await expect
    .poll(() => sent, { timeout: 10_000 })
    .toEqual([`/api/v1/discover/recommendations/${id}/dismiss`])
  expect((await mockIds(request)).places.some((p) => p.id === id)).toBe(true)
  await page.reload()
  await expect(page.getByTestId('recommend-item').first()).toBeVisible()
  await expect(row).toHaveCount(0)
  await expectContractClean(request)
})

test('다시 갈 곳: 지난 메뉴, 금액, 두 사람의 평가를 보이고 이어서 더 읽는다', async ({
  page,
  request,
}, info) => {
  await login(page)
  const details: string[] = []
  page.on('request', (r) => {
    if (/\/api\/v1\/places\/[^/?]+$/.test(r.url())) details.push(r.url())
  })
  await page.goto('/discover?kind=revisit')
  await expect(page.getByTestId('recommend-item')).toHaveCount(10)
  await expect(page.getByTestId('last-visit')).toHaveCount(10)
  await expect(page.getByTestId('last-rating')).toHaveCount(20)
  await expect(page.getByTestId('reason').first()).toBeVisible()
  await noOverflow(page, '다시 갈 곳')
  await shot(page, info, 'discover-revisit')
  await page.getByTestId('revisit-more').click()
  await expect(page.getByTestId('recommend-item')).toHaveCount(20)
  expect(details, 'Google 한도를 쓰는 장소 상세 조회').toEqual([])
  await expectContractClean(request)
})

test('이번 주말: 강설 15cm는 주의, 30cm는 제외하고 1박으로 바꾼다', async ({
  page,
  request,
}, info) => {
  await login(page)
  await page.goto('/discover?kind=weekend')
  const warned = page.locator('[data-testid=area-card][data-area="20321"]')
  await expect(warned.getByTestId('reason-snow')).toHaveText('눈 15cm 예보')
  await expect(page.locator('[data-testid=area-card][data-area="15461"]')).toHaveCount(0)
  await expect(page.locator('[data-testid=excluded-area][data-area="15461"]')).toContainText(
    '눈 30cm 예보로 제외',
  )
  await expect(page.getByTestId('area-card')).toHaveCount(5)
  await noOverflow(page, '이번 주말')
  await shot(page, info, 'discover-weekend')

  await page.getByTestId('nights-1').click()
  await expect(page.locator('[data-testid=area-card][data-area="09206"]')).toBeVisible()
  await expect(page.getByTestId('nights-1')).toHaveAttribute('aria-pressed', 'true')
  await expectContractClean(request)
})

test('일정으로 만들기: 두 번째 카드가 실패해도 다시 누르면 여행 1개와 코스 순서의 카드가 된다', async ({
  page,
  request,
}) => {
  await login(page)
  const before = await mockIds(request)
  await page.goto('/discover?kind=weekend')
  const card = page.locator('[data-testid=area-card][data-area="12205"]')
  const course = card.getByTestId('course-place')
  await expect(course).toHaveCount(4)
  const names = await course.evaluateAll((els) =>
    els.map(
      (e) => (e.querySelector('[data-testid=place-row] .font-semibold') as HTMLElement).innerText,
    ),
  )

  // 서버는 저장했지만 응답을 받지 못한 경우이다. 키가 다르면 카드가 둘이 된다
  let calls = 0
  await page.route('**/api/v1/trips/*/cards', async (route) => {
    if (route.request().method() === 'POST' && ++calls === 2) {
      await route.fetch()
      await route.abort('connectionreset')
    } else await route.continue()
  })
  await card.getByTestId('make-trip').click()
  await expect(card.getByTestId('trip-partial')).toHaveText('4곳 가운데 1곳만 넣었습니다.')
  await card.getByTestId('make-trip').click()
  await expect(page).toHaveURL(/\/trips\/[0-9a-f-]{36}/)

  const after = await mockIds(request)
  const trips = after.trips.filter((t) => !before.trips.some((b) => b.id === t.id))
  expect(trips.map((t) => t.title)).toEqual(['다테야마시 당일 여행'])
  const cards = after.cards.filter((c) => c.trip_id === trips[0]!.id)
  expect(cards.map((c) => c.title)).toEqual(names)
  await expectContractClean(request)
})

for (const theme of ['light', 'dark'] as const)
  test(`${theme} 화면에서 일본어 문구에 한글이 없고 320px에서 넘치지 않는다`, async ({
    page,
    request,
  }, info) => {
    const errors: string[] = []
    page.on('console', (m) => m.type() === 'error' && errors.push(m.text()))
    page.on('pageerror', (e) => errors.push(e.message))
    await page.addInitScript((value) => {
      localStorage.setItem('journey:lang', 'ja')
      localStorage.setItem('journey:theme', value)
    }, theme)
    await login(page)
    for (const kind of ['nearby', 'weekend', 'revisit'] as const) {
      await page.goto(`/discover?kind=${kind}`)
      await expect(page.locator('html')).toHaveAttribute('lang', 'ja')
      await expect(page.locator('html')).toHaveAttribute('data-theme', theme)
      if (kind === 'nearby') await page.getByTestId('nearby-locate').click()
      await expect(
        page
          .getByTestId(
            { nearby: 'section-google', weekend: 'excluded-areas', revisit: 'last-rating' }[kind],
          )
          .first(),
      ).toBeVisible()
      await page.waitForLoadState('networkidle')
      // 저장된 자료의 한글은 뺀다: 장소 줄의 둘째 줄(한국의 지역 이름)과 우리가 붙인 별명
      const texts = await page.locator('#main-content').evaluate((root) => {
        const out: string[] = []
        const walk = document.createTreeWalker(root, NodeFilter.SHOW_TEXT)
        while (walk.nextNode()) {
          const el = walk.currentNode.parentElement!
          if (!el.closest('[data-testid=place-row] .text-muted'))
            out.push(walk.currentNode.textContent ?? '')
        }
        for (const el of root.querySelectorAll('[aria-label],[title]'))
          out.push(el.getAttribute('aria-label') ?? '', el.getAttribute('title') ?? '')
        return out
      })
      expect(texts.length).toBeGreaterThan(20)
      expect(
        texts.filter((s) => /[\uac00-\ud7af]/.test(s.replaceAll('생선집', ''))),
        kind,
      ).toEqual([])
      await shot(page, info, `discover-ja-${theme}-${kind}`)
    }
    await page.setViewportSize({ width: 320, height: 700 })
    for (const kind of ['revisit', 'weekend'] as const) {
      await page.getByTestId(`kind-${kind}`).click()
      await noOverflow(page, `320px ${kind}`)
    }
    expect(errors).toEqual([])
    await expectContractClean(request)
  })
