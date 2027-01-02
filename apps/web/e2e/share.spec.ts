import { expect, test, type Browser, type Page, type TestInfo } from '@playwright/test'
import {
  APP,
  expectContractClean,
  expectShareClean,
  expireShares,
  expireShareUrls,
  limitPublic,
  login,
  MOCK,
  mockApi,
  mockStats,
  ongoingTripId,
  resetMock,
  seedMedia,
  shot,
} from './helpers'
import { uuidv7 } from './mock-server/util'

/** 공유 링크: 로그인한 화면에서 만들고 중지하며, 로그인하지 않은 브라우저에서 연다 */
test.use({ launchOptions: { args: ['--disable-gpu'] } })

const HANGUL = /[\u1100-\u11ff\u3130-\u318f\uac00-\ud7af]/
const ENDED = '링크가 끝났거나 중지되었습니다.'
const PUBLIC = `${MOCK}/api/v1/public/shares/`

test.beforeEach(async ({ request }) => {
  await resetMock(request)
})

interface Visitor {
  page: Page
  requests: { url: string; headers: Record<string, string> }[]
  /** 공유 조회의 응답 원문 */
  bodies: string[]
  errors: string[]
  close: () => Promise<void>
}

/** 저장한 것이 없는 새 브라우저. 보낸 요청과 받은 공유 응답을 모두 적는다 */
async function visitor(browser: Browser, options: { locale?: string } = {}): Promise<Visitor> {
  const context = await browser.newContext(options)
  const page = await context.newPage()
  const v: Visitor = {
    page,
    requests: [],
    bodies: [],
    errors: [],
    close: () => context.close(),
  }
  page.on('request', (r) => v.requests.push({ url: r.url(), headers: r.headers() }))
  page.on('requestfinished', async (r) => {
    if (!r.url().startsWith(PUBLIC)) return
    const response = await r.response()
    if (response?.ok()) v.bodies.push(await response.text())
  })
  page.on('console', (m) => m.type() === 'error' && v.errors.push(m.text()))
  page.on('pageerror', (e) => v.errors.push(e.message))
  return v
}

/** 로그인 서버로 간 요청, 로그인 정보가 붙은 요청, 허용하지 않은 주소의 요청 */
function unexpectedRequests({ requests }: Visitor): string[] {
  const allowed = [`${APP}/s/`, `${APP}/assets/`, `${APP}/favicon`, PUBLIC, `${MOCK}/files/`]
  return requests
    .filter(
      (r) =>
        !allowed.some((a) => r.url.startsWith(a)) ||
        /realms|openid|oidc|keycloak|token=/i.test(r.url) ||
        r.headers.authorization ||
        r.headers.cookie,
    )
    .map((r) => r.url)
}

async function noOverflow(page: Page, name: string): Promise<void> {
  const over = await page.evaluate(
    () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
  )
  expect(over, `${name} 가로 넘침(px)`).toBeLessThanOrEqual(0)
}

type Media = Record<string, any>
const tripMedia = async (request: Parameters<typeof mockApi>[0], tripId: string) =>
  (await mockApi<{ items: Media[] }>(request, 'GET', `/media?tripId=${tripId}&limit=100`)).items

const shareTrip = async (
  request: Parameters<typeof mockApi>[0],
  tripId: string,
  options: object = {},
): Promise<{ id: string; url: string }> =>
  mockApi(request, 'POST', '/shares', {
    id: uuidv7(),
    kind: 'trip',
    trip_id: tripId,
    title: '가을 여행',
    ...options,
  })

/** 사진 3장과 동영상 1개가 든 앨범 */
async function makeAlbum(
  request: Parameters<typeof mockApi>[0],
  title: string,
): Promise<{ id: string; media: Media[] }> {
  const all = await tripMedia(request, await ongoingTripId(request))
  const media = [
    ...all.filter((m) => m.media_type === 'photo').slice(0, 3),
    ...all.filter((m) => m.media_type === 'video').slice(0, 1),
  ]
  const id = uuidv7()
  await mockApi(request, 'POST', '/albums', { id, title, media_ids: media.map((m) => m.id) })
  return { id, media }
}

/** 공유 응답에 나오면 안 되는 사진의 값 */
const mediaSecrets = (media: Media[]): string[] =>
  media
    .flatMap((m) => [
      m.sha256_hex,
      m.original_name,
      m.ai_caption,
      m.uploader_sub,
      m.place_label,
      m.trip_id,
      m.geom && String(m.geom.lat),
      m.geom && String(m.geom.lng),
    ])
    .filter(Boolean)

