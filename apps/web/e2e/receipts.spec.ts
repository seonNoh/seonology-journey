import { expect, test, type APIRequestContext, type Page, type TestInfo } from '@playwright/test'
import { APP, expectContractClean, login, MOCK, resetMock, scenePng, shot } from './helpers'

/** 영수증 등록, 확인 화면, 확인함. 밝은 화면과 어두운 화면의 스크린숏도 남긴다 */
test.beforeEach(async ({ request }) => {
  await resetMock(request)
})

const recognize = async (request: APIRequestContext, next: string[], delayMs = 200) => {
  const r = await request.post(`${MOCK}/__mock/receipts`, { data: { next, delayMs } })
  expect(r.ok()).toBeTruthy()
}

/** 색이 다르면 다른 파일이다. 같은 파일은 이미 등록한 영수증으로 걸린다 */
const picture = (name: string, tone: number) => ({
  name,
  mimeType: 'image/png',
  buffer: scenePng(60, 120, {
    sky: [240, 240, tone],
    ground: [200, 200, tone],
    accent: [120, 120, tone],
  }),
})

const PDF: ReturnType<typeof picture> = {
  name: 'invoice.pdf',
  mimeType: 'application/pdf',
  buffer: Buffer.from('%PDF-1.4\n1 0 obj<</Type/Catalog>>endobj\ntrailer<</Root 1 0 R>>\n%%EOF\n'),
}

/** 밖에서 끌어 온 파일을 놓는다. 브라우저의 끌기는 흉내 낼 수 없어 같은 이벤트를 보낸다 */
async function dropFiles(page: Page, files: (typeof PDF)[]) {
  const data = await page.evaluateHandle(
    (list) => {
      const dt = new DataTransfer()
      for (const f of list)
        dt.items.add(new File([Uint8Array.from(f.bytes)], f.name, { type: f.mimeType }))
      return dt
    },
    files.map((f) => ({ name: f.name, mimeType: f.mimeType, bytes: [...f.buffer] })),
  )
  const target = page.getByTestId('receipt-drop')
  await target.dispatchEvent('dragenter', { dataTransfer: data })
  await expect(page.getByTestId('receipt-drop-overlay')).toBeVisible()
  await target.dispatchEvent('drop', { dataTransfer: data })
}

async function openReview(page: Page) {
  await page.goto('/review')
  await expect(page.getByTestId('review-count')).toContainText('남은')
}

const noOverflow = async (page: Page, name: string) => {
  const over = await page.evaluate(
    () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
  )
  expect(over, `${name} 가로 넘침(px)`).toBeLessThanOrEqual(0)
}

