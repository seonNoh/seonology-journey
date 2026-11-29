import type { Page } from '@playwright/test'

/** 이 환경의 Chromium은 푸시 서비스에 닿지 않으므로 구독 객체만 흉내 낸다. 서비스 워커·권한·서버 호출은 실제로 동작한다 */
export async function stubPushSubscription(page: Page) {
  await page.addInitScript(() => {
    const KEY = '__fake_push_sub'
    const w = window as unknown as Record<string, unknown>
    w.__permissionRequests = 0
    w.__unsubscribed = 0
    const make = () => {
      const raw = sessionStorage.getItem(KEY)
      if (!raw) return null
      const v = JSON.parse(raw) as { endpoint: string; p256dh: string; auth: string }
      return {
        endpoint: v.endpoint,
        expirationTime: null,
        toJSON: () => ({ endpoint: v.endpoint, keys: { p256dh: v.p256dh, auth: v.auth } }),
        unsubscribe: async () => {
          sessionStorage.removeItem(KEY)
          w.__unsubscribed = (w.__unsubscribed as number) + 1
          return true
        },
      }
    }
    PushManager.prototype.getSubscription = async () => make() as never
    PushManager.prototype.subscribe = async (opts?: PushSubscriptionOptionsInit) => {
      w.__subscribeKey = Array.from(new Uint8Array(opts!.applicationServerKey as ArrayBuffer))
      sessionStorage.setItem(
        KEY,
        JSON.stringify({
          endpoint: `https://push.example.test/send/${Math.random().toString(16).slice(2)}`,
          p256dh: 'BP' + 'a'.repeat(85),
          auth: 'bW9ja0F1dGhTZWNyZXQ', // gitleaks:allow e2e 시험용 값(mockAuthSecret)
        }),
      )
      return make() as never
    }
    // 헤드리스 Chromium은 허용한 뒤에도 Notification.permission이 denied로 남는다. 실제 브라우저처럼
    // 처음에는 default이고 requestPermission의 결과를 따르도록 가장한다(요청 횟수도 센다)
    let permission: NotificationPermission = 'default'
    Object.defineProperty(Notification, 'permission', { get: () => permission, configurable: true })
    const request = Notification.requestPermission.bind(Notification)
    Notification.requestPermission = async (...a: []) => {
      w.__permissionRequests = (w.__permissionRequests as number) + 1
      const result = await request(...a)
      if (result !== 'default') permission = result
      return result
    }
  })
}
