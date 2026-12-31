import { generateKeyPairSync } from 'node:crypto'
import { bad, notFound, route } from '../http'
import { store } from '../store'
import { uuidv7 } from '../util'

/** 실제 P-256 공개키(비압축 65바이트)를 VAPID 공개키로 내보낸다. 개인키는 쓰지 않는다 */
const VAPID_PUBLIC = (() => {
  const jwk = generateKeyPairSync('ec', { namedCurve: 'prime256v1' }).publicKey.export({
    format: 'jwk',
  }) as { x: string; y: string }
  return Buffer.concat([
    Buffer.from([4]),
    Buffer.from(jwk.x, 'base64url'),
    Buffer.from(jwk.y, 'base64url'),
  ]).toString('base64url')
})()

export const VAPID_PUBLIC_KEY = VAPID_PUBLIC

route('GET', '/api/v1/push/vapid-public-key', 'getVAPIDPublicKey', () => ({
  status: 200,
  body: { publicKey: VAPID_PUBLIC },
}))

route('POST', '/api/v1/push/devices', 'registerPushDevice', (c) => {
  const b = c.body
  if (b.provider === 'web_push' && (!b.endpoint || !b.p256dh || !b.auth))
    throw bad('web_push는 endpoint·p256dh·auth가 필요합니다.')
  if (b.provider === 'fcm' && !b.token) throw bad('fcm은 token이 필요합니다.')
  const id = uuidv7()
  store.pushDevices.set(id, { id, user: c.user, ...b })
  return { status: 201, body: { deviceId: id } }
})

route('DELETE', '/api/v1/push/devices/{deviceId}', 'deletePushDevice', (c) => {
  const d = store.pushDevices.get(c.params.deviceId!)
  if (!d || d.user !== c.user) throw notFound('기기')
  store.pushDevices.delete(d.id)
  return { status: 204 }
})
