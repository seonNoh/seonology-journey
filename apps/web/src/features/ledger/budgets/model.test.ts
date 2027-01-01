import { describe, expect, it } from 'vitest'
import type { BudgetInput, LedgerCategory, LedgerSummary } from '@/api/types'
import { jpy } from '@/lib/money'
import { keyOf, medianBudgets, withBudget, withoutBudget } from './model'

const budget = (category_id: string | null, minor: number, over: Partial<BudgetInput> = {}) => ({
  category_id,
  owner_sub: null,
  amount: jpy(minor),
  rollover: 'none' as const,
  ...over,
})
const past = (total: number, food: number) =>
  ({
    expense_minor_jpy: total,
    categories: total === 0 ? [] : [{ category_id: 'food', spent_minor_jpy: food, count: 1 }],
  }) as unknown as LedgerSummary
const categories = [{ id: 'food', parent_id: null }] as LedgerCategory[]

describe('예산 목록', () => {
  it('같은 분류와 사람의 예산은 바꾸고, 다르면 더한다', () => {
    const list = [budget(null, 100), budget('food', 10)]
    expect(withBudget(list, budget('food', 20))[1].amount.minor).toBe(20)
    expect(withBudget(list, budget('food', 5, { owner_sub: 'me' }))).toHaveLength(3)
    expect(withoutBudget(list, keyOf(list[1]))).toEqual([list[0]])
  })
})

describe('지난 3개월 중앙값', () => {
  it('예산이 없으면 지출이 있던 분류를 모두 채운다', () => {
    expect(medianBudgets([], [past(300, 30), past(100, 10), past(200, 20)], categories)).toEqual([
      budget(null, 200),
      budget('food', 20),
    ])
  })
  it('기록이 없는 달은 세지 않고, 이월 방식과 내 개인 예산은 남긴다', () => {
    const mine = budget('food', 7, { owner_sub: 'me' })
    const current = [budget('food', 1, { rollover: 'both' }), mine]
    expect(medianBudgets(current, [past(0, 0), past(100, 10), past(201, 21)], categories)).toEqual([
      budget(null, 151),
      budget('food', 16, { rollover: 'both' }),
      mine,
    ])
  })
  it('지출이 없던 분류의 예산은 0으로 만들지 않는다', () => {
    const current = [budget('living', 500)]
    expect(medianBudgets(current, [past(100, 10)], categories)).toContainEqual(current[0])
  })
  it('기록이 전혀 없으면 그대로이다', () => {
    const current = [budget('food', 1)]
    expect(medianBudgets(current, [past(0, 0)], categories)).toEqual(current)
  })
})
