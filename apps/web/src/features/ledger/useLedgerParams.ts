import { useCallback, useEffect, useMemo, useRef } from 'react'
import { useSearchParams } from 'react-router'
import type { TransactionFilters } from '@/api/ledger'
import type { TransactionType } from '@/api/types'
import { isLocalDate } from '@/components/DateField'
import {
  addDays,
  isMonth,
  monthOf,
  monthPeriod,
  periodOf,
  shiftMonth,
  VIEWS,
  type View,
} from './model'

/** 목록에서 고르는 종류. 조정과 시작 잔액은 「전체」에만 나온다 */
export const LIST_TYPES = [
  'expense',
  'income',
  'transfer',
  'refund',
] as const satisfies readonly TransactionType[]

type Key = 'month' | 'category' | 'trip' | 'payer' | 'view' | 'on' | 'type' | 'q'

/** 가계부의 조건은 모두 주소에 둔다. 새로 고치거나 상세에서 돌아와도 그대로이다 */
export function useLedgerParams(today: string, startDay: number) {
  const [sp, setSp] = useSearchParams()
  const get = (key: Key) => sp.get(key) ?? undefined

  const view: View = VIEWS.find((v) => v === sp.get('view')) ?? 'month'
  const rawMonth = sp.get('month')
  const rawOn = sp.get('on')
  const thisMonth = monthOf(today, startDay)
  const onDate = rawOn && isLocalDate(rawOn) ? rawOn : null
  const month = isMonth(rawMonth) ? rawMonth : onDate ? monthOf(onDate, startDay) : thisMonth
  // 날짜를 고르지 않았으면 이번 달은 오늘, 다른 달은 첫날이다
  const on = onDate ?? (month === thisMonth ? today : monthPeriod(month, startDay).from)
  const type = LIST_TYPES.find((x) => x === sp.get('type'))
  const category = get('category')
  const trip = get('trip')
  const payer = get('payer')
  const q = get('q')

  // 주소는 늦게 그려지므로, 그 사이에 바꾼 조건을 이전 주소로 덮지 않게 보낸 주소를 기억한다
  const latest = useRef(sp)
  const sent = useRef<string[]>([])
  useEffect(() => {
    const at = sent.current.indexOf(sp.toString())
    sent.current = at < 0 ? [] : sent.current.slice(at + 1)
    if (sent.current.length === 0) latest.current = sp
  }, [sp])
  const set = useCallback(
    (patch: Partial<Record<Key, string | undefined>>) => {
      const next = new URLSearchParams(latest.current)
      for (const [key, value] of Object.entries(patch))
        if (value) next.set(key, value)
        else next.delete(key)
      latest.current = next
      sent.current.push(next.toString())
      setSp(next, { replace: true })
    },
    [setSp],
  )

  const period = periodOf(view, on, month, startDay)
  const { from, to } = period
  const filters = useMemo<TransactionFilters>(
    () => ({ from, to, type, category, trip, payer, q }),
    [from, to, type, category, trip, payer, q],
  )

  const goTo = (date: string) => set({ on: date, month: monthOf(date, startDay) })
  const move = (step: 1 | -1) => {
    if (view === 'day') goTo(addDays(on, step))
    else if (view === 'week') goTo(addDays(on, step * 7))
    else set({ month: shiftMonth(month, view === 'month' ? step : step * 12), on: undefined })
  }
  const setView = (next: View) =>
    set({
      view: next === 'month' ? undefined : next,
      on: next === 'day' || next === 'week' ? on : undefined,
      month,
    })

  return { view, month, on, type, category, trip, payer, q, period, filters, set, move, setView }
}

export type LedgerParams = ReturnType<typeof useLedgerParams>
