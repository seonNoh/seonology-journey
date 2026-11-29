/* Journey 서비스 워커: Web Push 수신과 알림 클릭만 처리한다. 캐시와 오프라인 기능은 없다. */

self.addEventListener('install', () => self.skipWaiting())
self.addEventListener('activate', (event) => event.waitUntil(self.clients.claim()))

self.addEventListener('push', (event) => {
  let payload = {}
  try {
    payload = event.data ? event.data.json() : {}
  } catch {
    payload = { body: event.data ? event.data.text() : '' }
  }
  const data = payload.data || {}
  event.waitUntil(
    self.registration.showNotification(payload.title || 'Journey', {
      body: payload.body || '',
      data,
      icon: '/icon-192.png',
      badge: '/favicon-32.png',
      tag: data.cardId ? `card-${data.cardId}` : undefined,
    }),
  )
})

self.addEventListener('notificationclick', (event) => {
  event.notification.close()
  const data = event.notification.data || {}
  const path = data.tripId ? `/trips/${encodeURIComponent(data.tripId)}/guide` : '/'
  event.waitUntil(
    self.clients.matchAll({ type: 'window', includeUncontrolled: true }).then(async (list) => {
      for (const client of list) {
        if (new URL(client.url).origin !== self.location.origin) continue
        await client.focus()
        if ('navigate' in client) await client.navigate(path)
        return
      }
      await self.clients.openWindow(path)
    }),
  )
})
