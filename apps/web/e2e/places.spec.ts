import { expect, test, type Page } from '@playwright/test'
import { expectContractClean, login, mockDiscover, placeId, resetMock, shot } from './helpers'

/**
 * 4단계 장소: 목록과 핀의 상호 강조, 방문·메뉴·별점·찜·메모 저장, 링크와 Google 후보의 등록,
 * 외부 자료의 출처, 금액 숨김, 일본어 화면. 장소와 금액은 시험용 서버의 지어낸 자료이다.
 */
// 공통 설정의 WebGL 흉내(SwiftShader)는 Google 지도용이다. 여기서는 시험용 지도만 쓰고, 그 설정에서는 긴 화면의 전체 캡처가 실패한다
test.use({ launchOptions: { args: ['--disable-gpu'] } })

test.beforeEach(async ({ request }) => {
  await resetMock(request)
})

/** 두 칸으로 보이는 폭 */
const isWide = (page: Page) => page.viewportSize()!.width >= 640
const row = (page: Page, id: string) => page.locator(`[data-row-id="${id}"]`)
const toast = (page: Page, text: string) => page.getByTestId('toast').filter({ hasText: text })

async function openList(page: Page, query = ''): Promise<void> {
  await page.goto(`/places${query}`)
  await expect(page.getByTestId('place-list')).toBeVisible()
}

async function openDetail(page: Page, id: string): Promise<void> {
  await page.goto(`/places/${id}`)
  await expect(page.getByTestId('place-detail')).toBeVisible()
}

async function noOverflow(page: Page, name: string): Promise<void> {
  const over = await page.evaluate(
    () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
  )
  expect(over, `${name} 가로 넘침(px)`).toBeLessThanOrEqual(0)
}

/** 화면의 오류를 모은다 */
function watchErrors(page: Page): string[] {
  const errors: string[] = []
  page.on('pageerror', (e) => errors.push(e.message))
  page.on('console', (m) => {
    if (m.type() === 'error') errors.push(m.text())
  })
  return errors
}

test('목록과 핀이 서로 강조한다', async ({ page, request }, info) => {
  const errors = watchErrors(page)
  const minato = await placeId(request, '食堂みなと')
  await login(page)
  await openList(page)
  await expect(page.getByTestId('place-row')).toHaveCount(50)

  if (isWide(page)) {
    const map = page.getByTestId('map')
    await expect(map).toHaveAttribute('data-marker-count', '50')
    await row(page, minato).hover()
    await expect(map).toHaveAttribute('data-hover-id', minato)
    await page.mouse.move(0, 0)
    await expect(map).not.toHaveAttribute('data-hover-id')
    // 자판으로 옮겨도 같다
    await row(page, minato).getByTestId('place-row').focus()
    await expect(map).toHaveAttribute('data-hover-id', minato)
    await shot(page, info, 'places-list')

    // 화면 밖의 행도 핀을 누르면 보인다. 겹친 핀이 있어 눌림만 보낸다
    const last = page.locator('[data-row-id]').last()
    await expect(last).not.toBeInViewport()
    await map.getByTestId('map-marker').last().dispatchEvent('click')
    await expect(last.getByTestId('place-row')).toHaveAttribute('aria-current', 'true')
    await expect(last).toBeInViewport({ ratio: 1 })
    await expect(page).toHaveURL(/place=/)
    await expect(page.getByTestId('place-pane').getByTestId('place-detail')).toBeVisible()

    // 행을 누르면 지도가 그 핀으로 옮겨 간다
    await row(page, minato).getByTestId('place-row').click()
    await expect(map).toHaveAttribute('data-focus-id', minato)
    await expect(page.getByTestId('place-pane').getByTestId('place-name')).toHaveText('생선집')
    await shot(page, info, 'places-selected')
    await page.getByTestId('place-close').click()
    await expect(page.getByTestId('place-pane')).toHaveCount(0)
  } else {
    await expect(page.getByTestId('map')).toHaveCount(0)
    await shot(page, info, 'places-list')
    await page.getByTestId('place-show-map').click()
    await expect(page.getByTestId('map')).toHaveAttribute('data-marker-count', '50')
    await page.getByTestId('map-marker').last().dispatchEvent('click')
    await expect(page.getByTestId('place-map-card')).toBeVisible()
    await shot(page, info, 'places-map')
    await page.getByTestId('place-show-list').click()
    await expect(page.locator('[data-row-id]').last()).toBeInViewport({ ratio: 1 })
    await row(page, minato).getByTestId('place-row').click()
    await expect(page).toHaveURL(new RegExp(`/places/${minato}$`))
    await expect(page.getByTestId('place-name')).toHaveText('생선집')
  }
  expect(errors).toEqual([])
  await expectContractClean(request)
})

