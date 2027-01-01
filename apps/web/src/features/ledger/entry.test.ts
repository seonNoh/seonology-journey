import { describe, expect, it } from 'vitest'
import type {
  CategoryRule,
  LedgerAccount,
  LedgerCategory,
  Merchant,
  Transaction,
  Trip,
} from '@/api/types'
import {
  frequentMerchants,
  guessAccount,
  guessCategory,
  moved,
  paidFrom,
  tripCurrency,
  tripOn,
} from './entry'

const category = (id: string, flow = 'expense') => ({ id, flow }) as LedgerCategory
const categories = [
  category('food'),
  category('living'),
  category('fun'),
  category('pay', 'income'),
]
const rule = (over: Partial<CategoryRule>) =>
  ({
    field: 'merchant',
    operator: 'equals',
    value: '中央スーパー',
    category_id: 'food',
    priority: 100,
    source: 'user',
    enabled: true,
    ...over,
  }) as CategoryRule
const tx = (over: Partial<Transaction> & { account?: string; category?: string }) =>
  ({
    type: 'expense',
    total: { minor: 100, currency: 'JPY' },
    entries: [{ account_id: over.account ?? 'card' }],
    splits: [{ category_id: over.category ?? 'fun' }],
    ...over,
  }) as Transaction
const guess = (over: Partial<Parameters<typeof guessCategory>[0]>) =>
  guessCategory({ type: 'expense', name: '', rules: [], recent: [], categories, ...over })

describe('저장할 계정 금액', () => {
  it('환율이 있으면 계정만 보내고 서버가 환산한다', () => {
    expect(paidFrom('expense', { minor: 1250, currency: 'USD' }, 'a', null)).toEqual({
      account_id: 'a',
    })
  })
  it('환율이 없는 통화는 엔 금액과 원래 금액의 부호를 맞춰 보낸다', () => {
    const total = { minor: 12_000, currency: 'TWD' }
    expect(paidFrom('expense', total, 'a', 580)).toEqual({
      entries: [
        { account_id: 'a', amount_minor: -580, original: { minor: -12_000, currency: 'TWD' } },
      ],
    })
    expect(paidFrom('refund', total, 'a', 580)).toEqual({
      entries: [
        { account_id: 'a', amount_minor: 580, original: { minor: 12_000, currency: 'TWD' } },
      ],
    })
  })
  it('이체는 나간 계정이 음수이다', () => {
    expect(moved('a', 1000, 'b', 9200)).toEqual([
      { account_id: 'a', amount_minor: -1000 },
      { account_id: 'b', amount_minor: 9200 },
    ])
  })
})

describe('기본값', () => {
  it('분류는 사람이 만든 규칙, 배운 규칙, 가게, 같은 가게, 최근 순서이다', () => {
    const merchant = { default_category_id: 'living' } as Merchant
    const recent = [tx({ category: 'fun' }), tx({ category: 'living', merchant_name: 'カフェ' })]
    const name = '中央 スーパー'
    expect(
      guess({
        name,
        merchant,
        recent,
        rules: [rule({ source: 'learned', category_id: 'fun', priority: 1 }), rule({})],
      }),
    ).toBe('food')
    expect(guess({ name, merchant, recent, rules: [rule({ enabled: false })] })).toBe('living')
    expect(guess({ name: 'カフェ', recent })).toBe('living')
    expect(guess({ name: '새 가게', recent })).toBe('fun')
    expect(guess({})).toBeUndefined()
  })
  it('수입에는 수입 분류만 쓴다', () => {
    const recent = [tx({}), tx({ type: 'income', category: 'pay' })]
    expect(guess({ type: 'income', recent, rules: [rule({})], name: '中央スーパー' })).toBe('pay')
  })
  it('계정은 같은 가게, 같은 통화, 그 통화의 계정 순서이다', () => {
    const accounts = [
      { id: 'card', currency: 'JPY' },
      { id: 'cash', currency: 'JPY' },
      { id: 'won', currency: 'KRW' },
    ] as LedgerAccount[]
    const recent = [tx({ account: 'gone' }), tx({ account: 'cash', merchant_name: '카페' })]
    const pick = (name: string, currency: string, list = recent) =>
      guessAccount({ name, currency, recent: list, accounts })
    expect(pick('카페', 'JPY')).toBe('cash')
    expect(pick('', 'JPY')).toBe('cash')
    expect(pick('', 'KRW')).toBe('won')
    expect(pick('', 'JPY', [])).toBe('card')
  })
  it('여행 기간과 여행지의 통화', () => {
    const seoul = {
      id: 't',
      start_date: '2027-01-01',
      end_date: '2027-01-03',
      timezone: 'Asia/Seoul',
    } as Trip
    expect(tripOn('2027-01-03', [seoul])).toBe(seoul)
    expect(tripOn('2027-01-04', [seoul])).toBeUndefined()
    expect(tripCurrency(seoul, [])).toBe('KRW')
    const unknown = { ...seoul, timezone: 'Africa/Cairo' }
    expect(tripCurrency(unknown, [])).toBeUndefined()
    expect(
      tripCurrency(unknown, [tx({ trip_id: 't', total: { minor: 1, currency: 'USD' } })]),
    ).toBe('USD')
  })
  it('가게 후보는 많이 간 순서이다', () => {
    const shop = (id: string) => tx({ merchant_id: id, merchant_name: id })
    expect(frequentMerchants([shop('a'), shop('b'), shop('b'), tx({})]).map((m) => m.id)).toEqual([
      'b',
      'a',
    ])
  })
})
