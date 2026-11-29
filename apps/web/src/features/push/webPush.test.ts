import { describe, expect, it } from 'vitest'
import { vapidKeyToBytes } from './webPush'

describe('webPush', () => {
  it('URL-safe Base64 VAPID 공개키를 바이트로 바꾼다', () => {
    // 65바이트 비압축 P-256 점(0x04 접두어). `-`·`_` 문자와 패딩 없는 길이를 모두 거친다
    const bytes = new Uint8Array(65)
    bytes[0] = 4
    for (let i = 1; i < 65; i++) bytes[i] = (i * 37 + 251) % 256
    const b64 = btoa(String.fromCharCode(...bytes))
      .replace(/\+/g, '-')
      .replace(/\//g, '_')
      .replace(/=+$/, '')
    expect(b64).toMatch(/[-_]/)
    expect(Array.from(vapidKeyToBytes(b64))).toEqual(Array.from(bytes))
  })
})
