import { expect, test, type Page } from '@playwright/test'
import {
  expectContractClean,
  login,
  mockIds,
  ongoingTripId,
  openTrips,
  resetMock,
  shot,
} from './helpers'

/**
 * 밝은 화면과 어두운 화면에서 주요 화면과 부품을 열어 스크린숏을 남기고,
 * 콘솔 오류, 실패한 요청, 가로 넘침이 없는지 확인한다.
 */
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

for (const theme of ['light', 'dark'] as const)
  test(`화면 모드 ${theme}: 주요 화면과 부품`, async ({ page, request }, info) => {
    test.setTimeout(300_000)
    const errors = watchErrors(page)
    await page.addInitScript((t) => localStorage.setItem('journey:theme', t), theme)
    const id = await ongoingTripId(request)
    const card = (await mockIds(request)).cards.find((c) => c.title === '이치란 라멘 신주쿠')!

    const capture = async (name: string) => {
      await expect(page.locator('html')).toHaveAttribute('data-theme', theme)
      const over = await page.evaluate(
        () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
      )
      expect(over, `${name} 가로 넘침(px)`).toBeLessThanOrEqual(0)
      await shot(page, info, `${theme}-${name}`)
    }
    const visible = (testId: string) => expect(page.getByTestId(testId).first()).toBeVisible()

    await page.goto('/')
    await visible('login-title')
    await capture('login')
    await login(page)
    await visible('next-card')
    await capture('today')
    if (info.project.name !== 'desktop') {
      await page.getByTestId('capture-fab').click()
      await visible('camera-button')
      await capture('capture-menu')
      await page.keyboard.press('Escape')
    }

    await openTrips(page)
    await visible('trip-card')
    await capture('trips')
    await page.getByTestId('new-trip').click()
    await visible('trip-form')
    await page.getByTestId('t-title').fill('저장하지 않을 여행')
    await capture('sheet-form')
    await page.keyboard.press('Escape')
    await expect(page.getByRole('alertdialog')).toBeVisible()
    await capture('confirm-dialog')

    await page.goto('/calendar')
    await visible('calendar-trip')
    await capture('calendar')

    await page.goto(`/trips/${id}`)
    await visible('card-tile')
    await capture('plan')
    await page.getByTestId('add-card').click()
    await visible('add-menu')
    await capture('add-menu')
    await page.goto(`/trips/${id}?card=${card.id}`)
    await visible('card-view')
    await capture('card-view')
    await page.getByTestId('card-edit').click()
    await visible('card-form')
    await capture('card-form')

    for (const [path, testId] of [
      ['ledger', 'expense-section'],
      ['checklist', 'checklist-section'],
      ['gallery', 'photo-item'],
      ['guide', 'guide-panel'],
    ] as const) {
      await page.goto(`/trips/${id}/${path}`)
      await visible(testId)
      await capture(path)
    }
    for (const [path, testId] of [
      ['ledger', 'transaction-row'],
      ['review', 'review-card'],
    ] as const) {
      await page.goto(`/${path}`)
      await visible(testId)
      await capture(`main-${path}`)
    }
    // 되돌리기 알림. 5초 뒤에 사라지고 삭제 요청이 나간다
    await page.goto(`/trips/${id}/checklist`)
    await page.getByTestId('check-delete').first().click()
    await visible('toast')
    await capture('toast-undo')
    await expect(page.getByTestId('toast')).toBeHidden()

    await page.goto('/settings')
    await visible('settings-page')
    await capture('settings')

    expect(errors).toEqual([])
    await expectContractClean(request)
  })
