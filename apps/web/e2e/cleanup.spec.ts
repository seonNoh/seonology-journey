import { expect, test, type APIRequestContext, type Page } from '@playwright/test'
import { expectContractClean, login, mockApi, mockIds, resetMock, seedMedia, shot } from './helpers'

/** 5단계 정리할 사진과 사진 휴지통 */
test.use({ launchOptions: { args: ['--disable-gpu'] } })

test.beforeEach(async ({ request }) => {
  await resetMock(request)
})

interface Item {
  id: string
  version: number
  is_favorite: boolean
  media_type: string
}
interface Group {
  kind: string
  media_ids: string[]
  keep_ids: string[]
  items: Item[]
}

const toast = (page: Page, text: string) => page.getByTestId('toast').filter({ hasText: text })
const groupsOf = async (request: APIRequestContext, tripId: string) =>
  (await mockApi<{ items: Group[] }>(request, 'GET', `/media/cleanup?trip=${tripId}&limit=100`))
    .items
const item = (page: Page, id: string) =>
  page.locator(`[data-testid="cleanup-item"][data-media-id="${id}"]`)
const card = (page: Page, id: string) =>
  page.getByTestId('cleanup-group').filter({ has: page.locator(`[data-media-id="${id}"]`) })
const trashed = async (request: APIRequestContext) =>
  (await mockApi<{ items: Item[] }>(request, 'GET', '/media?deleted=true&limit=100')).items.map(
    (m) => m.id,
  )

async function seeded(request: APIRequestContext): Promise<string> {
  const trip = (await mockIds(request)).trips.find((x) => x.status === 'completed')!
  await seedMedia(request, { count: 240, days: 30, tripId: trip.id })
  return trip.id
}

async function noOverflow(page: Page): Promise<void> {
  const over = await page.evaluate(
    () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
  )
  expect(over, '가로 넘침(px)').toBeLessThanOrEqual(0)
}

test('대표만 남기면 즐겨찾기는 남고 나머지만 휴지통으로 간다', async ({ page, request }, info) => {
  const tripId = await seeded(request)
  const burst = (await groupsOf(request, tripId)).find(
    (g) => g.kind === 'burst' && g.items.length >= 3 && g.items.every((m) => !m.is_favorite),
  )!
  const primary = burst.keep_ids[0]!
  const [fav, ...others] = burst.items.filter((m) => m.id !== primary)
  await mockApi(request, 'PATCH', `/media/${fav!.id}`, {
    version: fav!.version,
    is_favorite: true,
  })
  const gone = others.map((m) => m.id)

  await login(page)
  await page.goto(`/trips/${tripId}/gallery/cleanup`)
  const box = card(page, primary)
  await expect(box).toBeVisible()
  await expect(item(page, fav!.id)).toBeDisabled()
  await expect(item(page, fav!.id)).toHaveAttribute('aria-pressed', 'false')
  await expect(item(page, primary)).toHaveAttribute('aria-pressed', 'false')
  for (const id of gone) await expect(item(page, id)).toHaveAttribute('aria-pressed', 'true')
  await expect(box.getByTestId('cleanup-summary')).toContainText(
    `${burst.items.length}장 중 2장 남김`,
  )
  await noOverflow(page)
  await box.scrollIntoViewIfNeeded()
  await shot(page, info, 'cleanup')

  // 취소하면 그대로이다
  await box.getByTestId('cleanup-run').click()
  await expect(page.getByTestId('confirm-dialog')).toContainText(`${gone.length}장을 휴지통으로`)
  await shot(page, info, 'cleanup-confirm')
  await page.getByTestId('confirm-cancel').click()
  expect(await trashed(request)).toEqual([])

  await box.getByTestId('cleanup-run').click()
  await page.getByTestId('confirm-ok').click()
  await expect(toast(page, `${gone.length}장을 휴지통으로 옮겼습니다`)).toBeVisible()
  await expect(item(page, primary)).toHaveCount(0)
  expect((await trashed(request)).sort()).toEqual([...gone].sort())

  // 되돌리면 묶음이 다시 나온다
  await toast(page, '휴지통으로 옮겼습니다').getByTestId('toast-action').click()
  await expect(toast(page, `${gone.length}장을 복원했습니다`)).toBeVisible()
  await expect(item(page, primary)).toBeVisible()
  expect(await trashed(request)).toEqual([])

  await card(page, primary).getByTestId('cleanup-run').click()
  await page.getByTestId('confirm-ok').click()
  await expect(item(page, primary)).toHaveCount(0)
  await page.reload()
  await expect(page.getByTestId('cleanup-group').first()).toBeVisible()
  await expect(item(page, primary)).toHaveCount(0)
  for (const id of [primary, fav!.id])
    expect((await mockApi(request, 'GET', `/media/${id}`)).deleted_at).toBeNull()
  await expectContractClean(request)
})

