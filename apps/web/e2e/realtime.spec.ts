import { expect, test, type Page } from '@playwright/test'
import {
  editCard,
  expectContractClean,
  login,
  MOCK,
  mockConfig,
  mockIds,
  mockStats,
  ongoingTripId,
  resetMock,
  shot,
} from './helpers'

test.beforeEach(async ({ request }) => {
  await resetMock(request)
})

test('WebSocket: bearer 서브프로토콜로 접속하고 상대의 카드 수정이 새로고침 없이 반영된다', async ({
  page,
  request,
}, info) => {
  await login(page, 'x509')
  const id = await ongoingTripId(request)
  await page.goto(`/trips/${id}`)
  await expect(page.getByTestId('card-tile').first()).toBeVisible()
  await expect.poll(async () => (await mockStats(request)).ws.connections).toBeGreaterThan(0)
  const s = await mockStats(request)
  expect(s.ws.subprotocols[0]).toEqual(['bearer', '<token>'])

  const target = (await mockIds(request)).cards.find((c) => c.title === '시부야 스카이 전망')!
  await page.getByTestId('day-all').click()
  await expect(page.getByRole('button', { name: /카드 열기: 시부야 스카이 전망/ })).toBeVisible()
  await request.post(`${MOCK}/__mock/partner-edit`, {
    data: { cardId: target.id, title: '시부야 스카이 석양' },
  })
  await expect(page.getByRole('button', { name: /카드 열기: 시부야 스카이 석양/ })).toBeVisible()
  await shot(page, info, 'realtime-partner-edit')
  await expectContractClean(request)
})

test('버전 충돌(409): 설계서 7.3 문구로 알리고 최신 값을 다시 불러온다', async ({
  page,
  request,
}, info) => {
  await login(page, 'x509')
  const id = await ongoingTripId(request)
  await page.goto(`/trips/${id}`)
  const target = (await mockIds(request)).cards.find((c) => c.title === '이치란 라멘 신주쿠')!
  await editCard(page, '이치란 라멘 신주쿠')
  // 다른 기기가 알림 없이 먼저 저장해 서버 버전만 올라간 상태
  await request.post(`${MOCK}/__mock/bump-version`, { data: { cardId: target.id } })
  await page.getByTestId('f-title').fill('이치란 라멘 (수정)')
  await page.getByTestId('card-save').click()
  await expect(
    page.getByTestId('toast').filter({ hasText: '다른 기기에서 먼저 수정된 카드입니다.' }),
  ).toBeVisible()
  await shot(page, info, 'conflict-409')
  const stats = await mockStats(request)
  expect(stats.api.validationFailures).toEqual([])
  // 최신 값을 다시 불러온 뒤에는 최신 버전으로 저장된다
  await expect(page.getByTestId('card-form')).toBeVisible()
  await page.getByTestId('f-title').fill('이치란 라멘 (수정)')
  await page.getByTestId('card-save').click()
  await expect(page.getByTestId('card-form')).toBeHidden({ timeout: 10_000 })
  await expect(page.getByRole('button', { name: /카드 열기: 이치란 라멘 \(수정\)/ })).toBeVisible()
})

test('동기화: 두 브라우저에서 한쪽이 고친 카드가 다른 쪽의 오늘 화면에 2초 안에 나온다', async ({
  browser,
  request,
}, info) => {
  const contexts = [await browser.newContext(), await browser.newContext()] as const
  const [a, b] = [await contexts[0].newPage(), await contexts[1].newPage()]
  try {
    await mockConfig(request, { loginUser: 'seon' })
    await login(a)
    await mockConfig(request, { loginUser: 'kkogu' })
    await login(b)
    // 오늘 화면은 여행 방에 들어가지 않으므로 `/ws/v1/sync`로만 바뀐다
    await expect.poll(async () => (await mockStats(request)).ws.sync.connections).toBe(2)
    expect((await mockStats(request)).ws.connections).toBe(0)

    const edit = async (editor: Page, viewer: Page, title: string) => {
      const next = viewer.getByTestId('next-card')
      await editor.goto((await next.getAttribute('href'))!)
      await editor.getByTestId('card-edit').click()
      await editor.getByTestId('f-title').fill(title)
      // click()은 누르기 전에 버튼이 멈출 때까지 기다린다. 그 시간을 빼도록 실제로 눌린 시각을 브라우저에서 잰다
      const save = editor.getByTestId('card-save')
      await save.evaluate((el) =>
        el.addEventListener(
          'click',
          () => (el.ownerDocument.body.dataset.savedAt = `${Date.now()}`),
          {
            capture: true,
            once: true,
          },
        ),
      )
      await save.click()
      await expect(next).toContainText(title, { timeout: 2000 })
      const ms = Date.now() - Number(await editor.locator('body').getAttribute('data-saved-at'))
      info.annotations.push({ type: 'sync-ms', description: `${title}: ${ms}` })
      console.log(`[sync] ${info.project.name} ${title}: ${ms}ms`)
      expect(ms, '저장을 누른 때부터 상대 화면에 나올 때까지(ms)').toBeLessThanOrEqual(2000)
    }
    await edit(b, a, 'B가 고친 일정')
    await shot(a, info, 'sync-today')
    await b.goto('/')
    await expect(b.getByTestId('next-card')).toContainText('B가 고친 일정')
    await edit(a, b, 'A가 고친 일정')

    const s = await mockStats(request)
    expect(s.ws.sync.signals.length).toBeGreaterThanOrEqual(2)
    expect(s.ws.sync.subprotocols[0]).toEqual(['bearer', '<token>'])
    expect(s.api.idempotency.keyed).toBeGreaterThanOrEqual(2)
    expect(s.api.idempotency.mismatched).toBe(0)
    await expectContractClean(request)
  } finally {
    await Promise.all(contexts.map((c) => c.close()))
  }
})
