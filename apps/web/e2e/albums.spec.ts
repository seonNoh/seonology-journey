import { expect, test, type APIRequestContext, type Page } from '@playwright/test'
import { expectContractClean, login, mockApi, mockIds, resetMock, seedMedia, shot } from './helpers'

/**
 * 5단계 앨범: 만들기, 사진 추가, 순서와 표지, 빼기, 이름 변경, 삭제. 지도의 묶음과 거래에 연결한 사진.
 */
test.use({ launchOptions: { args: ['--disable-gpu'] } })

test.beforeEach(async ({ request }) => {
  await resetMock(request)
})

interface Item {
  id: string
  version: number
  media_type: string
}

const toast = (page: Page, text: string) => page.getByTestId('toast').filter({ hasText: text })
/** 새로고침 뒤에는 로그인 확인으로 화면이 한 번 더 바뀌므로 읽기에 실패해도 다시 읽는다 */
const expectIds = (page: Page, ids: string[]) =>
  expect(async () => {
    const shown = await page
      .getByTestId('album-photo')
      .evaluateAll((els) => els.map((el) => (el as HTMLElement).dataset.mediaId))
    expect(shown).toEqual(ids)
  }).toPass({ timeout: 15_000 })
const photo = (page: Page, id: string) =>
  page.locator(`[data-testid="album-photo"][data-media-id="${id}"]`).getByRole('button')

async function photosOf(request: APIRequestContext, tripId: string): Promise<Item[]> {
  const page = await mockApi<{ items: Item[] }>(request, 'GET', `/media?tripId=${tripId}&limit=100`)
  return page.items.filter((m) => m.media_type !== 'voucher')
}

async function completedTrip(request: APIRequestContext) {
  return (await mockIds(request)).trips.find((x) => x.status === 'completed')!
}

async function noOverflow(page: Page): Promise<void> {
  const over = await page.evaluate(
    () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
  )
  expect(over, '가로 넘침(px)').toBeLessThanOrEqual(0)
}

function watchErrors(page: Page): string[] {
  const errors: string[] = []
  page.on('pageerror', (e) => errors.push(e.message))
  page.on('console', (m) => {
    if (m.type() === 'error') errors.push(m.text())
  })
  return errors
}

test('앨범을 만들고 사진을 넣어 순서와 표지를 바꾸고 삭제한다', async ({ page, request }, info) => {
  const errors = watchErrors(page)
  const trip = await completedTrip(request)
  const all = await photosOf(request, trip.id)
  const [a, b, c] = all.map((m) => m.id) as [string, string, string]
  await login(page)
  await page.goto('/albums')
  await expect(page.getByText('앨범이 없습니다')).toBeVisible()

  await page.getByTestId('album-new').click()
  await expect(page.getByTestId('album-save')).toBeDisabled()
  await page.getByTestId('album-title-input').fill('가을 모음')
  await page.getByTestId('album-trip').selectOption(trip.id)
  await page.getByTestId('album-save').click()
  await expect(page).toHaveURL(/\/albums\/[0-9a-f-]{36}$/)
  await expect(page.getByTestId('album-title')).toHaveText('가을 모음')
  const url = page.url()

  // 사진 추가. 앨범의 여행이 먼저 골라져 있다
  await page.getByTestId('album-add').click()
  await expect(page.getByTestId('add-photos-trip')).toHaveValue(trip.id)
  for (const id of [a, b, c])
    await page.locator(`[data-testid="add-photo"][data-media-id="${id}"]`).click()
  await shot(page, info, 'album-add-photos')
  await page.getByTestId('add-photos-save').click()
  await expect(toast(page, '사진 3장을 앨범에 추가했습니다')).toBeVisible()
  await expectIds(page, [a, b, c])
  await page.reload()
  await expectIds(page, [a, b, c])
  await noOverflow(page)
  await shot(page, info, 'album')

  // 이미 넣은 사진은 다시 고를 수 없다
  await page.getByTestId('album-add').click()
  await expect(page.locator(`[data-testid="add-photo"][data-media-id="${a}"]`)).toBeDisabled()
  await page.getByRole('button', { name: '닫기' }).click()

  // 버튼으로 옮긴다
  await page.getByTestId('album-edit').click()
  await photo(page, a).click()
  await expect(page.getByTestId('album-forward')).toBeDisabled()
  await page.getByTestId('album-backward').click()
  await expectIds(page, [b, a, c])
  await page.reload()
  await expectIds(page, [b, a, c])

  // 끌어서 옮긴다
  await page.getByTestId('album-edit').click()
  const from = (await photo(page, c).boundingBox())!
  const to = (await photo(page, b).boundingBox())!
  await page.mouse.move(from.x + from.width / 2, from.y + from.height / 2)
  await page.mouse.down()
  await page.mouse.move(to.x + to.width / 2, to.y + to.height / 2, { steps: 12 })
  await page.mouse.up()
  await expectIds(page, [c, b, a])
  await expect(photo(page, c)).toHaveAttribute('aria-pressed', 'false')
  await page.reload()
  await expectIds(page, [c, b, a])

  // 표지와 빼기
  await page.getByTestId('album-edit').click()
  await photo(page, b).click()
  await shot(page, info, 'album-edit')
  await noOverflow(page)
  await page.getByTestId('album-set-cover').click()
  await expect(toast(page, '표지를 바꿨습니다')).toBeVisible()
  await expect(photo(page, b)).toHaveAccessibleName(/표지/)
  await photo(page, c).click()
  await page.getByTestId('album-take-out').click()
  await expectIds(page, [b, a])
  await page.getByTestId('album-edit-done').click()
  await page.reload()
  await expectIds(page, [b, a])
  await expect(photo(page, b)).toHaveAccessibleName(/표지/)

  // 이름
  await page.getByTestId('album-rename').click()
  await page.getByTestId('album-title-input').fill('겨울 모음')
  await page.getByTestId('album-save').click()
  await expect(page.getByTestId('album-title')).toHaveText('겨울 모음')

  // 목록
  await page.goto('/albums')
  const card = page.getByTestId('album-card')
  await expect(card).toContainText('겨울 모음')
  await expect(card).toContainText('2장')
  await expect(card.getByTestId('album-cover')).toBeVisible()
  await shot(page, info, 'albums')
  await noOverflow(page)

  // 삭제해도 사진은 남는다
  await page.goto(url)
  await page.getByTestId('album-delete').click()
  await page.getByTestId('confirm-ok').click()
  await expect(page).toHaveURL(/\/albums$/)
  await expect(page.getByText('앨범이 없습니다')).toBeVisible()
  await page.reload()
  await expect(page.getByText('앨범이 없습니다')).toBeVisible()
  expect(await photosOf(request, trip.id)).toHaveLength(all.length)
  await page.goto(url)
  await expect(page.getByText('앨범을 찾을 수 없습니다')).toBeVisible()
  expect(errors).toEqual([])
  await expectContractClean(request)
})

