import { describe, expect, it } from 'vitest'
import { ApiError } from '@/api/client'
import { ko } from '@/app/locales/ko'
import { errorText } from './useErrorReporter'

const t = (k: string) =>
  (k
    .split('.')
    .reduce<unknown>(
      (cur, p) => (cur as Record<string, unknown> | undefined)?.[p],
      ko as unknown as Record<string, unknown>,
    ) as string) ?? k

describe('errorText', () => {
  it('오류 코드를 사용자 문구로 바꾸고 서버 원문은 쓰지 않는다', () => {
    expect(errorText(t, new ApiError(429, 'RATE_LIMITED', 'raw server text'))).toBe(
      ko.error.RATE_LIMITED,
    )
    expect(errorText(t, new ApiError(403, 'FORBIDDEN', 'raw'))).toBe(ko.error.FORBIDDEN)
  })
  it.each(['NETWORK', 'CURSOR_EXPIRED', 'IDEMPOTENCY_MISMATCH', 'NOT_IMPLEMENTED'] as const)(
    '%s도 서버 원문을 보이지 않는다',
    (code) => {
      const text = errorText(t, new ApiError(400, code, 'raw server text'))
      expect(text).toBe((ko.error as Record<string, unknown>)[code] ?? ko.common.error)
    },
  )
})