/** 밝은 화면과 어두운 화면, 폭 320px에서 가로 넘침을 확인하고 스크린숏을 남긴다 */
async function checkScreens(page: Page, info: TestInfo, name: string): Promise<void> {
  const size = page.viewportSize()!
  for (const theme of ['light', 'dark'] as const) {
    await page.evaluate((t) => (document.documentElement.dataset.theme = t), theme)
    for (const width of [size.width, 320]) {
      await page.setViewportSize({ width, height: size.height })
      await noOverflow(page, `${name} ${theme} ${width}px`)
      await shot(page, info, `share-${name}-${theme}-${width}`)
    }
  }
  await page.setViewportSize(size)
}

test('앨범 링크를 만들어 로그인 없이 열고, 중지하면 열리지 않는다', async ({
  page,
  context,
  browser,
  request,
}, info) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write'], { origin: APP })
  const { id, media } = await makeAlbum(request, '베스트 사진')
  await login(page)
  await page.goto(`/albums/${id}`)
  await page.getByTestId('album-share').click()
  const sheet = page.getByTestId('share-sheet')
  await expect(sheet.getByTestId('share-days')).toHaveValue('14')
  await expect(sheet.getByRole('switch')).toHaveCount(1)
  await expect(sheet.getByRole('switch', { name: '원본 허용' })).not.toBeChecked()
  await checkScreens(page, info, 'sheet')
  await sheet.getByTestId('share-create').click()

  const url = await sheet.getByTestId('share-url').inputValue()
  expect(url).toMatch(new RegExp(`^${APP}/s/[\\w-]{43}$`))
  await expect(sheet).toContainText('이 창을 닫으면 링크 주소를 다시 볼 수 없습니다')
  await sheet.getByTestId('share-copy').click()
  await expect(page.getByTestId('toast')).toContainText('복사했습니다')
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(url)
  await expect(sheet.getByTestId('share-link')).toHaveCount(1)
  await checkScreens(page, info, 'made')

  // 닫았다가 다시 열면 주소가 없고, 브라우저에도 남지 않는다
  const token = url.split('/').at(-1)!
  await page.getByRole('dialog').getByRole('button', { name: '닫기' }).click()
  await page.getByTestId('album-share').click()
  await expect(sheet.getByTestId('share-create')).toBeVisible()
  await expect(sheet.getByTestId('share-url')).toHaveCount(0)
  const kept = await page.evaluate(() =>
    JSON.stringify([{ ...localStorage }, { ...sessionStorage }, history.state, location.href]),
  )
  expect(kept).not.toContain(token)

  const before = (await mockStats(request)).oidc.authRequests.length
  const v = await visitor(browser)
  await v.page.goto(url)
  await expect(v.page.getByRole('heading', { level: 1 })).toHaveText('베스트 사진')
  await expect(v.page.getByTestId('share-item')).toHaveCount(4)
  await v.page.getByTestId('share-item').first().click()
  await expect(v.page.getByTestId('share-image')).toBeVisible()
  await expect(v.page.getByTestId('share-download')).toHaveCount(0)
  for (let i = 0; i < 3; i++) await v.page.getByTestId('share-next').click()
  await expect(v.page.getByTestId('share-video')).toBeVisible()
  await expect(v.page.getByTestId('share-position')).toHaveText('4 / 4')
  await v.page.goBack()
  await expect(v.page.getByTestId('share-viewer')).toHaveCount(0)
  await expect(v.page).toHaveURL(url)
  await expect.poll(() => v.bodies.length).toBe(1)
  await expectShareClean(request, v.bodies[0], mediaSecrets(media))
  expect(unexpectedRequests(v)).toEqual([])
  expect((await mockStats(request)).oidc.authRequests).toHaveLength(before)
  expect(await v.page.evaluate(() => localStorage.length + sessionStorage.length)).toBe(0)
  expect(await v.page.context().cookies()).toEqual([])
  expect(v.errors).toEqual([])
  await checkScreens(v.page, info, 'album')

  await sheet.getByTestId('share-stop').click()
  await page.getByTestId('confirm-ok').click()
  await expect(sheet.getByTestId('share-link')).toHaveCount(0)
  await v.page.reload()
  await expect(v.page.getByRole('alert')).toHaveText(ENDED)
  await expect(v.page.getByTestId('share-item')).toHaveCount(0)
  await checkScreens(v.page, info, 'ended')
  expect(unexpectedRequests(v)).toEqual([])
  await v.close()
  await expectContractClean(request)
})