test('영수증을 끌어 놓아 등록하고, 품목과 원본을 비교해 저장한다', async ({
  page,
  request,
}, info) => {
  await login(page)
  await openReview(page)
  await recognize(request, ['grocery'])
  await dropFiles(page, [picture('market.png', 10)])
  await expect(page.getByTestId('receipt-picked')).toContainText('market.png')
  await page.getByTestId('receipt-upload').click()
  await expect(page.getByTestId('receipt-open')).toContainText('2,400엔')
  await page.getByTestId('receipt-open').click()
  await expect(page).toHaveURL(/\/receipts\//)
  await expect(page.getByTestId('receipt-editor')).toBeVisible()
  await expect(page.getByText('검산 일치')).toBeVisible()

  const items = page.getByTestId('receipt-item-button')
  const count = await items.count()
  expect(count).toBeGreaterThan(2)
  await items.nth(count - 1).click()
  if (info.project.name === 'mobile') {
    await expect(page.getByTestId('original-crop')).toBeVisible()
    await page.getByTestId('receipt-side').click()
  }
  const scroller = page.getByTestId('original-scroll')
  await expect(scroller).toBeVisible()
  if (info.project.name !== 'mobile') {
    const bottom = () => scroller.evaluate((el) => el.scrollTop)
    await expect.poll(bottom).toBeGreaterThan(0)
    const last = await bottom()
    await items.first().focus()
    await expect.poll(bottom).toBeLessThan(last)
  } else await page.getByTestId('receipt-side').click()

  await page.getByTestId('receipt-save').click()
  await expect(page.getByTestId('toast')).toContainText('가계부에 저장했습니다')
  await expect(page.getByTestId('receipt-transaction')).toBeVisible()
  await expectContractClean(request)
})

test('계산이 맞지 않는 영수증: 차이를 보고 합계만 저장한다', async ({ page, request }) => {
  await login(page)
  await openReview(page)
  await recognize(request, ['mismatch'])
  await page.getByTestId('receipt-files').setInputFiles(picture('cut.png', 20))
  await page.getByTestId('receipt-upload').click()
  await page.getByTestId('receipt-open').click()
  await expect(page.getByTestId('check-notice')).toBeVisible()
  await expect(page.getByTestId('receipt-items')).toHaveAttribute('data-suspect', 'true')
  await page.getByTestId('receipt-save-total').click()
  await expect(page.getByTestId('toast')).toContainText('합계만 저장했습니다')

  // 빠진 줄을 더하면 바로 맞는다
  await page.getByTestId('item-add').click()
  await expect(page.getByText('검산 일치')).toBeVisible()
  await page.getByTestId('receipt-save').click()
  await expect(page.getByTestId('toast').last()).toContainText('저장했습니다')
  await expectContractClean(request)
})

test('같은 파일은 올리기 전에 알리고, PDF 원본은 PDF로 연다', async ({ page, request }) => {
  await login(page)
  await openReview(page)
  await recognize(request, ['dining'])
  await page.getByTestId('receipt-files').setInputFiles(PDF)
  await page.getByTestId('receipt-upload').click()
  await expect(page.getByTestId('receipt-open')).toContainText('3,476엔')

  await page.getByTestId('receipt-files').setInputFiles(PDF)
  await page.getByTestId('receipt-upload').click()
  await expect(page.getByTestId('upload-duplicate')).toBeVisible()
  await page.getByTestId('upload-cancel').click()
  await expect(page.getByTestId('upload-duplicate')).toBeHidden()

  await page.getByTestId('receipt-open').click()
  await expect(page.getByTestId('receipt-editor')).toBeVisible()
  const side = page.getByTestId('receipt-side')
  if (await side.isVisible()) await side.click()
  await expect(page.getByTestId('original-pdf')).toBeVisible()
  await expectContractClean(request)
})

test('읽지 못한 영수증은 다시 읽는다', async ({ page, request }) => {
  await login(page)
  await openReview(page)
  await recognize(request, ['failed', 'grocery'])
  await page.getByTestId('receipt-files').setInputFiles(picture('dark.png', 30))
  await page.getByTestId('receipt-upload').click()
  await page.getByTestId('scan-retry').click()
  await expect(page.getByTestId('receipt-open')).toBeVisible()
  await expectContractClean(request)
})

test('기록 버튼으로 찍은 영수증의 상태를 확인함에서 보인다', async ({ page, request }, info) => {
  test.skip(info.project.name === 'desktop', '넓은 화면에는 기록 버튼이 없다')
  await login(page)
  await recognize(request, ['grocery'])
  await page.getByTestId('receipt-input').setInputFiles(picture('camera.png', 40))
  await expect(page).toHaveURL(/\/review\?scan=/)
  await expect(page.getByTestId('receipt-open')).toBeVisible()
  await page.getByRole('button', { name: '상태 닫기' }).click()
  await expect(page).toHaveURL(`${APP}/review`)
})

test('자판만으로 확인함을 끝까지 처리하고 되돌린다', async ({ page, request }) => {
  await login(page)
  await openReview(page)
  const card = page.getByTestId('review-card')
  await expect(card).toBeVisible()
  const count = async () =>
    Number(/남은 (\d+)건/.exec(await page.getByTestId('review-count').innerText())![1])
  const start = await count()

  // 일정 위치는 제외할 수 없으므로 다음 카드에서 시작한다
  for (let i = 0; i < start && (await card.getAttribute('data-kind')) === 'card_place'; i++)
    await page.keyboard.press('j')
  // 되돌리기: 카드와 건수가 돌아온다
  const first = await card.getAttribute('aria-label')
  await page.keyboard.press('x')
  await expect.poll(count).toBe(start - 1)
  await page.keyboard.press('z')
  await expect.poll(count).toBe(start)
  await expect(card).toHaveAttribute('aria-label', first!)

  // 미확정 결제에 영수증을 붙이면 그 결제도 함께 치워지고, 저장한 뒤 아직 미확정이면 다시 나온다
  for (let round = 0; round < 3 && (await card.isVisible()); round++) {
    for (let i = 0; i < start + 5 && (await card.isVisible()); i++) {
      const before = await count()
      const kind = await card.getAttribute('data-kind')
      if (kind === 'receipt') await expect(card).toContainText('품목')
      // 일정 위치는 제외할 수 없어 장소를 정한다
      if (kind === 'card_place') {
        await page.getByTestId('place-query').fill('라멘')
        await page.getByTestId('place-run').click()
        await page.getByTestId('place-result').first().click()
        // 그사이에 미확정 거래가 다시 나올 수 있어 합계가 아니라 이 종류의 건수를 본다
        await expect(page.getByTestId('review-filter-card_place')).toContainText('0')
        continue
      }
      // 실패한 영수증과 예약은 확정할 수 없다
      await page.keyboard.press(
        kind === 'receipt' ? (i % 2 ? 's' : 'Enter') : kind === 'transaction' ? 'c' : 'x',
      )
      await expect.poll(count).toBeLessThan(before)
    }
    // 되돌릴 수 있는 시간이 지나면 저장된다. 충돌하는 요청이 없어야 한다
    await expect(page.getByTestId('review-undo')).toBeDisabled({ timeout: 15_000 })
    await page.waitForLoadState('networkidle')
    expect(await page.getByRole('alert').count()).toBe(0)
  }
  await expect(page.getByTestId('receipt-zone')).toBeVisible()
  await page.reload()
  await expect(page.getByTestId('review-count')).toHaveText('남은 0건')
  await expectContractClean(request)
})

test('일본어 화면', async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem('journey:lang', 'ja'))
  await login(page)
  await page.goto('/review')
  await expect(page.getByTestId('review-card')).toBeVisible()
  await expect(page.getByTestId('review-count')).toContainText('残り')
  await noOverflow(page, 'ja')
})

