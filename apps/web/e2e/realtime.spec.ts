import { expect, test } from '@playwright/test'
import {
  expectContractClean,
  login,
  MOCK,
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
  await page.getByRole('button', { name: /카드 열기: 이치란 라멘 신주쿠/ }).click()
  await expect(page.getByTestId('card-form')).toBeVisible()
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