test('여행 링크는 날짜별 카드 제목과 원본을 허용한 때에만 보인다', async ({
  page,
  browser,
  request,
}, info) => {
  const tripId = await ongoingTripId(request)
  const media = await tripMedia(request, tripId)
  const receipt = media.find((m) => m.media_type === 'photo')!
  const paid = (
    await mockApi<{ items: Media[] }>(request, 'GET', `/ledger/transactions?trip=${tripId}&limit=1`)
  ).items[0]
  await mockApi(request, 'PATCH', `/ledger/transactions/${paid.id}`, {
    version: paid.version,
    media_ids: [receipt.id],
  })
  const cards = (
    await mockApi<{ items: Media[] }>(request, 'GET', `/trips/${tripId}/cards?limit=100`)
  ).items
  const lodging = cards.filter((c) => c.category === 'lodging').map((c) => c.title as string)
  expect(lodging.length, '숙소 카드의 수').toBeGreaterThan(0)
  const secrets = [
    ...mediaSecrets(media),
    ...cards.flatMap((c) => [c.booking_ref, c.address]),
    ...lodging,
    ...[tripId, receipt.id, paid.id, 'KE2111', 'GB-88213', '128000'],
  ]
    .filter(Boolean)
    // 카드 제목은 공개하므로 같은 글자가 든 사진 설명은 비교하지 않는다
    .filter((x) => !cards.some((c) => c.category !== 'lodging' && c.title.includes(x)))

  await login(page)
  await page.goto(`/trips/${tripId}/gallery`)
  await page.getByTestId('gallery-share').click()
  const sheet = page.getByTestId('share-sheet')
  await expect(sheet).toContainText('숙소 외 일반 카드 제목에 적은 내용은 그대로 공개됩니다.')
  for (const name of ['일정 포함', '원본 허용']) {
    const option = sheet.getByRole('switch', { name })
    await expect(option).not.toBeChecked()
    await option.click()
    await expect(option).toBeChecked()
  }
  await checkScreens(page, info, 'trip-sheet')
  await sheet.getByTestId('share-create').click()
  const fullUrl = await sheet.getByTestId('share-url').inputValue()
  await expect(sheet.getByTestId('share-link')).toContainText('일정 포함 · 원본 허용')
  const v = await visitor(browser)
  await v.page.goto(fullUrl)
  await expect(v.page.getByTestId('share-day').first()).toBeVisible()
  await expect(v.page.getByText('시부야 스카이 전망')).toBeVisible()
  for (const name of lodging) await expect(v.page.getByText(name)).toHaveCount(0)
  await v.page
    .getByRole('button', { name: /^사진 열기/ })
    .first()
    .click()
  const original = await v.page.getByTestId('share-download').getAttribute('href')
  expect((await request.get(original!)).status()).toBe(200)
  await checkScreens(v.page, info, 'viewer')
  await v.page.getByTestId('share-close').click()
  await checkScreens(v.page, info, 'trip')
  await expect.poll(() => v.bodies.length).toBe(1)
  await expectShareClean(request, v.bodies[0], secrets)
  expect(unexpectedRequests(v)).toEqual([])
  expect(v.errors).toEqual([])
  await v.close()

  const plain = await shareTrip(request, tripId)
  const w = await visitor(browser)
  await w.page.goto(plain.url)
  await expect(w.page.getByTestId('share-item').first()).toBeVisible()
  await expect(w.page.getByTestId('share-cards')).toHaveCount(0)
  await w.page.getByTestId('share-item').first().click()
  await expect(w.page.getByTestId('share-viewer')).toBeVisible()
  await expect(w.page.getByTestId('share-download')).toHaveCount(0)
  await w.close()
  await expectContractClean(request)
})

test('일본어 브라우저에서는 일본어로 열리고 언어를 바꿀 수 있다', async ({
  browser,
  request,
}, info) => {
  const { id } = await makeAlbum(request, 'アルバム')
  const { url } = await mockApi<{ url: string }>(request, 'POST', '/shares', {
    id: uuidv7(),
    kind: 'album',
    album_id: id,
    title: '東京の写真',
    allow_original: true,
  })
  const v = await visitor(browser, { locale: 'ja-JP' })
  /** 화면에 보이는 글자와 화면 읽기의 이름을 모두 모은다 */
  const texts = () =>
    v.page.evaluate(() =>
      [
        document.title,
        document.body.innerText,
        ...[...document.querySelectorAll('[aria-label]')].map((e) => e.getAttribute('aria-label')),
      ].join('\n'),
    )
  await v.page.goto(url)
  await expect(v.page.getByTestId('share-item')).toHaveCount(4)
  await expect(v.page.locator('html')).toHaveAttribute('lang', 'ja')
  expect(await texts()).not.toMatch(HANGUL)
  await checkScreens(v.page, info, 'ja')
  await v.page.getByTestId('share-item').first().click()
  await expect(v.page.getByTestId('share-viewer')).toBeVisible()
  expect(await texts()).not.toMatch(HANGUL)
  await v.page.getByTestId('share-close').click()

  await v.page.getByTestId('share-lang-ko').click()
  await expect(v.page.locator('html')).toHaveAttribute('lang', 'ko')
  await expect(v.page.getByRole('button', { name: /^사진 열기/ }).first()).toBeVisible()
  await v.page.getByTestId('share-lang-ja').click()
  await expireShares(request)
  await v.page.reload()
  await expect(v.page.getByRole('alert')).toContainText('リンク')
  expect(await texts()).not.toMatch(HANGUL)
  await v.close()
})

