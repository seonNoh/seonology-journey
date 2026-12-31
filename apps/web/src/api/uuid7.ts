/**
 * RFC 9562 UUIDv7. 앞 48비트는 밀리초 시각이고 나머지는 난수이다.
 * 서버는 `Idempotency-Key`로 v7만 받으므로 v4를 만드는 `crypto.randomUUID()`는 쓸 수 없다.
 */
export function uuid7(now: number = Date.now()): string {
  const b = crypto.getRandomValues(new Uint8Array(16))
  let ms = now
  // 48비트 정수는 비트 연산(32비트)으로 나눌 수 없어 나눗셈으로 채운다
  for (let i = 5; i >= 0; i--) {
    b[i] = ms % 256
    ms = Math.floor(ms / 256)
  }
  b[6] = (b[6] & 0x0f) | 0x70
  b[8] = (b[8] & 0x3f) | 0x80
  const h = Array.from(b, (x) => x.toString(16).padStart(2, '0')).join('')
  return `${h.slice(0, 8)}-${h.slice(8, 12)}-${h.slice(12, 16)}-${h.slice(16, 20)}-${h.slice(20)}`
}