test('일본어와 320px에서 넘치지 않고, 공유와 내려받기 시트가 열린다', async ({
  page,
  request,
}, info) => {
  const trip = await completedTrip(request)
  const items = await photosOf(request, trip.id)
  const { id } = await mockApi(request, 'POST', '/albums', {
    id: '01900000-0000-7000-8000-000000000001',
    title: '京都',
    trip_id: null,
    media_ids: items.slice(0, 5).map((m) => m.id),
  })
  await login(page)
  await page.goto(`/albums/${id}`)
  for (const button of ['album-share', 'album-download']) {
    await page.getByTestId(button).click()
    await expect(page.getByRole('dialog')).toBeVisible()
    await page.keyboard.press('Escape')
    await expect(page.getByRole('dialog')).toHaveCount(0)
    // 시트가 쌓은 방문 기록을 되돌리는 중에 주소를 옮기면 그 이동이 취소된다
    await page.waitForFunction(() => !window.history.state?.journeyLayer)
  }
  await page.goto('/settings')
  await page.getByText('日本語').first().click()
  await expect(page.locator('html')).toHaveAttribute('lang', 'ja')
  if (info.project.name === 'mobile') await page.setViewportSize({ width: 320, height: 700 })
  for (const path of ['/albums', `/albums/${id}`]) {
    await page.goto(path)
    await expect(page.getByText('京都').last()).toBeVisible()
    await noOverflow(page)
    // 여행 이름처럼 사용자가 쓴 글은 제외하고 화면의 문구만 본다
    const text = await page.locator('main').innerText()
    expect(text).not.toMatch(/[가-힣]/)
  }
  await page.getByTestId('album-edit').click()
  await photo(page, items[0]!.id).click()
  await noOverflow(page)
  await shot(page, info, 'album-ja')
  await expectContractClean(request)
})