test('조건은 주소에 남고, 다음 쪽과 바로가기가 동작한다', async ({ page, request }) => {
  await login(page)
  await openList(page)
  await page.getByTestId('place-more').click()
  await expect.poll(() => page.getByTestId('place-row').count()).toBeGreaterThan(50)

  await page.getByTestId('status-wished').click()
  await expect(page).toHaveURL(/status=wished/)
  await expect(page.getByTestId('place-row')).toHaveCount(4)
  await page.getByTestId('place-category').selectOption('museum')
  await expect(page.getByTestId('place-row')).toHaveCount(1)
  await page.reload()
  await expect(page.getByTestId('place-row')).toHaveCount(1)
  await expect(page.getByTestId('status-wished')).toHaveAttribute('aria-pressed', 'true')

  // 메뉴 이름으로도 찾는다
  await openList(page)
  await page.getByTestId('place-search-field').fill('전갱이')
  await expect(page).toHaveURL(/q=/)
  await expect(page.getByTestId('place-row')).toHaveCount(1)
  await page.getByTestId('place-search-field').fill('없는 가게')
  await page.getByTestId('place-clear').click()
  await expect(page.getByTestId('place-row')).toHaveCount(50)

  await openList(page, '?area=13104')
  await page.getByTestId('place-area').click()
  await expect(page).toHaveURL(/\/places$/)
  await page.getByTestId('shortcut-nearby').click()
  await expect(page).toHaveURL(/\/discover\?kind=nearby$/)
  await expectContractClean(request)
})

test('방문, 별점, 메뉴를 저장하고 새로 고쳐도 남는다', async ({ page, request }, info) => {
  const park = await placeId(request, '風見の丘公園')
  await login(page)
  await openDetail(page, park)
  await page.getByTestId('place-tab-visits').click()
  await expect(page.getByTestId('visit-card')).toHaveCount(1)

  await page.getByTestId('place-visit').click()
  await page.getByTestId('visitor-partner').click()
  await page.getByTestId('visit-note').fill('벚꽃이 피기 시작함')
  await page.getByTestId('visit-save').click()
  // 이어서 평가한다
  await page.getByTestId('stars-input').locator('label').nth(4).click()
  await page.getByTestId('again-1').click()
  await page.getByTestId('rating-comment').fill('아침이 조용하다')
  await shot(page, info, 'places-rating')
  await page.getByTestId('rating-save').click()
  await expect(page.getByTestId('rating-save')).toHaveCount(0)

  const card = page.getByTestId('visit-card').first()
  await expect(page.getByTestId('visit-card')).toHaveCount(2)
  await expect(card).toContainText('벚꽃이 피기 시작함')
  await expect(card.getByTestId('visit-rating')).toHaveText(/나5\.0또 가고 싶음아침이 조용하다/)

  await card.getByTestId('visit-add-dish').click()
  await page.getByTestId('dish-name').fill('시험 도시락')
  await page.getByTestId('dish-price').fill('1200')
  await page.getByTestId('dish-save').click()
  await expect(card.getByTestId('visit-dish')).toContainText('시험 도시락 · 1,200엔')
  await card.getByTestId('dish-good').click()
  await expect(card.getByTestId('dish-good')).toHaveAttribute('aria-pressed', 'true')
  await expect(card.getByTestId('dish-bad')).toHaveAttribute('aria-disabled', 'false')
  await card.getByTestId('dish-bad').click()
  await expect(card.getByTestId('dish-bad')).toHaveAttribute('aria-pressed', 'true')
  await expect(card.getByTestId('dish-good')).toHaveAttribute('aria-pressed', 'false')

  await page.reload()
  await page.getByTestId('place-tab-visits').click()
  await expect(card.getByTestId('visit-rating')).toContainText('5.0')
  await expect(card.getByTestId('dish-bad')).toHaveAttribute('aria-pressed', 'true')
  await shot(page, info, 'places-visits', { fullPage: true })

  // 평가와 메뉴로 방문의 버전이 오른 뒤에도 수정할 수 있다
  await card.getByTestId('visit-edit').click()
  await page.getByTestId('visit-note').fill('벚꽃이 만개함')
  await page.getByTestId('visit-save').click()
  await expect(card).toContainText('벚꽃이 만개함')
  await card.getByTestId('visit-edit').click()
  await page.getByTestId('visit-delete').click()
  await page.getByTestId('confirm-ok').click()
  await expect(page.getByTestId('visit-card')).toHaveCount(1)
  await expectContractClean(request)
})

