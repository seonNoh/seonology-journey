import type { Money } from '@/api/types'

/**
 * 가계부 금액. API의 `Money.minor`는 통화의 최소 단위 정수이다(엔과 원은 1, 달러는 센트).
 * 문자열과 BigInt로만 바꾸며 소수로 계산하지 않는다.
 * `format.ts`의 `formatAmount`는 주 단위 금액(12.50)을 받으므로 `minor`를 넣으면 달러가 100배가 된다.
 */

/** 서버가 저장할 수 있는 통화(`0008_ledger.sql`의 `currencies`). 자주 쓰는 순서 */
export const LEDGER_CURRENCIES = [
  'JPY',
  'KRW',
  'USD',
  'EUR',
  'TWD',
  'THB',
  'VND',
  'HKD',
  'SGD',
  'GBP',
  'AUD',
] as const

/** 소수를 쓰지 않는 통화. 나머지는 소수 둘째 자리까지 쓴다 */
const NO_FRACTION: readonly string[] = ['JPY', 'KRW', 'VND']

export function currencyDigits(currency: string): 0 | 2 {
  return NO_FRACTION.includes(currency) ? 0 : 2
}

/** 전각 숫자와 기호를 반각으로 바꾸고 빈칸을 지운다 */
export function normalizeMoneyText(text: string): string {
  return text
    .normalize('NFKC')
    .replace(/\s/g, '')
    .replace(/[−–ー]/g, '-')
}

/** 1,234처럼 세 자리마다 찍은 쉼표만 받는다. 「12,50」을 1250으로 읽지 않는다 */
const NUMBER = /^([+-]?)(\d+|\d{1,3}(?:,\d{3})+)?(?:\.(\d*))?$/

function toMinor(text: string, digits: number): bigint | null {
  const m = NUMBER.exec(text)
  if (!m) return null
  const [, sign, whole = '', fraction = ''] = m
  if (!whole && !fraction) return null
  if (fraction.length > digits) return null
  const value = BigInt(whole.replaceAll(',', '') + fraction.padEnd(digits, '0'))
  return sign === '-' ? -value : value
}

/** JSON의 숫자로 정확히 보낼 수 있는 범위를 넘으면 null이다 */
function toSafeNumber(value: bigint): number | null {
  const n = Number(value)
  return Number.isSafeInteger(n) ? n : null
}

/** 입력 문자열을 최소 단위 정수로 바꾼다. 비었거나, 숫자가 아니거나, 통화의 소수 자리를 넘으면 null이다 */
export function parseMinorInput(text: string, currency: string): number | null {
  const value = toMinor(normalizeMoneyText(text), currencyDigits(currency))
  return value === null ? null : toSafeNumber(value)
}

/** `1200+300-50`처럼 더하고 뺀 입력의 값. 식이 끝나지 않았으면 null이다 */
export function parseMinorSum(text: string, currency: string): number | null {
  const terms = normalizeMoneyText(text).match(/[+-]?[^+-]+|[+-]/g)
  if (!terms) return null
  let sum = 0n
  for (const term of terms) {
    const value = toMinor(term, currencyDigits(currency))
    if (value === null) return null
    sum += value
  }
  return toSafeNumber(sum)
}

function decimal(minor: number, currency: string, group: boolean): string {
  const digits = currencyDigits(currency)
  const value = BigInt(minor)
  const abs = (value < 0n ? -value : value).toString().padStart(digits + 1, '0')
  const at = abs.length - digits
  const whole = group ? abs.slice(0, at).replace(/\B(?=(\d{3})+$)/g, ',') : abs.slice(0, at)
  return `${value < 0n ? '-' : ''}${whole}${digits ? `.${abs.slice(at)}` : ''}`
}

/** 단위 없이 쉼표만 넣은 숫자. `1,234`, `12.50` */
export function minorToGrouped(minor: number, currency: string): string {
  return decimal(minor, currency, true)
}

/** 최소 단위 정수를 입력 칸의 문자열로 바꾼다. 쉼표는 넣지 않는다 */
export function minorToInput(minor: number, currency: string): string {
  return decimal(minor, currency, false)
}

/** 화면의 금액: `3,482엔`과 `3,482円`, `48,000원`과 `48,000ウォン`, 다른 통화는 `12.50 USD` */
export function formatLedgerMoney(money: Money, locale: string): string {
  const ja = locale.startsWith('ja')
  const n = decimal(money.minor, money.currency, true)
  if (money.currency === 'JPY') return `${n}${ja ? '円' : '엔'}`
  if (money.currency === 'KRW') return `${n}${ja ? 'ウォン' : '원'}`
  return `${n} ${money.currency}`
}

/** 요약과 정산처럼 `*_minor_jpy`로 오는 엔 금액 */
export const jpy = (minor: number): Money => ({ minor, currency: 'JPY' })
