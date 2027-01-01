import { describe, expect, it } from 'vitest'
import {
  currencyDigits,
  formatLedgerMoney,
  LEDGER_CURRENCIES,
  minorToGrouped,
  minorToInput,
  parseMinorInput,
  parseMinorSum,
} from './money'

describe('통화의 소수 자리', () => {
  it('엔, 원, 동은 0이고 나머지는 2이다', () => {
    expect(LEDGER_CURRENCIES.filter((c) => currencyDigits(c) === 0)).toEqual(['JPY', 'KRW', 'VND'])
  })
})

describe('parseMinorInput', () => {
  it.each<[string, string, number | null]>([
    ['3482', 'JPY', 3482],
    ['0', 'JPY', 0],
    ['-0', 'JPY', 0],
    ['-1500', 'JPY', -1500],
    ['3,482', 'JPY', 3482],
    ['３，４８２', 'JPY', 3482],
    ['−1500', 'JPY', -1500],
    ['12.', 'JPY', 12],
    ['12.0', 'JPY', null],
    ['12.5', 'JPY', null],
    ['1,234,567', 'KRW', 1234567],
    ['0.5', 'KRW', null],
    ['50000', 'VND', 50000],
    ['12.5', 'USD', 1250],
    ['12.50', 'USD', 1250],
    ['.5', 'USD', 50],
    ['0.01', 'USD', 1],
    ['-0.01', 'USD', -1],
    ['12.345', 'USD', null],
    ['12', 'EUR', 1200],
    ['0.00', 'EUR', 0],
    ['-1,234.56', 'EUR', -123456],
    // 쉼표를 소수점으로 쓴 입력은 1250유로로 읽지 않는다
    ['12,50', 'EUR', null],
    ['', 'JPY', null],
    ['.', 'USD', null],
    ['-', 'USD', null],
    ['1e3', 'JPY', null],
    ['abc', 'JPY', null],
    ['1.2.3', 'USD', null],
  ])('%s %s → %s', (text, currency, minor) => {
    // -0이면 toBe(0)이 실패한다
    expect(parseMinorInput(text, currency)).toBe(minor)
  })

  it('소수 계산이면 어긋나는 금액도 정확하다', () => {
    // 1.15 * 100, 4.35 * 100, 8.2 * 100은 부동소수점에서 정수가 아니다
    for (const [text, minor] of [
      ['1.15', 115],
      ['4.35', 435],
      ['8.2', 820],
      ['1.005', null],
      ['90071992547409.91', Number.MAX_SAFE_INTEGER],
      ['-90071992547409.91', -Number.MAX_SAFE_INTEGER],
      ['90071992547409.92', null],
    ] as const)
      expect(parseMinorInput(text, 'USD'), text).toBe(minor)
  })
})

describe('parseMinorSum', () => {
  it.each<[string, string, number | null]>([
    ['1200', 'JPY', 1200],
    ['1200+300-50', 'JPY', 1450],
    ['-1200+300', 'JPY', -900],
    ['0.1+0.2', 'USD', 30],
    ['1200+', 'JPY', null],
    ['+', 'JPY', null],
    ['1200+-5', 'JPY', null],
    ['1.5+1', 'JPY', null],
    ['', 'JPY', null],
  ])('%s %s → %s', (text, currency, minor) => {
    expect(parseMinorSum(text, currency)).toBe(minor)
  })
})

describe('표시', () => {
  it('입력 문자열과 최소 단위를 서로 바꾼다', () => {
    for (const [minor, currency, text] of [
      [0, 'JPY', '0'],
      [0, 'USD', '0.00'],
      [5, 'USD', '0.05'],
      [-5, 'EUR', '-0.05'],
      [1250, 'USD', '12.50'],
      [-1234567, 'KRW', '-1234567'],
      [Number.MAX_SAFE_INTEGER, 'EUR', '90071992547409.91'],
    ] as const) {
      expect(minorToInput(minor, currency)).toBe(text)
      expect(parseMinorInput(text, currency)).toBe(minor)
    }
  })

  it('언어별 통화 이름을 붙이고 다른 통화는 코드를 붙인다', () => {
    const show = (minor: number, currency: string, locale: string) =>
      formatLedgerMoney({ minor, currency }, locale)
    expect(show(3482, 'JPY', 'ko')).toBe('3,482엔')
    expect(show(3482, 'JPY', 'ja-JP')).toBe('3,482円')
    expect(show(48000, 'KRW', 'ko-KR')).toBe('48,000원')
    expect(show(48000, 'KRW', 'ja')).toBe('48,000ウォン')
    expect(show(1250, 'USD', 'ko')).toBe('12.50 USD')
    expect(show(-123456, 'EUR', 'ja')).toBe('-1,234.56 EUR')
    expect(show(0, 'JPY', 'ko')).toBe('0엔')
    expect(show(999, 'JPY', 'ko')).toBe('999엔')
    expect(show(1000000, 'VND', 'ko')).toBe('1,000,000 VND')
    expect(show(Number.MAX_SAFE_INTEGER, 'USD', 'ko')).toBe('90,071,992,547,409.91 USD')
    expect(minorToGrouped(-1500, 'JPY')).toBe('-1,500')
  })
})
