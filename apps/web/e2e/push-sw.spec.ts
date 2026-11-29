import { expect, test } from '@playwright/test'
import { login, ongoingTripId, resetMock } from './helpers'
import { stubPushSubscription } from './push-helpers'

/**
 * 서비스 워커가 푸시를 받아 알림을 표시하는 경로. 헤드리스 Chromium은 알림 권한을 서비스 워커에 전하지 않아
 * 설치된 Google Chrome으로 시험한다. 푸시는 CDP로 서비스 워커에 직접 전달한다.
 */
test('서비스 워커: 푸시를 받으면 알림을 표시한다', async ({ page, context, request }) => {
  await resetMock(request)
  await context.grantPermissions(['notifications'], { origin: 'http://localhost:4173' })
  await stubPushSubscription(page)
  await login(page)
  await page.goto('/settings')
  const cdp = await context.newCDPSession(page)
  await cdp.send('ServiceWorker.enable')
  let registrationId = ''
  cdp.on('ServiceWorker.workerRegistrationUpdated', (ev) => {
    const r = ev.registrations.find((x) => x.scopeURL === 'http://localhost:4173/')
    if (r) registrationId = r.registrationId
  })
  await page.getByTestId('push-enable').click()
  await expect(page.getByTestId('push-enabled')).toBeVisible()
  await expect.poll(() => registrationId).not.toBe('')
  const id = await ongoingTripId(request)
  const data = { type: 'context.alert', tripId: id, cardId: 'card-1' }
  await cdp.send('ServiceWorker.deliverPushMessage', {
    origin: 'http://localhost:4173',
    registrationId,
    data: JSON.stringify({ title: '출발 25분 전', body: '노조미 15호 · 도쿄역', data }),
  })
  await expect
    .poll(() =>
      page.evaluate(async () => {
        const reg = await navigator.serviceWorker.getRegistration('/sw.js')
        return (await reg!.getNotifications()).map((n) => ({
          title: n.title,
          body: n.body,
          data: n.data as Record<string, string>,
        }))
      }),
    )
    .toEqual([{ title: '출발 25분 전', body: '노조미 15호 · 도쿄역', data }])
})
