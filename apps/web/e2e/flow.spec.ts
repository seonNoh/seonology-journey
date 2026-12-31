import { expect, test, type Page } from '@playwright/test'
import {
  dragToDay,
  expectContractClean,
  login,
  mockStats,
  openTrips,
  resetMock,
  scenePng,
  shot,
} from './helpers'

/**
 * 한 흐름을 끝까지: 로그인 → 여정 생성 → 카드 6종 추가 → 후보 카드를 일차로 끌어 놓기 → 사진 업로드 → 갤러리 확인.
 * 모든 요청은 목 서버가 OpenAPI 정의로 검증한다.
 */
test.beforeEach(async ({ request }) => {
  await resetMock(request)
})

const isoDate = (offsetDays: number) =>
  new Date(Date.now() + offsetDays * 86_400_000).toISOString().slice(0, 10)

async function addCard(page: Page, kind: string, fill: (page: Page) => Promise<void>) {
  await page.getByTestId('add-card').click()
  await page.getByTestId(`add-${kind}`).click()
  await expect(page.getByTestId('card-form')).toBeVisible()
  await fill(page)
  await page.getByTestId('card-save').click()
  await expect(page.getByTestId('card-form')).toBeHidden()
}

test('로그인부터 갤러리까지 한 흐름', async ({ page, request }, info) => {
  await login(page, 'x509')

  // 여정 생성
  await openTrips(page)
  await page.getByTestId('new-trip').click()
  await page.getByTestId('t-title').fill('e2e 시험 여정')
  await page.getByTestId('t-start').fill(isoDate(30))
  await page.getByTestId('t-end').fill(isoDate(33))
  await page.getByTestId('t-country-JP').click()
  await shot(page, info, 'flow-1-new-trip')
  await page.getByTestId('trip-save').click()
  await expect(page).toHaveURL(/\/trips\/[0-9a-f-]+$/)
  await expect(page.getByTestId('day-4')).toBeVisible()
  await expect(page.getByTestId('empty-add')).toBeVisible()
  await shot(page, info, 'flow-2-empty-plan')

  // 카드 6종 추가
  await addCard(page, 'schedule', async (p) => {
    await p.getByTestId('f-title').fill('시험 일정')
  })
  await addCard(page, 'transit', async (p) => {
    await p.getByTestId('f-title').fill('시험 교통')
    await p.getByTestId('card-more').click()
    await p.getByTestId('d-mode').selectOption('rail')
    await p.getByTestId('d-dep_station').fill('신주쿠')
  })
  await addCard(page, 'lodging', async (p) => {
    await p.getByTestId('f-title').fill('시험 숙소')
    await p.getByTestId('card-more').click()
    await p.getByTestId('d-nights').fill('2')
  })
  await addCard(page, 'dining', async (p) => {
    await p.getByTestId('f-title').fill('시험 식사')
    await p.getByTestId('card-more').click()
    await p.getByTestId('d-meal_slot').selectOption('dinner')
  })
  await addCard(page, 'visit_candidate', async (p) => {
    await p.getByTestId('f-title').fill('시험 방문예정')
    await p.getByTestId('card-more').click()
    await p.getByTestId('d-priority').selectOption('must')
  })
  await addCard(page, 'etc', async (p) => {
    await p.getByTestId('f-title').fill('시험 기타')
    await p.getByTestId('card-more').click()
    await p.getByTestId('d-sub_type').selectOption('memo')
  })
  await expect(page.getByTestId('card-tile')).toHaveCount(6)
  for (const cat of ['schedule', 'transit', 'lodging', 'dining', 'visit_candidate', 'etc']) {
    await expect(page.locator(`[data-testid="card-tile"][data-category="${cat}"]`)).toHaveCount(1)
  }
  await shot(page, info, 'flow-3-six-cards')

  // 후보 카드를 Day 2로 끌어 놓기
  await page.getByTestId('day-unassigned').click()
  await expect(page.getByTestId('card-tile')).toHaveCount(1)
  await dragToDay(page, page.getByTestId('card-drag-handle'), 'day-2')
  await expect(page.getByTestId('toast').filter({ hasText: 'Day 2에 넣었습니다' })).toBeVisible()
  await expect(page.getByTestId('day-unassigned')).toContainText('0')
  await page.getByTestId('day-2').click()
  await expect(page.getByTestId('card-tile')).toHaveCount(1)
  await expect(page.getByTestId('card-tile')).toContainText('시험 방문예정')
  await shot(page, info, 'flow-4-dragged-to-day2')

  // 사진 업로드(SHA-256 → presign → PUT → confirm)
  const png = scenePng(640, 480, {
    sky: [196, 214, 228],
    ground: [86, 112, 98],
    accent: [244, 236, 214],
  })
  await page
    .getByTestId('upload-input')
    .setInputFiles({ name: 'e2e-photo.png', mimeType: 'image/png', buffer: png })
  await expect(page.getByTestId('upload-tray')).toContainText('완료')
  await shot(page, info, 'flow-5-upload-done')
  const stats = await mockStats(request)
  expect(stats.uploads).toHaveLength(1)
  expect(stats.uploads[0]!.sha256Matches).toBe(true)

  // 같은 파일을 다시 올리면 중복으로 처리한다(presign이 기존 미디어를 돌려준다)
  await page
    .getByTestId('upload-input')
    .setInputFiles({ name: 'e2e-photo-again.png', mimeType: 'image/png', buffer: png })
  await expect(page.getByTestId('upload-tray')).toContainText('이미 있음')
  expect((await mockStats(request)).uploads).toHaveLength(1)

  // 이 여행의 사진 확인
  await page.getByTestId('trip-nav-gallery').click()
  await expect(page).toHaveURL(/\/trips\/[0-9a-f-]+\/gallery$/)
  await expect(page.getByTestId('photo-item')).toHaveCount(1)
  await expect(page.getByTestId('photo-item').locator('img')).toHaveAttribute('src', /\/files\/up-/)
  await expect
    .poll(() =>
      page
        .getByTestId('photo-item')
        .locator('img')
        .evaluate((img: HTMLImageElement) => img.complete && img.naturalWidth === 640),
    )
    .toBe(true)
  // AI 분석 완료가 WebSocket `media.updated`로 반영된다
  await expect(page.getByText('AI 분석 중')).toHaveCount(0, { timeout: 8000 })
  await shot(page, info, 'flow-6-gallery')

  // 「사진」 메뉴는 모든 여행의 사진을 보인다
  await page
    .getByRole('navigation', { name: '주 메뉴' })
    .getByRole('link', { name: '사진' })
    .click()
  await expect(page).toHaveURL(/\/gallery$/)
  await expect.poll(() => page.getByTestId('photo-item').count()).toBeGreaterThan(1)

  await expectContractClean(request)
})

test('기록 버튼: 여행 밖에서는 올릴 여행을 고르고, 여행 안에서는 바로 파일을 고른다', async ({
  page,
  request,
}, info) => {
  await login(page, 'x509')
  await openTrips(page)
  // 넓은 화면에는 기록 버튼 대신 위쪽 올리기 버튼이 있다
  const desktop = info.project.name === 'desktop'
  const start = async () => {
    if (desktop) return page.getByTestId('header-upload').click()
    await page.getByTestId('capture-fab').click()
    await page.getByTestId('camera-button').click()
  }
  await start()
  await expect(page.getByTestId('upload-trip')).toBeVisible()
  await shot(page, info, 'capture-choose-trip')
  const outside = page.waitForEvent('filechooser')
  await page.getByTestId('upload-choose').click()
  expect((await outside).isMultiple()).toBe(desktop)
  await expect(page.getByTestId('upload-trip')).toBeHidden()

  await page.getByTestId('trip-card').first().click()
  await expect(page.getByTestId('day-all')).toBeVisible()
  const inside = page.waitForEvent('filechooser')
  await start()
  expect((await inside).isMultiple()).toBe(desktop)
  await expectContractClean(request)
})
