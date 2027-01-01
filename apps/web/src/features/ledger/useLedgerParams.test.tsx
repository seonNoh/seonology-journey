import { act, renderHook } from '@testing-library/react'
import { MemoryRouter, useLocation, useNavigate } from 'react-router'
import { describe, expect, it } from 'vitest'
import { useLedgerParams } from './useLedgerParams'

const setup = (url: string, startDay = 1) =>
  renderHook(
    () => ({
      p: useLedgerParams('2027-01-15', startDay),
      search: useLocation().search,
      nav: useNavigate(),
    }),
    {
      wrapper: ({ children }) => <MemoryRouter initialEntries={[url]}>{children}</MemoryRouter>,
    },
  ).result

describe('useLedgerParams', () => {
  it('화면이 다시 그려지기 전에 이어서 바꾼 조건이 모두 남는다', () => {
    const r = setup('/ledger?category=food')
    act(() => {
      const { set } = r.current.p
      set({ payer: 'K' })
      set({ q: '슈퍼' })
      set({ type: 'expense' })
    })
    expect(r.current.p.filters).toMatchObject({
      category: 'food',
      payer: 'K',
      q: '슈퍼',
      type: 'expense',
    })
  })

  it('밖에서 주소를 바꾸면 그 주소에서 이어서 바꾼다', () => {
    const r = setup('/ledger')
    act(() => r.current.p.set({ payer: 'K' }))
    act(() => void r.current.nav('/ledger?trip=T'))
    act(() => r.current.p.set({ q: 'a' }))
    expect(r.current.search).toBe('?trip=T&q=a')
  })

  it('기간을 바꾸면 날짜와 달이 함께 움직인다', () => {
    const r = setup('/ledger')
    expect(r.current.p.filters).toMatchObject({ from: '2027-01-01', to: '2027-01-31' })
    act(() => r.current.p.setView('week'))
    expect(r.current.p.period).toEqual({ from: '2027-01-10', to: '2027-01-16' })
    act(() => r.current.p.move(-1))
    act(() => r.current.p.move(-1))
    expect(r.current.p.period).toEqual({ from: '2026-12-27', to: '2027-01-02' })
    act(() => r.current.p.setView('month'))
    act(() => r.current.p.move(-1))
    expect(r.current.p.month).toBe('2026-12')
    expect(r.current.search).toBe('?month=2026-12')
  })

  it('잘못된 주소는 이번 달로 읽는다', () => {
    const r = setup('/ledger?month=2027-13&view=x&on=2027-02-30&type=opening', 25)
    expect(r.current.p.month).toBe('2026-12')
    expect(r.current.p.view).toBe('month')
    expect(r.current.p.type).toBeUndefined()
  })
})
