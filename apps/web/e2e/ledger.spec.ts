import { expect, test, type Page } from '@playwright/test'
import { expectContractClean, login, resetMock, shot } from './helpers'

/**
 * 3단계 가계부: 지출 입력과 수정, 여러 건 분류 변경, 예산 복사, 정산 완료, 금액 숨김,
 * 비공개 계정, 밝은 화면과 어두운 화면. 예시 자료의 날짜는 실행한 날을 따르므로 월 합계를 숫자로 단언하지 않는다.
 */
test.beforeEach(async ({ request }) => {
  await resetMock(request)
})

const toast = (page: Page, text: string | RegExp) =>
  page.getByTestId('toast').filter({ hasText: text })

/** 화면의 금액에서 숫자만 꺼낸다 */
const digits = async (page: Page, testId: string) =>
  BigInt((await page.getByTestId(testId).innerText()).replace(/\D/g, ''))

async function openLedger(page: Page, query = ''): Promise<void> {
  await page.goto(`/ledger${query}`)
  await expect(page.getByTestId('ledger-spent')).toBeVisible()
  await expect(page.getByTestId('transaction-list')).toBeVisible()
}

async function noOverflow(page: Page, name: string): Promise<void> {
  const over = await page.evaluate(
    () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
  )
  expect(over, `${name} 가로 넘침(px)`).toBeLessThanOrEqual(0)
}

test('지출 입력: 금액만 넣고 저장하면 합계에 반영되고, 상세에서 고치고, 삭제를 되돌린다', async ({
  page,
  request,
}) => {
  await login(page)
  await openLedger(page)
  const before = await digits(page, 'ledger-spent')

  await page.getByTestId('shortcut-new').click()
  const amount = page.getByTestId('new-amount')
  await expect(amount).toBeFocused()
  // 분류, 계정, 시각이 채워져 있다
  await expect(page.getByTestId('new-category')).not.toHaveValue('')
  await expect(page.getByTestId('new-account')).not.toHaveValue('')
  await page.getByTestId('new-amount-currency').selectOption('JPY')
  await amount.fill('1200+34')
  await page.getByTestId('new-merchant').fill('시험 가게')
  await page.getByTestId('new-save').click()
  await expect(page).toHaveURL(/\/ledger$/)
  await expect.poll(() => digits(page, 'ledger-spent')).toBe(before + 1234n)

  await page.getByTestId('ledger-search').fill('시험 가게')
  const row = page.getByTestId('transaction-row')
  await expect(row).toHaveCount(1)
  await expect(page).toHaveURL(/q=/)
  await row.getByRole('link').click()
  await expect(page.getByTestId('detail-total')).toHaveText('1,234엔')

  await page.getByTestId('edit-amount').click()
  await page.getByTestId('edit-amount-input').fill('2000')
  await page.getByTestId('field-save').click()
  await expect(page.getByTestId('detail-total')).toHaveText('2,000엔')
  await page.getByTestId('edit-note').click()
  await page.getByTestId('edit-note-input').fill('시험 메모')
  await page.getByTestId('edit-note-input').press('Enter')
  await expect(page.getByTestId('value-note')).toHaveText('시험 메모')

  // 분류 나누기: 합이 맞을 때만 저장한다
  await page.getByTestId('edit-category').click()
  await page.getByTestId('split-add').click()
  await page.getByTestId('split-amount').nth(0).fill('1500')
  await expect(page.getByTestId('field-save')).toBeDisabled()
  await page.getByTestId('split-amount').nth(1).fill('500')
  await page.getByTestId('split-category').nth(1).selectOption({ label: '식비 › 술' })
  await page.getByTestId('field-save').click()
  await expect(page.getByTestId('splits').getByRole('listitem')).toHaveCount(2)

  await page.getByTestId('detail-delete').click()
  await expect(page).toHaveURL(/\/ledger$/)
  await expect.poll(() => digits(page, 'ledger-spent')).toBe(before)
  // 알림은 5초 뒤에 사라진다. click()은 등장 동작이 끝나기를 기다려 부하가 크면 5초를 넘기므로, 이 파일의 알림에는 이벤트를 바로 보낸다
  await toast(page, '1건을 삭제했습니다.').getByTestId('toast-action').dispatchEvent('click')
  await expect(toast(page, '되돌렸습니다.')).toBeVisible()
  await expect.poll(() => digits(page, 'ledger-spent')).toBe(before + 2000n)
  await expectContractClean(request)
})