/** 예시 자료에서 종류별 첫 카드를 연다 */
async function openKind(page: Page, kind: string) {
  await page.getByTestId(`review-filter-${kind}`).click()
  await expect(page.getByTestId('review-card')).toHaveAttribute('data-kind', kind)
}

for (const theme of ['light', 'dark'] as const)
  test(`화면 모드 ${theme}: 확인함과 영수증 확인`, async ({ page, request }, info: TestInfo) => {
    const errors: string[] = []
    page.on('console', (m) => m.type() === 'error' && errors.push(m.text()))
    page.on('pageerror', (e) => errors.push(e.message))
    await page.addInitScript((t) => localStorage.setItem('journey:theme', t), theme)
    await login(page)
    const capture = async (name: string) => {
      await expect(page.locator('html')).toHaveAttribute('data-theme', theme)
      await noOverflow(page, name)
      await shot(page, info, `${theme}-${name}`)
    }

    await openReview(page)
    await openKind(page, 'receipt')
    await capture('review-receipt')
    await openKind(page, 'receipt_failed')
    await capture('review-failed')
    await openKind(page, 'transaction')
    await capture('review-transaction')

    await recognize(request, ['mismatch'])
    await page
      .getByTestId('receipt-files')
      .setInputFiles([picture('a.png', 50), picture('b.png', 60)])
    await expect(page.getByTestId('receipt-picked')).toBeVisible()
    await capture('receipt-add')
    await page.getByTestId('receipt-together').click()
    await page.getByTestId('receipt-upload').click()
    await expect(page.getByTestId('receipt-open')).toBeVisible()
    await capture('receipt-status')
    await page.getByTestId('receipt-open').click()
    await expect(page.getByTestId('check-notice')).toBeVisible()
    await capture('receipt-mismatch')
    await page.getByTestId('receipt-item-button').nth(1).click()
    await expect(page.getByTestId('item-category')).toBeVisible()
    await capture('receipt-item')
    await page.getByTestId('receipt-save-total').scrollIntoViewIfNeeded()
    await capture('receipt-bottom')
    expect(errors).toEqual([])
    await expectContractClean(request)
  })