test('찜하고 해제하고, 상대의 찜에 표시하고, 메모와 추천 제외를 저장한다', async ({
  page,
  request,
}) => {
  const park = await placeId(request, '風見の丘公園')
  const station = await placeId(request, '道の駅 そよかぜの里')
  await login(page)
  await openDetail(page, park)
  const wish = page.getByTestId('place-wish')
  await expect(wish).toHaveText('찜하기')
  await wish.click()
  await expect(wish).toHaveText('찜 해제')
  await expect(page.getByTestId('wish-note')).toHaveText('나 찜')
  await wish.click()
  await expect(wish).toHaveText('찜하기')

  await openDetail(page, station)
  await expect(page.getByTestId('wish-note')).toHaveText('kkogu 찜')
  await wish.click()
  await expect(page.getByTestId('wish-note')).toHaveText('둘 다 가고 싶음')
  await wish.click()
  await expect(page.getByTestId('wish-note')).toHaveText('kkogu 찜')

  // 메모가 없던 장소: 첫 저장 뒤에는 버전을 보낸다
  await page.getByTestId('place-tab-memo').click()
  for (const text of ['스탬프 받기', '주차장이 좁다']) {
    await page.getByTestId('memo-edit').click()
    await page.getByTestId('memo-input').fill(text)
    await page.getByTestId('memo-save').click()
    await expect(page.getByTestId('memo-text')).toHaveText(text)
  }
  const hidden = page.getByRole('switch', { name: '추천에서 빼기' })
  await hidden.click()
  await expect(hidden).toHaveAttribute('aria-checked', 'true')
  await page.reload()
  await expect(hidden).toHaveAttribute('aria-checked', 'true')
  await page.getByTestId('place-tab-memo').click()
  await expect(page.getByTestId('memo-text')).toHaveText('주차장이 좁다')
  await expectContractClean(request)
})

test('링크로 찾은 장소를 바로 저장하고, 다녀온 곳은 방문 기록으로 잇는다', async ({
  page,
  request,
}, info) => {
  await login(page)
  await openList(page)
  await page.goto('/places?add=1')
  await expect(page.getByTestId('register-place')).toBeVisible()
  await expect(page).toHaveURL(/\/places$/)
  // 화면 캡처는 아직 받지 않는다
  await expect(page.getByRole('dialog').locator('input[type=file]')).toHaveCount(0)
  await page.getByTestId('register-input').fill('https://maps.app.goo.gl/mock-catalog')
  await page.getByTestId('register-find').click()
  await expect(page.getByTestId('candidate')).toHaveCount(1)
  await shot(page, info, 'places-register')
  await page.getByTestId('candidate').click()
  await expect(toast(page, '찜한 곳에 저장했습니다.')).toBeVisible()
  await expect(page.getByTestId('place-name')).toHaveText('뒷골목 바 램프')
  await expect(page.getByTestId('place-wish')).toHaveText('찜 해제')

  // 뒤로 가도 등록 창이 다시 열리지 않는다
  await page.goBack()
  await expect(page.getByTestId('register-place')).toHaveCount(0)

  await page.goto('/places?add=1')
  await page.getByTestId('register-target-visit').click()
  await page.getByTestId('register-input').fill('작은새')
  await page.getByTestId('register-find').click()
  await page.getByTestId('candidate').click()
  await page.getByTestId('visit-save').click()
  await expect(page.getByTestId('stars-input')).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(page.getByTestId('visit-card')).toHaveCount(1)
  await expectContractClean(request)
})

