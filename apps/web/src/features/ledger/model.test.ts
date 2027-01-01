import { describe, expect, it } from 'vitest'
import type { LedgerCategory, LedgerSummary, Transaction } from '@/api/types'
import {
  bpsToText,
  categorySpent,
  distinctCategories,
  groupByDay,
  medianMinor,
  monthOf,
  monthPeriod,
  percentOf,
  periodOf,
  shortRate,
  spentBy,
  textToBps,
} from './model'

const tx = (over: Partial<Transaction>) =>
  ({
    id: 'x',
    type: 'expense',
    status: 'posted',
    booked_on: '2027-01-02',
    splits: [{ category_id: 'food', base_minor_jpy: 1000 }],
    ...over,
  }) as Transaction
const categories = [
  { id: 'food', parent_id: null },
  { id: 'grocery', parent_id: 'food' },
  { id: 'living', parent_id: null },
] as LedgerCategory[]
const row = (category_id: string, spent: number, budget: number | null = null) => ({
  category_id,
  spent_minor_jpy: spent,
  budget_minor_jpy: budget,
  previous_minor_jpy: 0,
  count: 1,
})
const summary = (...rows: ReturnType<typeof row>[]) => ({ categories: rows }) as LedgerSummary

describe('기간', () => {
  it('월 시작일을 적용한 달과 기간', () => {
    expect(monthOf('2027-01-24', 25)).toBe('2026-12')
    expect(monthOf('2027-01-25', 25)).toBe('2027-01')
    expect(monthPeriod('2026-12', 25)).toEqual({ from: '2026-12-25', to: '2027-01-24' })
    expect(monthPeriod('2028-02', 1)).toEqual({ from: '2028-02-01', to: '2028-02-29' })
  })
  it('일, 주, 월, 년', () => {
    const at = (view: 'day' | 'week' | 'month' | 'year', start = 1) =>
      periodOf(view, '2027-01-01', '2027-01', start)
    expect(at('day')).toEqual({ from: '2027-01-01', to: '2027-01-01' })
    // 2027-01-01은 금요일이다
    expect(at('week')).toEqual({ from: '2026-12-27', to: '2027-01-02' })
    expect(at('month')).toEqual({ from: '2027-01-01', to: '2027-01-31' })
    expect(at('year', 25)).toEqual({ from: '2027-01-25', to: '2028-01-24' })
  })
})

describe('합계', () => {
  it('환불은 빼고 이체와 취소한 거래는 세지 않는다', () => {
    const refund = tx({
      type: 'refund',
      splits: [{ category_id: 'food', base_minor_jpy: -300 }] as Transaction['splits'],
    })
    expect(spentBy(tx({}))).toBe(1000)
    expect(spentBy(refund)).toBe(-300)
    expect(spentBy(tx({ type: 'transfer' }))).toBe(0)
    expect(spentBy(tx({ status: 'voided' }))).toBe(0)
    expect(spentBy(tx({}), new Set(['living']))).toBe(0)
  })
  it('날짜별로 묶고 날짜마다 더한다', () => {
    const groups = groupByDay([tx({}), tx({}), tx({ booked_on: '2027-01-01' })])
    expect(groups.map((g) => [g.date, g.items.length, g.spent])).toEqual([
      ['2027-01-02', 2, 2000],
      ['2027-01-01', 1, 1000],
    ])
  })
  it('예산이 있는 상위 분류의 금액에는 하위 분류가 들어 있어 두 번 세지 않는다', () => {
    const with_ = summary(row('food', 500, 1000), row('grocery', 200), row('living', 50))
    expect(categorySpent('food', with_, categories)).toBe(500)
    expect(distinctCategories(with_, categories).map((c) => c.category_id)).toEqual([
      'food',
      'living',
    ])
    const without = summary(row('food', 300), row('grocery', 200))
    expect(categorySpent('food', without, categories)).toBe(500)
    expect(distinctCategories(without, categories)).toHaveLength(2)
  })
  it('중앙값과 퍼센트는 정수로 구한다', () => {
    expect(medianMinor([])).toBe(0)
    expect(medianMinor([30, 10, 20])).toBe(20)
    expect(medianMinor([10, 11])).toBe(11)
    expect(medianMinor([9_007_199_254_740_991, 9_007_199_254_740_989])).toBe(9_007_199_254_740_990)
    expect(percentOf(199, 200)).toBe(99)
    expect(percentOf(300, 200)).toBe(150)
    expect(percentOf(1, 0)).toBe(0)
  })
})

describe('비율과 환율의 글자', () => {
  it('퍼센트를 10000분의 1 단위 정수로 주고받는다', () => {
    for (const [text, bps] of [
      ['3.63', 363],
      ['50', 5000],
      ['0', 0],
      ['100', 10_000],
      ['33.3', 3330],
    ] as const) {
      expect(textToBps(text)).toBe(bps)
      expect(bpsToText(bps)).toBe(text)
    }
    for (const bad of ['', '-1', '100.01', '1.234', 'abc']) expect(textToBps(bad), bad).toBeNull()
  })
  it('환율은 자르기만 하고 계산하지 않는다', () => {
    expect(shortRate('0.108225108225108225')).toBe('0.108225')
    expect(shortRate('156.250000')).toBe('156.25')
    expect(shortRate('1')).toBe('1')
  })
})
