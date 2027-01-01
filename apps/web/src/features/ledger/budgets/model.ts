import type { Budget, BudgetInput, LedgerCategory, LedgerSummary } from '@/api/types'
import { jpy } from '@/lib/money'
import { categorySpent, medianMinor } from '../model'

export type Rollover = Budget['rollover']
export const ROLLOVERS: readonly Rollover[] = ['none', 'surplus', 'both']

/** 저장 요청은 그달의 예산 전체를 바꾸므로 고치지 않은 줄도 그대로 보낸다 */
export const toInput = (b: Budget): BudgetInput => ({
  category_id: b.category_id ?? null,
  owner_sub: b.owner_sub ?? null,
  amount: b.amount,
  rollover: b.rollover,
})

/** 같은 분류, 같은 사람의 예산은 하나이다 */
export const keyOf = (b: Pick<BudgetInput, 'category_id' | 'owner_sub'>) =>
  `${b.category_id ?? ''}/${b.owner_sub ?? ''}`

export function withBudget(list: readonly BudgetInput[], next: BudgetInput): BudgetInput[] {
  const key = keyOf(next)
  return list.some((b) => keyOf(b) === key)
    ? list.map((b) => (keyOf(b) === key ? next : b))
    : [...list, next]
}

export const withoutBudget = (list: readonly BudgetInput[], key: string) =>
  list.filter((b) => keyOf(b) !== key)

/**
 * 지난 세 달의 중앙값으로 만든 예산. 기록이 없는 달은 빼고 센다.
 * 분류별 예산이 있으면 그 분류만, 없으면 지출이 있던 모든 분류를 채운다. 내 개인 예산은 그대로 둔다.
 */
export function medianBudgets(
  current: readonly BudgetInput[],
  past: readonly LedgerSummary[],
  categories: readonly LedgerCategory[],
): BudgetInput[] {
  const used = past.filter((s) => s.categories.some((c) => c.count > 0))
  if (used.length === 0) return [...current]
  const shared = current.filter((b) => !b.owner_sub)
  const old = new Map(shared.map((b) => [b.category_id ?? '', b]))
  const chosen = shared.flatMap((b) => (b.category_id ? [b.category_id] : []))
  const ids =
    chosen.length > 0
      ? chosen
      : [...new Set(used.flatMap((s) => s.categories.map((c) => c.category_id)))]
  const fill = (id: string | null, values: number[]): BudgetInput[] => {
    const minor = medianMinor(values)
    if (minor <= 0) return old.has(id ?? '') ? [old.get(id ?? '')!] : []
    return [
      {
        category_id: id,
        owner_sub: null,
        amount: jpy(minor),
        rollover: old.get(id ?? '')?.rollover ?? 'none',
      },
    ]
  }
  return [
    ...fill(
      null,
      used.map((s) => s.expense_minor_jpy),
    ),
    ...ids.flatMap((id) =>
      fill(
        id,
        used.map((s) => categorySpent(id, s, categories)),
      ),
    ),
    ...current.filter((b) => b.owner_sub),
  ]
}
