/**
 * 가계부 계산. 서버의 `domain/ledger`와 같은 규칙이다.
 * 금액은 통화의 최소 단위 정수이고, 환산과 나누기는 BigInt 분수로 한 뒤 한 번만 반올림한다.
 */
const EXPONENTS: Record<string, number> = {
  JPY: 0,
  KRW: 0,
  VND: 0,
  USD: 2,
  EUR: 2,
  TWD: 2,
  THB: 2,
  HKD: 2,
  SGD: 2,
  GBP: 2,
  AUD: 2,
}

export const isCurrency = (code: string): boolean => code in EXPONENTS

export interface Rate {
  n: bigint
  d: bigint
}

const abs = (v: bigint) => (v < 0n ? -v : v)

/** 십진수 문자열을 분수로 바꾼다 */
export function parseRate(text: string): Rate {
  const [whole, frac = ''] = text.split('.')
  return { n: BigInt(whole! + frac), d: 10n ** BigInt(frac.length) }
}

export const invert = (r: Rate): Rate => ({ n: r.d, d: r.n })
export const divide = (a: Rate, b: Rate): Rate => ({ n: a.n * b.d, d: a.d * b.n })

/** 절댓값을 반올림하고 부호를 되돌린다. 환불이 원래 거래와 부호만 다르게 된다 */
function round(n: bigint, d: bigint): number {
  const v = (2n * abs(n) + d) / (2n * d)
  return Number(n < 0n ? -v : v)
}

export function rateText(r: Rate, digits = 10): string {
  const scale = 10n ** BigInt(digits)
  const s = ((2n * r.n * scale + r.d) / (2n * r.d)).toString().padStart(digits + 1, '0')
  return `${s.slice(0, -digits)}.${s.slice(-digits)}`.replace(/\.?0+$/, '')
}

/** rate는 통화 1단위의 엔 가격이다. 해외 결제 수수료 3.63%는 363이다 */
export function toJpy(minor: number, currency: string, rate: Rate, feeBps = 0): number {
  const scale = 10n ** BigInt(EXPONENTS[currency]!)
  return round(BigInt(minor) * rate.n * BigInt(10000 + feeBps), rate.d * scale * 10000n)
}

export function fromJpy(jpy: number, currency: string, rate: Rate): number {
  return round(BigInt(jpy) * 10n ** BigInt(EXPONENTS[currency]!) * rate.d, rate.n)
}

export const mulDiv = (a: number, b: number, c: number): number =>
  round(BigInt(a) * BigInt(b), BigInt(c))

export const sum = (values: number[]): number => values.reduce((a, b) => a + b, 0)

/** total을 비율대로 나눈다. 나누어떨어지지 않는 금액은 가장 큰 쪽에 더한다 */
export function allocate(total: number, weights: number[]): number[] {
  const all = BigInt(sum(weights))
  if (all === 0n) return weights.map((_, i) => (i === 0 ? total : 0))
  const parts = weights.map((w) => Number((BigInt(total) * BigInt(w)) / all))
  let largest = 0
  weights.forEach((w, i) => {
    if (Math.abs(w) > Math.abs(weights[largest]!)) largest = i
  })
  parts[largest]! += total - sum(parts)
  return parts
}

/** 품목 금액을 분류별로 더하고 거래 금액에 맞춘다. 두 분류 가운데 작은 쪽이 5% 미만이면 합친다 */
export function splitByCategory(
  items: { category: string; minor: number }[],
  total: number,
): { category: string; minor: number }[] {
  const sums = new Map<string, number>()
  for (const i of items) sums.set(i.category, (sums.get(i.category) ?? 0) + i.minor)
  const list = [...sums]
    .map(([category, minor]) => ({ category, minor }))
    .sort((a, b) => Math.abs(b.minor) - Math.abs(a.minor) || a.category.localeCompare(b.category))
  const parts = allocate(
    total,
    list.map((s) => s.minor),
  )
  const out = list.map((s, i) => ({ category: s.category, minor: parts[i]! }))
  if (out.length === 2 && Math.abs(out[1]!.minor) * 20 < Math.abs(total))
    return [{ category: out[0]!.category, minor: total }]
  return out.filter((s, i) => i === 0 || s.minor !== 0)
}

/** 비율대로 나눈다. 나누어떨어지지 않는 금액은 낸 사람이 부담한다 */
export function computeShares(
  total: number,
  bps: Record<string, number>,
  payer: string,
): Record<string, number> {
  const owed: Record<string, number> = {}
  for (const [sub, share] of Object.entries(bps))
    owed[sub] = Number((BigInt(total) * BigInt(share)) / 10000n)
  owed[payer] = (owed[payer] ?? 0) + total - sum(Object.values(owed))
  return owed
}

/** 중앙값의 두 배. 값이 짝수 개일 때도 정수로 남는다 */
export function doubleMedian(values: number[]): number {
  if (values.length === 0) return 0
  const s = [...values].sort((a, b) => a - b)
  const m = s.length >> 1
  return s.length % 2 ? s[m]! * 2 : s[m - 1]! + s[m]!
}

/** 가게와 품목 이름을 비교용으로 바꾼다 */
export function normName(name: string): string {
  return name
    .normalize('NFKC')
    .replace(/株式会社|有限会社|合同会社|\(株\)|\(有\)|주식회사|유한회사|\(주\)/g, '')
    .replace(/[\s・･.,'"()\-_/−‐-―]/g, '')
    .toLowerCase()
}

/** 정규화한 두 이름의 세 글자 유사도를 10점 만점으로 구한다 */
export function similarity10(a: string, b: string): number {
  const grams = (t: string) => {
    const c = [...`  ${normName(t)} `]
    return new Set(c.slice(2).map((_, i) => c.slice(i, i + 3).join('')))
  }
  const [x, y] = [grams(a), grams(b)]
  const common = [...x].filter((g) => y.has(g)).length
  return mulDiv(common, 10, x.size + y.size - common)
}
