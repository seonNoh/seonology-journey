/**
 * Web Push 등록(설계서 6.8 알림).
 * 알림 권한 요청은 `enablePush`뿐이며, 사용자가 누른 버튼의 이벤트 처리에서만 호출한다.
 * 서버가 돌려준 `deviceId`는 localStorage에 두고 WebSocket 접속(`?deviceId=`)과 로그아웃 정리에 쓴다.
 */
import { api, ApiError, unwrap } from '@/api/client'

const DEVICE_KEY = 'journey:push-device'
const SW_URL = '/sw.js'

export type PushFailure = 'unsupported' | 'denied' | 'unavailable'

export class PushError extends Error {
  readonly reason: PushFailure
  constructor(reason: PushFailure) {
    super(reason)
    this.name = 'PushError'
    this.reason = reason
  }
}

export function pushSupported(): boolean {
  return (
    typeof window !== 'undefined' &&
    window.isSecureContext &&
    'serviceWorker' in navigator &&
    'PushManager' in window &&
    'Notification' in window
  )
}

export function notificationPermission(): NotificationPermission | 'unsupported' {
  return pushSupported() ? Notification.permission : 'unsupported'
}

export function storedDeviceId(): string | null {
  try {
    return localStorage.getItem(DEVICE_KEY)
  } catch {
    return null
  }
}

function storeDeviceId(id: string | null) {
  try {
    if (id) localStorage.setItem(DEVICE_KEY, id)
    else localStorage.removeItem(DEVICE_KEY)
  } catch {
    /* 저장소를 쓸 수 없으면 이 브라우저는 알림 기기를 기억하지 못한다 */
  }
}

/** URL-safe Base64 VAPID 공개키를 `applicationServerKey` 바이트로 바꾼다 */
export function vapidKeyToBytes(key: string): Uint8Array<ArrayBuffer> {
  const pad = '='.repeat((4 - (key.length % 4)) % 4)
  const raw = atob((key + pad).replace(/-/g, '+').replace(/_/g, '/'))
  const out = new Uint8Array(raw.length)
  for (let i = 0; i < raw.length; i++) out[i] = raw.charCodeAt(i)
  return out
}

async function registration(): Promise<ServiceWorkerRegistration> {
  await navigator.serviceWorker.register(SW_URL, { scope: '/' })
  return navigator.serviceWorker.ready
}

/** 이 기기가 알림을 받는 상태인지(권한·구독·서버 등록이 모두 남아 있는지) */
export async function isPushEnabled(): Promise<boolean> {
  if (!pushSupported() || Notification.permission !== 'granted' || !storedDeviceId()) return false
  try {
    const reg = await navigator.serviceWorker.getRegistration(SW_URL)
    return !!(await reg?.pushManager.getSubscription())
  } catch {
    return false
  }
}

/** 권한 요청 → VAPID 공개키 조회 → 구독 → 서버 등록. 사용자 동작에서만 부른다. */
export async function enablePush(): Promise<string> {
  if (!pushSupported()) throw new PushError('unsupported')
  const permission = await Notification.requestPermission()
  if (permission !== 'granted') throw new PushError('denied')

  let publicKey: string
  try {
    publicKey = (await unwrap(api.GET('/api/v1/push/vapid-public-key'))).publicKey
  } catch (e) {
    if (e instanceof ApiError && e.code === 'PROVIDER_UNAVAILABLE')
      throw new PushError('unavailable')
    throw e
  }

  const reg = await registration()
  const sub =
    (await reg.pushManager.getSubscription()) ??
    (await reg.pushManager.subscribe({
      userVisibleOnly: true,
      applicationServerKey: vapidKeyToBytes(publicKey),
    }))
  const keys = sub.toJSON().keys
  if (!keys?.p256dh || !keys.auth) throw new PushError('unavailable')

  const { deviceId } = await unwrap(
    api.POST('/api/v1/push/devices', {
      body: { provider: 'web_push', endpoint: sub.endpoint, p256dh: keys.p256dh, auth: keys.auth },
    }),
  )
  storeDeviceId(deviceId)
  return deviceId
}

/** 서버 등록 삭제와 브라우저 구독 해제. 이미 없는 기기(404)는 성공으로 본다. */
export async function disablePush(): Promise<void> {
  const id = storedDeviceId()
  let failure: unknown = null
  if (id) {
    try {
      await unwrap(
        api.DELETE('/api/v1/push/devices/{deviceId}', { params: { path: { deviceId: id } } }),
      )
    } catch (e) {
      if (!(e instanceof ApiError && e.status === 404)) failure = e
    }
  }
  try {
    const reg = pushSupported() ? await navigator.serviceWorker.getRegistration(SW_URL) : undefined
    await (await reg?.pushManager.getSubscription())?.unsubscribe()
  } catch {
    /* 구독 해제는 최선으로 한다 */
  }
  if (!failure) storeDeviceId(null)
  if (failure) throw failure
}

/** 로그아웃 전에 부른다. 실패해도 로그아웃은 막지 않는다. */
export async function unregisterPushOnLogout(): Promise<void> {
  if (!storedDeviceId()) return
  try {
    await disablePush()
  } catch {
    // 서버에 닿지 않아도 이 기기에서는 더 이상 알림을 받지 않도록 로컬 기록은 지운다
    storeDeviceId(null)
  }
}