test('환율이 없는 통화는 엔 금액을 함께 받고, 이체와 환불을 저장한다', async ({
  page,
  request,
}) => {
  await login(page)
  await page.goto('/ledger/new')
  await page.getByTestId('new-amount-currency').selectOption('USD')
  await expect(page.getByTestId('new-rate')).toContainText('1 USD =')
  await page.getByTestId('new-amount-currency').selectOption('TWD')
  await page.getByTestId('new-amount').fill('120.50')
  await page.getByTestId('new-merchant').fill('야시장')
  await page.getByTestId('new-save').click()
  await expect(page.getByTestId('new-problem')).toContainText('엔 환산액')
  await page.getByTestId('new-yen').fill('580')
  await page.getByTestId('new-save').click()
  await toast(page, '저장했습니다.').getByTestId('toast-action').dispatchEvent('click')
  await expect(page.getByTestId('detail-total')).toHaveText('120.50 TWD')
  await expect(page.getByTestId('detail-yen')).toHaveText('580엔')

  await page.getByTestId('detail-refund').click()
  await expect(page.getByTestId('refund-original')).toContainText('야시장')
  await page.getByTestId('new-amount').fill('20.50')
  await page.getByTestId('new-yen').fill('100')
  await page.getByTestId('new-save').click()
  await toast(page, '저장했습니다.').last().getByTestId('toast-action').dispatchEvent('click')
  await expect(page.getByTestId('detail-total')).toHaveText('+20.50 TWD')
  await expect(page.getByTestId('value-refund')).toContainText('야시장')

  await page.goto('/ledger/new?type=transfer')
  await page.getByTestId('new-from').selectOption({ label: '공동 생활비 통장' })
  await page.getByTestId('new-to').selectOption({ label: '원화 통장 · KRW' })
  await page.getByTestId('new-amount').fill('1000')
  await page.getByTestId('new-received').fill('9200')
  await page.getByTestId('new-save').click()
  await toast(page, '저장했습니다.').last().getByTestId('toast-action').dispatchEvent('click')
  await expect(page.getByTestId('value-account')).toContainText('9,200원')
  await expectContractClean(request)
})

test('거래 목록: 기간 전환과 조건, 여러 건의 분류와 여행을 한 번에 바꾼다', async ({
  page,
  request,
}, info) => {
  await login(page)
  await openLedger(page, '?view=year')
  // 상대의 개인 거래는 건수만 보인다
  await expect(page.getByTestId('hidden-count')).toContainText('상대의 개인 거래')
  await expect(page.getByTestId('transaction-list')).not.toContainText('몰래 산 선물')
  await page.getByTestId('view-week').click()
  await expect(page).toHaveURL(/view=week/)
  await page.getByTestId('view-month').click()
  await page.getByTestId('period').getByRole('button', { name: '이전' }).click()
  await expect(page).toHaveURL(/month=\d{4}-\d{2}/)

  await page.getByTestId('type-expense').click()
  await page.getByTestId('payer-partner').click()
  await expect(page).toHaveURL(/payer=/)
  await page.getByTestId('ledger-search').fill('スーパー')
  await expect(page).toHaveURL(/q=/)
  // 앞서 고른 조건이 남아 있다
  await expect(page).toHaveURL(/payer=/)
  await expect(page).toHaveURL(/type=expense/)
  const rows = page.getByTestId('transaction-row')
  await expect(rows.first()).toContainText('장보기')
  await page.getByTestId('select-toggle').click()
  await rows.nth(0).getByRole('checkbox').check()
  await rows.nth(1).getByRole('checkbox').check()
  await expect(page.getByTestId('batch-bar')).toContainText('2건 선택')
  await shot(page, info, 'ledger-batch')
  await page.getByTestId('batch-category').click()
  await page.getByTestId('batch-category-select').selectOption({ label: '생활용품·가구' })
  await page.getByTestId('batch-save').click()
  await expect(toast(page, '2건을 바꿨습니다.')).toBeVisible()
  await expect(rows.nth(0)).toContainText('생활용품·가구')
  await expect(rows.nth(1)).toContainText('생활용품·가구')
  await expect(page.getByTestId('batch-bar')).toHaveCount(0)

  await page.getByTestId('select-toggle').click()
  await rows.nth(0).getByRole('checkbox').check()
  await page.getByTestId('batch-trip').click()
  await page.getByTestId('batch-trip-select').selectOption({ index: 1 })
  await page.getByTestId('batch-save').click()
  await expect(toast(page, '1건을 바꿨습니다.')).toBeVisible()

  await page.getByTestId('select-toggle').click()
  await rows.nth(0).getByRole('checkbox').check()
  await page.getByTestId('batch-delete').click()
  await toast(page, '1건을 삭제했습니다.').getByTestId('toast-action').dispatchEvent('click')
  await expect(toast(page, '되돌렸습니다.')).toBeVisible()
  await expectContractClean(request)
})