test('빈 쪽이 와도 이어 받고, 스크롤하면 나머지 쪽을 읽는다', async ({ browser, request }) => {
  const tripId = await ongoingTripId(request)
  await seedMedia(request, { count: 250, days: 10, start: '2026-11-01', tripId })
  const { url } = await shareTrip(request, tripId)
  const v = await visitor(browser)
  // 첫 두 쪽은 공개할 수 없는 동영상만 있어 비어 있는 응답으로 바꾼다
  const cursors: (string | null)[] = []
  await v.page.route(`${PUBLIC}**`, async (route) => {
    const asked = new URL(route.request().url())
    const cursor = asked.searchParams.get('cursor')
    cursors.push(cursor)
    if (cursor === 'empty-2') {
      asked.searchParams.delete('cursor')
      return route.fulfill({ response: await route.fetch({ url: asked.href }) })
    }
    if (cursor !== null && cursor !== 'empty-1') return route.continue()
    const response = await route.fetch({
      url: `${asked.origin}${asked.pathname}?limit=100`,
    })
    const nextCursor = cursor === null ? 'empty-1' : 'empty-2'
    return route.fulfill({
      response,
      json: { ...(await response.json()), items: [], nextCursor },
    })
  })
  await v.page.goto(url)
  await expect(v.page.getByTestId('share-item').first()).toBeVisible()
  expect(cursors.slice(0, 3)).toEqual([null, 'empty-1', 'empty-2'])
  const total = await request.get(`${PUBLIC}${url.split('/').at(-1)}?limit=100`)
  const ids = new Set((await total.json()).items.map((m: Media) => m.id))
  expect(ids.size).toBe(100)

  await expect
    .poll(
      async () => {
        await v.page.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight))
        return v.page.getByTestId('share-item').count()
      },
      { timeout: 30_000 },
    )
    .toBeGreaterThanOrEqual(250)
  expect(new Set(cursors).size, '같은 쪽을 두 번 읽지 않는다').toBe(cursors.length)
  expect(v.errors).toEqual([])
  await v.close()
})

test('사진 주소가 만료되면 다시 받고, 요청이 많으면 기다리라고 알린다', async ({
  browser,
  request,
}) => {
  const { id } = await makeAlbum(request, '앨범')
  const share = { kind: 'album', album_id: id, title: '앨범' }
  const made = await mockApi<{ id: string; url: string }>(request, 'POST', '/shares', {
    id: uuidv7(),
    ...share,
  })
  const v = await visitor(browser)
  const calls = () => v.requests.filter((r) => r.url.startsWith(PUBLIC)).length

  await limitPublic(request, 0)
  await v.page.goto(made.url)
  await expect(v.page.getByRole('alert')).toContainText('1분쯤 뒤에 다시 시도해 주세요')
  await limitPublic(request, null)
  await v.page.getByRole('button', { name: '다시 시도' }).click()
  await expect(v.page.getByTestId('share-item')).toHaveCount(4)
  await expect(v.page.getByRole('alert')).toHaveCount(0)
  expect(calls()).toBe(2)

  await expireShareUrls(request)
  await v.page.getByTestId('share-item').nth(1).click()
  const shown = v.page.getByTestId('share-image')
  await expect
    .poll(() => shown.evaluate((img: HTMLImageElement) => img.complete && img.naturalWidth))
    .toBeGreaterThan(0)
  expect(calls(), '그 쪽만 한 번 다시 읽는다').toBe(3)
  await v.close()

  // 화면을 연 채로 중지하면 주소가 만료된 뒤 사진을 지운다
  const w = await visitor(browser)
  await w.page.goto(made.url)
  await expect(w.page.getByTestId('share-item')).toHaveCount(4)
  await mockApi(request, 'DELETE', `/shares/${made.id}`)
  await expireShareUrls(request)
  await w.page.getByTestId('share-item').first().click()
  await expect(w.page.getByTestId('share-ended')).toHaveText(ENDED)
  await expect(w.page.getByTestId('share-viewer')).toHaveCount(0)
  await expect(w.page.getByTestId('share-item')).toHaveCount(0)
  await w.close()
})
