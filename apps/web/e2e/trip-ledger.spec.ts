import { expect, test, type Page } from '@playwright/test'
import { expectContractClean, login, ongoingTripId, resetMock, shot } from './helpers'

/** 여행 지출: 요약, 예산 초안, 지출 추가와 삭제, 거래 상세 링크 */
test.beforeEach(async ({ request }) => {
  await resetMock(request)
})

function watchErrors(page: Page): string[] {
  const errors: string[] = []
  page.on('console', (m) => m.type() === 'error' && errors.push(`console: ${m.text()}`))
  page.on('pageerror', (e) => errors.push(`page: ${e.message}`))
  page.on('response', (r) => r.status() >= 400 && errors.push(`${r.status()} ${r.url()}`))
  return errors
}

test('여행 지출: 요약, 예산 초안 적용, 추가, 되돌리기, 삭제', async ({ page, request }) => {
  const errors = watchErrors(page)
  const id = await ongoingTripId(request)
  await login(page)
  await page.goto(`/trips/${id}/ledger`)

  await expect(page.getByTestId('expense-totals')).toContainText('4,490엔')
  await expect(page.getByTestId('expense-totals')).toContainText('54,000원')
  // 상대의 개인 거래는 건수만 보인다
  await expect(page.getByTestId('expense-hidden')).toContainText('1건')
  await expect(page.getByTestId('trip-ledger-page')).not.toContainText('몰래 산 선물')
  // 지난 여행이 하나뿐이다
  await expect(page.getByTestId('trip-per-day')).toContainText('지난번')
  await expect(page.getByTestId('trip-per-day')).not.toContainText('평균')

  // 예산 초안: 예산이 있으므로 바꾸기 전에 묻는다
  await expect(page.getByTestId('trip-left')).toContainText('예산 300,000엔')
  await page.getByTestId('budget-draft-toggle').click()
  await expect(page.getByTestId('budget-draft')).toContainText('지난번 기준')
  const total = (await page.getByTestId('budget-draft-total').innerText()).replace('약 ', '')
  await page.getByTestId('budget-draft-apply').click()
  await expect(page.getByRole('alertdialog')).toContainText(total)
  await page.getByTestId('confirm-ok').click()
  await expect(page.getByTestId('budget-draft')).toBeHidden()
  await expect(page.getByTestId('trip-left')).toContainText(`예산 ${total}`)
  // 분류별 예산은 남는다
  await expect(page.getByTestId('trip-categories')).toContainText('남음')

  await page.getByTestId('expense-toggle').click()
  await expect(page.getByTestId('ex-account')).toContainText('생활비 카드')
  await page.getByTestId('ex-merchant').fill('라멘 이치란')
  await page.getByTestId('ex-amount').fill('1200')
  await page.getByTestId('ex-save').click()
  await expect(page.getByTestId('expense-totals')).toContainText('5,690엔')
  const row = page.getByTestId('expense-list').getByRole('listitem').filter({
    hasText: '라멘 이치란',
  })
  await expect(row).toContainText('1,200엔')

  await row.getByTestId('expense-delete').click()
  await expect(row).toHaveCount(0)
  await expect(page.getByTestId('expense-totals')).toContainText('4,490엔')
  await page.getByRole('button', { name: '되돌리기' }).click()
  await expect(row).toHaveCount(1)
  await expect(page.getByTestId('expense-totals')).toContainText('5,690엔')

  await row.getByTestId('expense-delete').click()
  const sent = await page.waitForRequest(
    (r) => r.method() === 'DELETE' && r.url().includes('/api/v1/ledger/transactions/'),
  )
  expect((await sent.response())?.status()).toBe(204)
  await expect(page.getByTestId('expense-totals')).toContainText('4,490엔')

  const link = page.getByTestId('expense-list').getByRole('link').first()
  await link.click()
  await expect(page).toHaveURL(/\/ledger\/[0-9a-f-]{36}$/)
  expect(errors).toEqual([])
  await expectContractClean(request)
})

for (const theme of ['light', 'dark'] as const)
  test(`여행 지출 화면 모드 ${theme}`, async ({ page, request }, info) => {
    const errors = watchErrors(page)
    await page.addInitScript((t) => localStorage.setItem('journey:theme', t), theme)
    const id = await ongoingTripId(request)
    await login(page)
    const capture = async (name: string) => {
      await expect(page.locator('html')).toHaveAttribute('data-theme', theme)
      const over = await page.evaluate(
        () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
      )
      expect(over, `${name} 가로 넘침(px)`).toBeLessThanOrEqual(0)
      await shot(page, info, `${theme}-${name}`, { fullPage: true })
    }
    await page.goto(`/trips/${id}/ledger`)
    await expect(page.getByTestId('trip-categories')).toBeVisible()
    await expect(page.getByTestId('expense-list')).toBeVisible()
    await capture('trip-ledger')
    await page.getByTestId('budget-draft-toggle').click()
    await expect(page.getByTestId('budget-draft-apply')).toBeEnabled()
    await page.getByTestId('expense-toggle').click()
    await expect(page.getByTestId('ex-save')).toBeEnabled()
    await capture('trip-ledger-open')
    expect(errors).toEqual([])
    await expectContractClean(request)
  })