test('두 사람이 같은 칸을 고치면 저장된 값을 보이고, 다른 칸이면 그대로 저장한다', async ({
  page,
  request,
  browser,
}) => {
  await login(page)
  await openLedger(page)
  await page.getByTestId('transaction-row').first().getByRole('link').click()
  await expect(page.getByTestId('detail-total')).toBeVisible()
  const url = page.url()

  const other = await browser.newContext({ locale: 'ko-KR' })
  const second = await other.newPage()
  await login(second)
  await second.goto(url)
  const saveNote = async (p: Page, text: string) => {
    await p.getByTestId('edit-note').click()
    await p.getByTestId('edit-note-input').fill(text)
  }
  // 같은 칸
  await saveNote(page, '내 메모')
  await saveNote(second, '상대 메모')
  await second.getByTestId('field-save').click()
  await expect(second.getByTestId('value-note')).toHaveText('상대 메모')
  await page.getByTestId('field-save').click()
  await expect(page.getByTestId('field-editor')).toContainText('상대가 이 칸을 먼저 바꿨습니다')
  await expect(page.getByTestId('value-note')).toHaveText('상대 메모')
  await page.getByTestId('field-save').click()
  await expect(page.getByTestId('value-note')).toHaveText('내 메모')
  // 다른 칸
  await saveNote(page, '다른 메모')
  await second.getByTestId('edit-merchant').click()
  await second.getByTestId('edit-merchant-input').fill('상대가 고친 가게')
  await second.getByTestId('field-save').click()
  await expect(second.getByTestId('value-merchant')).toHaveText('상대가 고친 가게')
  await page.getByTestId('field-save').click()
  await expect(page.getByTestId('field-editor')).toHaveCount(0)
  await expect(page.getByTestId('value-note')).toHaveText('다른 메모')
  await expect(page.getByTestId('value-merchant')).toHaveText('상대가 고친 가게')
  await other.close()
  await expectContractClean(request)
})

test('예산: 지난달 복사와 되돌리기, 3개월 중앙값, 이월 방식', async ({ page, request }) => {
  await login(page)
  await page.goto('/ledger/budgets')
  const rows = page.getByTestId('budget-row')
  await expect(rows.first()).toBeVisible()
  await expect(page.getByTestId('budget-allowance')).toContainText('엔')
  await expect(page.getByTestId('budget-forecast')).toContainText('엔')
  const count = await rows.count()

  // 예산이 없는 다음 달에 복사한다
  await page.getByTestId('budget-month').getByRole('button', { name: '다음' }).click()
  await expect(page.getByText('분류별 예산이 없습니다', { exact: true })).toBeVisible()
  await page.getByTestId('budget-copy').click()
  await expect(toast(page, '지난달 예산을 복사했습니다.')).toBeVisible()
  await expect(rows).toHaveCount(count)
  await toast(page, '지난달 예산을 복사했습니다.')
    .getByTestId('toast-action')
    .dispatchEvent('click')
  await expect(rows).toHaveCount(0)

  // 이미 예산이 있으면 먼저 묻는다
  await page.getByTestId('budget-month').getByRole('button', { name: '이전' }).click()
  await expect(rows).toHaveCount(count)
  await page.getByTestId('budget-median').click()
  await page.getByTestId('confirm-ok').click()
  await expect(toast(page, '지난 3개월 중앙값으로 채웠습니다.')).toBeVisible()

  await rows.first().getByTestId('budget-edit').click()
  await page.getByTestId('budget-amount').fill('51000')
  await page.getByTestId('budget-rollover').selectOption('both')
  await page.getByTestId('budget-save').click()
  await expect(toast(page, '예산을 저장했습니다.')).toBeVisible()
  await expect(rows.filter({ hasText: '남은 돈과 초과분 이월' })).toHaveCount(1)
  await expectContractClean(request)
})