test('지도를 움직이면 그 범위의 묶음을 다시 읽고, 묶음을 누르면 확대한다', async ({
  page,
  request,
}, info) => {
  const trip = await completedTrip(request)
  await seedMedia(request, { count: 300, days: 30, tripId: trip.id })
  const queries: URLSearchParams[] = []
  page.on('request', (r) => {
    const u = new URL(r.url())
    if (u.pathname === '/api/v1/media/map' && r.method() === 'GET') queries.push(u.searchParams)
  })
  await login(page)
  await page.goto(`/trips/${trip.id}/gallery?axis=place`)
  const map = page.getByTestId('media-map').getByTestId('map')
  await expect(map).toBeVisible()
  await expect.poll(() => queries.length).toBeGreaterThanOrEqual(2)
  expect(queries[0]!.get('bbox')).toBe('-180.00000,-85.00000,180.00000,85.00000')
  expect(queries.every((q) => q.get('trip') === trip.id)).toBe(true)
  await shot(page, info, 'media-map')

  // 도쿄로 옮긴다
  const move = (view: object) =>
    map.evaluate(
      (el, detail) => el.dispatchEvent(new CustomEvent('mock-map:view', { detail })),
      view,
    )
  await move({ west: 139.5, south: 35.5, east: 140, north: 35.9, zoom: 8 })
  await expect.poll(() => queries.at(-1)!.get('bbox')).toBe('139.49990,35.49990,140.00010,35.90010')
  expect(queries.at(-1)!.get('zoom')).toBe('8')
  const cluster = map.getByRole('button', { name: /사진 \d+장/ }).first()
  await expect(cluster).toBeVisible()

  const before = queries.length
  await cluster.dispatchEvent('click')
  await expect.poll(() => queries.length).toBe(before + 1)
  expect(queries.at(-1)!.get('zoom')).toBe('10')

  // 사진이 없는 범위
  await move({ west: -60, south: -40, east: -50, north: -30, zoom: 5 })
  await expect(page.getByTestId('media-map-empty')).toBeVisible()
  await expect(map).toHaveAttribute('data-marker-count', '0')
  await expectContractClean(request)
})

test('거래 상세에 연결한 사진이 보이고 누르면 사진으로 간다', async ({ page, request }, info) => {
  const trip = await completedTrip(request)
  const [first] = await photosOf(request, trip.id)
  const { items } = await mockApi<{
    items: { id: string; type: string; version: number; media_ids: string[] }[]
  }>(request, 'GET', '/ledger/transactions?limit=20')
  const tx = items.find((x) => x.type === 'expense' && x.media_ids.length === 0)!
  await mockApi(request, 'PATCH', `/ledger/transactions/${tx.id}`, {
    version: tx.version,
    media_ids: [first!.id],
  })
  await login(page)
  await page.goto(`/ledger/${tx.id}`)
  await expect(page.getByTestId('detail-photo')).toHaveCount(1)
  await page.getByTestId('detail-photos').scrollIntoViewIfNeeded()
  await shot(page, info, 'transaction-photos')
  await page.getByTestId('detail-photo').click()
  await expect(page).toHaveURL(new RegExp(`/media/${first!.id}$`))
  await expectContractClean(request)
})

test('사진에 지출을 연결하고 끊는다. 다른 사진의 연결은 남는다', async ({
  page,
  request,
}, info) => {
  const trip = await completedTrip(request)
  const [first, second] = await photosOf(request, trip.id)
  type Tx = {
    id: string
    type: string
    version: number
    merchant_name: string
    media_ids: string[]
  }
  const { items } = await mockApi<{ items: Tx[] }>(request, 'GET', '/ledger/transactions?limit=50')
  const tx = items.find((x) => x.type === 'expense' && x.merchant_name && !x.media_ids.length)!
  await mockApi(request, 'PATCH', `/ledger/transactions/${tx.id}`, {
    version: tx.version,
    media_ids: [second!.id],
  })
  const saved = async () =>
    (await mockApi<Tx>(request, 'GET', `/ledger/transactions/${tx.id}`)).media_ids
  await login(page)
  await page.goto(`/media/${first!.id}`)
  const link = page.getByTestId('media-link')
  await link.click()
  await expect(page.getByTestId('link-sheet')).toBeVisible()
  await page.getByTestId('link-search').fill(tx.merchant_name)
  await page.getByTestId('link-search').press('Enter')
  const row = page.locator(`[data-testid="link-row"][data-transaction-id="${tx.id}"]`)
  await row.getByRole('checkbox').click()
  await expect(toast(page, '지출을 연결했습니다')).toBeVisible()
  expect(await saved()).toEqual([second!.id, first!.id])
  await expect(page.getByTestId('link-linked')).toBeVisible()
  await shot(page, info, 'link-transaction')
  await page.getByTestId('link-linked').getByRole('checkbox').click()
  await expect(toast(page, '지출 연결을 해제했습니다')).toBeVisible()
  expect(await saved()).toEqual([second!.id])
  await expectContractClean(request)
})