test('Google에만 있는 장소는 이름과 핀을 확인한 뒤 저장한다', async ({ page, request }, info) => {
  await login(page)
  await page.goto('/places?add=1')
  await page.getByTestId('register-input').fill('https://maps.app.goo.gl/mock-google')
  await page.getByTestId('register-find').click()
  await expect(
    page.getByTestId('outside-candidates').getByTestId('attribution-google'),
  ).toBeVisible()
  await page.getByTestId('candidate').click()
  await expect(page.getByTestId('google-reference')).toContainText('새벽 등대 카페')
  await expect(page.getByTestId('confirm-name')).toHaveValue('')
  await page.getByTestId('confirm-name').fill('시험 등대 찻집')
  await page.getByTestId('confirm-category').selectOption('cafe')
  await expect(page.getByTestId('confirm-pin')).toBeDisabled()
  // 현재 위치는 playwright.config.ts의 좌표이다
  await page.getByTestId('pin-here').click()
  await expect(page.getByTestId('pin-map')).toHaveAttribute('data-lat', '35.6905')
  await page.getByTestId('pin-map').click({ position: { x: 40, y: 40 } })
  await expect(page.getByTestId('confirm-save')).toBeDisabled()
  await page.getByTestId('confirm-pin').check()
  await shot(page, info, 'places-confirm')
  // 브라우저가 보낸 본문을 돌려주지 않아 저장된 값으로 확인한다. 보낸 필드는 단위 시험이 본다
  const saved = page.waitForResponse(
    (r) => r.request().method() === 'POST' && /\/places$/.test(r.url()),
  )
  await page.getByTestId('confirm-save').click()
  expect(await (await saved).json()).toMatchObject({
    source: 'user',
    name: { original: '시험 등대 찻집' },
    country_code: 'JP',
    google_place_id: 'ChIJmock-lighthouse-01',
    address: null,
    phone: null,
  })
  await expect(page.getByTestId('place-name')).toHaveText('시험 등대 찻집')

  // 찾은 곳이 없어도 직접 등록할 수 있다
  await page.goto('/places?add=1')
  await page.getByTestId('register-input').fill('아무 데도 없는 가게')
  await page.getByTestId('register-find').click()
  await page.getByTestId('register-manual').click()
  await expect(page.getByTestId('confirm-name')).toHaveValue('아무 데도 없는 가게')
  await expectContractClean(request)
})

test('외부 자료는 출처와 함께 보이고, 없으면 구역을 숨긴다. 금액 숨김을 따른다', async ({
  page,
  request,
}, info) => {
  const minato = await placeId(request, '食堂みなと')
  await login(page)
  await openDetail(page, minato)
  const google = page.getByTestId('place-google')
  await expect(google.getByTestId('attribution-google')).toHaveText('Google Maps')
  await expect(google.getByTestId('attribution-google')).toHaveAttribute('translate', 'no')
  await expect(google.getByTestId('attribution-photo')).toHaveCount(2)
  await expect(
    page.getByTestId('place-hotpepper').getByTestId('attribution-hotpepper'),
  ).toBeVisible()
  await expect(page.getByTestId('place-facts')).toContainText('한 사람')
  await expect(page.getByTestId('place-facts')).toContainText(/\d엔/)
  await shot(page, info, 'places-detail', { fullPage: true })

  // 상대의 개인 지출은 금액도 거래도 보이지 않는다
  await openDetail(page, await placeId(request, '月見雑貨店'))
  await page.getByTestId('place-tab-visits').click()
  await expect(page.getByTestId('visit-card')).toHaveCount(1)
  await expect(page.getByTestId('place-spending')).toHaveCount(0)
  await expect(page.getByTestId('place-detail')).not.toContainText(/\d엔/)

  await page.evaluate(() => localStorage.setItem('journey:hide-amounts', '1'))
  await mockDiscover(request, { google_exhausted: true })
  await page.goto('/ledger')
  await page.getByTestId('ledger-spent').click()
  await expect(page.getByTestId('ledger-spent')).toContainText('•••••')
  await openDetail(page, minato)
  await expect(google).toHaveCount(0)
  await expect(page.getByTestId('place-facts')).toContainText('한 사람 •••••')
  for (const tab of ['dishes', 'visits']) {
    await page.getByTestId(`place-tab-${tab}`).click()
    await expect(page.getByTestId('place-detail')).not.toContainText(/\d(엔|원)/)
  }
  await expectContractClean(request)
})

/** 두 사람이 적었거나 영수증에서 읽은 글. 화면 언어와 관계없이 그대로 보인다 */
const USER_TEXT = [
  'alias',
  'memo',
  'tags',
  'cuisine',
  'note',
  'comment',
  'reason',
  'merchant_name',
  'ai_caption',
]
const HANGUL = /[\u1100-\u11ff\u3130-\u318f\uac00-\ud7af]/