test('정산: 추정 표시와 내역을 보고, 이체로 기록하며 완료한다', async ({ page, request }, info) => {
  await login(page)
  await page.goto('/ledger/settlement')
  const preview = page.getByTestId('settlement-preview')
  await expect(preview).toContainText('예상')
  await expect(page.getByTestId('settlement-person')).toHaveCount(2)
  const amount = await page.getByTestId('settlement-amount').innerText()
  await page.getByTestId('settlement-items-toggle').click()
  await expect(
    page.getByTestId('settlement-items').getByTestId('transaction-row').first(),
  ).toBeVisible()
  await shot(page, info, 'ledger-settlement')

  await page.getByTestId('settlement-finish').click()
  await page.getByTestId('settlement-from-account').selectOption({ index: 1 })
  await expect(page.getByTestId('settlement-save')).toBeDisabled()
  await page.getByTestId('settlement-to-account').selectOption({ index: 1 })
  await page.getByTestId('settlement-save').click()
  await expect(toast(page, '정산을 완료했습니다.')).toBeVisible()
  await expect(preview).toContainText('주고받을 금액 없음')
  const past = page.getByTestId('settlement-past')
  await expect(past).toHaveCount(2)
  await expect(past.filter({ hasText: amount })).toHaveCount(1)
  await expectContractClean(request)
})

test('설정: 계정과 잔액, 분류, 규칙, 가구 설정을 바꾼다', async ({ page, request }) => {
  await login(page)
  await page.goto('/ledger/settings')
  await page.getByTestId('account-add').click()
  await page.getByTestId('account-name').fill('시험 카드')
  await page.getByTestId('account-kind').selectOption('credit_card')
  await page.getByTestId('account-owner').selectOption({ label: '나' })
  await page.getByTestId('account-visibility').selectOption('private')
  await page.getByTestId('account-fee').fill('3.63')
  await page.getByTestId('account-save').click()
  const added = page.getByTestId('account-row').filter({ hasText: '시험 카드' })
  await expect(added).toContainText('나만 보기')
  await added.getByTestId('account-edit').click()
  await expect(page.getByTestId('account-fee')).toHaveValue('3.63')
  await page.keyboard.press('Escape')
  await added.getByTestId('account-balance-open').click()
  await page.getByTestId('balance-input').fill('-4500')
  await page.getByTestId('balance-save').click()
  await expect(added.getByTestId('account-balance')).toHaveText('-4,500엔')

  await page.getByTestId('settings-tab-categories').click()
  await page.getByTestId('category-add').click()
  await page.getByTestId('category-ko').fill('반려식물')
  await page.getByTestId('category-ja').fill('観葉植物')
  await page.getByTestId('category-save').click()
  await expect(page.getByTestId('category-row').filter({ hasText: '반려식물' })).toBeVisible()

  await page.getByTestId('settings-tab-rules').click()
  await page.getByTestId('rule-add').click()
  await page.getByTestId('rule-value').fill('青葉マーケット')
  await page.getByTestId('rule-category').selectOption({ label: '반려식물' })
  await page.getByTestId('rule-save').click()
  const rule = page.getByTestId('rule-row').filter({ hasText: '青葉マーケット' })
  await expect(rule).toContainText('반려식물')
  await rule.click()
  await page.getByTestId('rule-delete').click()
  await page.getByTestId('confirm-ok').click()
  await expect(rule).toHaveCount(0)

  await page.getByTestId('settings-tab-household').click()
  await page.getByTestId('household-day').selectOption('25')
  await page.getByTestId('household-mode').selectOption('custom')
  await page.getByTestId('household-share').fill('62.5')
  await expect(page.getByTestId('household-form')).toContainText('부담 37.5%')
  await page.getByTestId('household-save').click()
  await expect(toast(page, '저장했습니다.').last()).toBeVisible()
  await page.reload()
  await expect(page.getByTestId('household-share')).toHaveValue('62.5')
  await expect(page.getByTestId('household-day')).toHaveValue('25')
  await expectContractClean(request)
})