test('흔들린 사진과 큰 동영상은 고른 것만 지운다', async ({ page, request }, info) => {
  const tripId = await seeded(request)
  const groups = await groupsOf(request, tripId)
  expect(new Set(groups.map((g) => g.kind))).toEqual(
    new Set(['burst', 'duplicate', 'blurry', 'large_video']),
  )
  const videos = groups.find((g) => g.kind === 'large_video')!
  const target = videos.items.find((m) => !m.is_favorite)!
  await login(page)
  await page.goto(`/trips/${tripId}/gallery/cleanup`)
  await expect(page.getByTestId('cleanup-group').first()).toBeVisible()
  for (const kind of ['duplicate', 'blurry', 'large_video'])
    await expect(page.locator(`[data-kind="${kind}"]`).first()).toBeAttached()
  const box = page.locator('[data-kind="large_video"]')
  await box.scrollIntoViewIfNeeded()
  await expect(box.getByTestId('cleanup-run')).toBeDisabled()
  await expect(box).toContainText('900MB')
  await item(page, target.id).click()
  await expect(box.getByTestId('cleanup-summary')).toContainText('900MB 줄어듦')
  await shot(page, info, 'cleanup-large-video')
  await box.getByTestId('cleanup-run').click()
  await page.getByTestId('confirm-ok').click()
  await expect(toast(page, '1장을 휴지통으로 옮겼습니다')).toBeVisible()
  expect(await trashed(request)).toEqual([target.id])
  await expectContractClean(request)
})

test('사진 휴지통에서 복원하면 새로 고치지 않아도 앨범에 다시 나온다', async ({
  page,
  request,
}, info) => {
  const trip = (await mockIds(request)).trips.find((x) => x.status === 'completed')!
  const { items } = await mockApi<{ items: Item[] }>(
    request,
    'GET',
    `/media?tripId=${trip.id}&mediaType=photo&limit=3`,
  )
  const ids = items.map((m) => m.id)
  const album = await mockApi(request, 'POST', '/albums', {
    id: '01900000-0000-7000-8000-000000000002',
    title: '복원 시험',
    trip_id: trip.id,
    media_ids: ids,
  })
  const photos = page.getByTestId('album-photo')
  /** 화면을 다시 받지 않고 주소만 옮긴다. 이 화면에서 숨긴 사진의 기록이 남아 있어야 한다 */
  const go = (path: string) =>
    page.evaluate((to) => {
      window.history.pushState(null, '', to)
      window.dispatchEvent(new PopStateEvent('popstate', { state: null }))
    }, path)

  await login(page)
  await go(`/albums/${album.id}`)
  await expect(photos).toHaveCount(3)
  await photos.nth(1).getByRole('button').click()
  await page.getByTestId('lightbox-delete').click()
  await page.getByTestId('lightbox-close').click()
  await expect(photos).toHaveCount(2)
  // 되돌리기를 기다리는 5초가 지나야 서버로 간다
  await expect.poll(() => trashed(request), { timeout: 15_000 }).toEqual([ids[1]])

  await go('/settings')
  const bin = page.getByTestId('media-bin')
  await bin.scrollIntoViewIfNeeded()
  await expect(bin.getByTestId('media-bin-item')).toHaveCount(1)
  await expect(bin).toContainText('30일 남음')
  await expect(bin.getByTestId('media-bin-restore')).toBeDisabled()
  await bin.getByTestId('media-bin-item').click()
  await shot(page, info, 'media-bin')
  await noOverflow(page)
  await bin.getByTestId('media-bin-restore').click()
  await expect(toast(page, '1장을 복원했습니다')).toBeVisible()
  await expect(page.getByTestId('media-bin-empty')).toBeVisible()

  await go(`/albums/${album.id}`)
  await expect(photos).toHaveCount(3)
  await expect(photos.nth(1)).toHaveAttribute('data-media-id', ids[1]!)
  await page.reload()
  await expect(photos).toHaveCount(3)
  await expectContractClean(request)
})
