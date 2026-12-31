import { expect, test, type Page } from '@playwright/test'
import { dragToDay, expectContractClean, login, openTrips, resetMock } from './helpers'

/**
 * 좁은 화면에서 카드를 일차 칸에 끌어 놓기. 일자 스트립이 가로로 넘치고 화면 위에 고정되는 배치라
 * 끄는 동안의 자동 스크롤이 놓는 칸을 바꾸면 안 된다.
 */
test.use({ viewport: { width: 390, height: 844 } })

test.beforeEach(async ({ request }) => {
  await resetMock(request)
})

const isoDate = (offsetDays: number) =>
  new Date(Date.now() + offsetDays * 86_400_000).toISOString().slice(0, 10)

/** 4일짜리 여정에 후보 카드를 넣고 `미배정 후보`를 연다. 스트립은 오른쪽 끝까지 밀린다 */
async function openPool(page: Page, cards: number) {
  await login(page, 'x509')
  await openTrips(page)
  await page.getByTestId('new-trip').click()
  await page.getByTestId('t-title').fill('끌어 놓기 시험')
  await page.getByTestId('t-start').fill(isoDate(30))
  await page.getByTestId('t-end').fill(isoDate(33))
  await page.getByTestId('t-country-JP').click()
  await page.getByTestId('trip-save').click()
  await expect(page.getByTestId('day-4')).toBeVisible()
  for (let i = 1; i <= cards; i++) {
    await page.getByTestId('add-card').click()
    await page.getByTestId('add-visit_candidate').click()
    await page.getByTestId('f-title').fill(`후보 ${i}`)
    await page.getByTestId('card-save').click()
    await expect(page.getByTestId('card-form')).toBeHidden()
  }
  await page.getByTestId('day-unassigned').click()
  await expect(page.getByTestId('day-unassigned')).toHaveAttribute('aria-pressed', 'true')
  await expect(page.getByTestId('card-drag-handle')).toHaveCount(cards)
}

test('보이는 칸 위에서 움직여도 스트립이 밀리지 않고 그 일차에 놓인다', async ({
  page,
  request,
}) => {
  await openPool(page, 1)
  const strip = page.getByTestId('day-3').locator('..')
  const scrollLeft = () => strip.evaluate((el) => el.scrollLeft)
  const before = await scrollLeft()
  expect(before).toBeGreaterThan(0)

  const from = (await page.getByTestId('card-drag-handle').boundingBox())!
  const chip = (await page.getByTestId('day-3').boundingBox())!
  const x = chip.x + chip.width / 2
  const y = chip.y + chip.height / 2
  await page.mouse.move(from.x + from.width / 2, from.y + from.height / 2)
  await page.mouse.down()
  await page.mouse.move(x, y, { steps: 12 })
  // 놓기 전에 손가락이 칸 안에서 조금씩 움직이는 상황
  for (let i = 0; i < 5; i++) {
    await page.mouse.move(x + 4, y, { steps: 5 })
    await page.mouse.move(x, y, { steps: 5 })
  }
  expect(await scrollLeft()).toBe(before)
  await page.mouse.up()
  await expect(page.getByTestId('toast').filter({ hasText: 'Day 3에 넣었습니다' })).toBeVisible()
  await expectContractClean(request)
})

test('목록을 내린 상태에서도 고정된 스트립의 가려진 일차에 놓인다', async ({ page, request }) => {
  await openPool(page, 6)
  await page.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight))
  await expect.poll(() => page.evaluate(() => window.scrollY)).toBeGreaterThan(100)

  await dragToDay(page, page.getByTestId('card-drag-handle').last(), 'day-2')
  await expect(page.getByTestId('toast').filter({ hasText: 'Day 2에 넣었습니다' })).toBeVisible()
  await expectContractClean(request)
})