/** 응답에서 사용자가 적은 글만 모은다. 지역 이름과 Google의 영업시간은 넣지 않는다 */
function collect(value: unknown, into: Set<string>, mine = false): void {
  if (typeof value === 'string') {
    if (mine && HANGUL.test(value)) into.add(value)
  } else if (Array.isArray(value)) value.forEach((v) => collect(v, into, mine))
  else if (value && typeof value === 'object')
    for (const [k, v] of Object.entries(value)) collect(v, into, USER_TEXT.includes(k))
}

/** 글자와 `aria-label`, `title`, `placeholder`, `alt`, SVG의 `title`을 모두 읽는다 */
const texts = (page: Page) =>
  page.evaluate(() => {
    const out: string[] = []
    for (const root of document.querySelectorAll('header, #main-content, nav, [role=dialog]')) {
      const walk = document.createTreeWalker(root, NodeFilter.SHOW_TEXT)
      while (walk.nextNode()) out.push(walk.currentNode.textContent ?? '')
      for (const el of root.querySelectorAll('*'))
        for (const a of ['aria-label', 'title', 'placeholder', 'alt'])
          out.push(el.getAttribute(a) ?? '')
    }
    return out
  })

test('일본어 화면에 한글 문구가 없다', async ({ page, request }, info) => {
  const mine = new Set<string>()
  page.on('response', (r) => {
    if (/\/api\/v1\//.test(r.url()))
      r.json().then(
        (body) => collect(body, mine),
        () => {},
      )
  })
  const check = async (name: string) => {
    await page.waitForLoadState('networkidle')
    await noOverflow(page, name)
    const own = [...mine].sort((a, b) => b.length - a.length)
    const left = (await texts(page)).map((s) => own.reduce((acc, u) => acc.replaceAll(u, ''), s))
    expect(
      left.filter((s) => HANGUL.test(s)),
      name,
    ).toEqual([])
  }

  await page.addInitScript(() => localStorage.setItem('journey:lang', 'ja'))
  await login(page)
  await openList(page)
  await expect(page.locator('html')).toHaveAttribute('lang', 'ja')
  // 한국의 장소까지 모두 보인다
  await page.getByTestId('place-more').click()
  await expect.poll(() => page.getByTestId('place-row').count()).toBeGreaterThan(50)
  await check('목록')
  await shot(page, info, 'places-ja')

  for (const name of ['食堂みなと', '바람언덕 해변 산책로', '星くず科学館', '바다식당']) {
    await openDetail(page, await placeId(request, name))
    for (const tab of ['dishes', 'visits', 'photos', 'memo']) {
      await page.getByTestId(`place-tab-${tab}`).click()
      await check(`${name} ${tab}`)
    }
  }
  await openDetail(page, await placeId(request, '食堂みなと'))
  await page.getByTestId('place-visit').click()
  await check('방문 기록')
  await page.keyboard.press('Escape')
  await page.getByTestId('place-tab-visits').click()
  await page.getByTestId('visit-rate').first().click()
  await check('평가')

  await page.goto('/places?add=1')
  await page.getByTestId('register-input').fill('https://maps.app.goo.gl/mock-google')
  await page.getByTestId('register-find').click()
  await page.getByTestId('candidate').click()
  await expect(page.getByTestId('confirm-place')).toBeVisible()
  await check('등록')
  await expectContractClean(request)
})

test('어두운 화면과 320px에서도 넘치지 않고 오류가 없다', async ({ page, request }, info) => {
  const errors = watchErrors(page)
  const minato = await placeId(request, '食堂みなと')
  await page.addInitScript(() => localStorage.setItem('journey:theme', 'dark'))
  await page.emulateMedia({ colorScheme: 'dark' })
  await login(page)
  for (const width of [page.viewportSize()!.width, 320]) {
    await page.setViewportSize({ width, height: 800 })
    await openList(page)
    await noOverflow(page, `목록 ${width}`)
    await shot(page, info, `places-dark-${width}`)
    await openDetail(page, minato)
    for (const tab of ['dishes', 'visits']) {
      await page.getByTestId(`place-tab-${tab}`).click()
      await noOverflow(page, `상세 ${tab} ${width}`)
      await shot(page, info, `places-dark-${tab}-${width}`, { fullPage: true })
    }
  }
  expect(errors).toEqual([])
  await expectContractClean(request)
})