test('금액 숨김: 금액을 누르면 가계부의 모든 금액을 숨긴다', async ({ page, request }) => {
  await login(page)
  await openLedger(page)
  const main = page.locator('#main-content')
  await page.getByTestId('ledger-spent').click()
  await expect(page.getByTestId('ledger-spent')).toHaveText('•••••')
  for (const path of [
    '/ledger',
    '/ledger/budgets',
    '/ledger/settlement',
    '/ledger/settings',
    '/ledger/prices?q=牛乳',
  ]) {
    await page.goto(path)
    await expect(main).toContainText('•••••')
    // 표와 읽는 문장에도 금액이 없다
    expect(await main.innerHTML(), path).not.toMatch(/\d(엔|원)|\d (USD|JPY)/)
  }
  await page.goto('/ledger')
  await page.getByTestId('ledger-spent').click()
  await expect(page.getByTestId('ledger-spent')).toContainText('엔')
  await expectContractClean(request)
})

test('상대의 비공개 계정은 「개인 계정」으로 보인다', async ({ page, request }) => {
  await login(page)
  // 공동 거래를 상대가 비공개 계정으로 낸 응답
  await page.route(/\/api\/v1\/ledger\/transactions\/[^/?]+$/, async (route) => {
    if (route.request().method() !== 'GET') return route.continue()
    const response = await route.fetch()
    const body = await response.json()
    body.entries[0].account_id = '0198c000-0000-7000-8000-00000000ffff'
    await route.fulfill({ response, json: body })
  })
  await openLedger(page)
  await page.getByTestId('type-expense').click()
  await page.getByTestId('transaction-row').first().getByRole('link').click()
  await expect(page.getByTestId('value-account')).toHaveText('개인 계정')
  await expect(page.getByTestId('edit-amount')).toHaveCount(0)
  await expectContractClean(request)
})

for (const theme of ['light', 'dark'] as const)
  test(`가계부 화면 모드 ${theme}`, async ({ page, request }, info) => {
    const errors: string[] = []
    page.on('console', (m) => m.type() === 'error' && errors.push(m.text()))
    page.on('pageerror', (e) => errors.push(e.message))
    page.on('response', (r) => r.status() >= 400 && errors.push(`${r.status()} ${r.url()}`))
    await page.addInitScript((t) => localStorage.setItem('journey:theme', t), theme)
    await login(page)
    const capture = async (name: string, fullPage = false) => {
      await expect(page.locator('html')).toHaveAttribute('data-theme', theme)
      await noOverflow(page, name)
      await shot(page, info, `${theme}-ledger-${name}`, { fullPage })
    }
    await openLedger(page)
    await capture('home', true)
    // 개발 중에 넣는 이미지 경고처럼 화면과 무관한 오류는 없어야 한다
    await page.getByTestId('transaction-row').first().getByRole('link').click()
    await expect(page.getByTestId('detail-total')).toBeVisible()
    await page.getByTestId('edit-shares').or(page.getByTestId('edit-note')).first().click()
    await capture('detail', true)
    for (const [path, testId] of [
      ['new', 'new-amount'],
      ['budgets', 'budget-row'],
      ['settlement', 'settlement-preview'],
      ['settings', 'account-row'],
      ['settings?tab=categories', 'category-row'],
      ['settings?tab=rules', 'rule-row'],
      ['settings?tab=household', 'household-form'],
      ['prices?q=牛乳', 'price-item'],
    ] as const) {
      await page.goto(`/ledger/${path}`)
      await expect(page.getByTestId(testId).first()).toBeVisible()
      await capture(path.replace(/\W+/g, '-').replace(/-$/, ''), true)
    }
    expect(errors).toEqual([])
    await expectContractClean(request)
  })

test('일본어 화면에 한글 문구가 없다', async ({ page, request }) => {
  await page.addInitScript(() => localStorage.setItem('journey:lang', 'ja'))
  await login(page)
  for (const path of [
    '/ledger',
    '/ledger/new',
    '/ledger/budgets',
    '/ledger/settlement',
    '/ledger/settings?tab=household',
    '/ledger/settings?tab=categories',
  ]) {
    await page.goto(path)
    await expect(page.locator('h1').first()).toBeAttached()
    await expect(page.locator('html')).toHaveAttribute('lang', 'ja')
    await page.waitForLoadState('networkidle')
    await noOverflow(page, `ja ${path}`)
    // 계정과 여행의 이름처럼 저장된 자료는 한글일 수 있어 화면이 그리는 문구만 본다
    const labels = await page
      .locator('#main-content')
      .locator('h1,h2,h3,label,button,dt,th,[role=tab]')
      .evaluateAll((els) => els.map((e) => (e as HTMLElement).innerText))
    expect(
      labels.filter((s) => /[\uac00-\ud7af]/.test(s)),
      path,
    ).toEqual([])
  }
  await expectContractClean(request)
})
