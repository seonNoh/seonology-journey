import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { qk } from '@/api/keys'
import type { LedgerEntry } from '@/api/types'
import i18n from '@/app/i18n'
import { TransactionRow, type TransactionRowData } from './TransactionRow'

const tx = (over: Partial<TransactionRowData> = {}): TransactionRowData => ({
  id: 'x1',
  type: 'expense',
  status: 'posted',
  booked_on: '2020-12-29',
  total: { minor: 3482, currency: 'JPY' },
  base_minor_jpy: 3482,
  merchant_name: 'スーパー',
  merchant_name_ko: '슈퍼',
  note: null,
  entries: [],
  ...over,
})
function show(props: Partial<React.ComponentProps<typeof TransactionRow>> = {}, hide = false) {
  const qc = new QueryClient({ defaultOptions: { queries: { staleTime: Infinity } } })
  qc.setQueryData(qk.settings, { hide_amounts: hide })
  return render(
    <QueryClientProvider client={qc}>
      <MemoryRouter>
        <TransactionRow transaction={tx()} category="식료품" {...props} />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}
beforeEach(() => i18n.changeLanguage('ko'))

describe('TransactionRow', () => {
  it('가게, 금액, 날짜, 분류를 한 문장으로 읽고 상세로 간다', () => {
    show()
    const link = screen.getByRole('link', {
      name: '슈퍼, 3,482엔, 2020년 12월 29일 화요일, 식료품',
    })
    expect(link).toHaveAttribute('href', '/ledger/x1')
    expect(screen.getByText('3,482엔').parentElement).toHaveClass('tabular-nums', 'text-right')
  })

  it('일본어 화면은 원래 가게 이름을 쓴다', async () => {
    await i18n.changeLanguage('ja')
    show()
    expect(screen.getByText('スーパー')).toBeInTheDocument()
    expect(screen.getByText('3,482円')).toBeInTheDocument()
  })

  it('수입과 환불은 부호를 붙이고 수입만 색을 바꾼다', () => {
    show({ transaction: tx({ type: 'income' }) })
    expect(screen.getByText('+3,482엔')).toHaveClass('text-success-text')
    show({ transaction: tx({ type: 'refund', total: { minor: -900, currency: 'JPY' } }) })
    expect(screen.getByText('+900엔')).toHaveClass('text-text')
    expect(screen.getByText('환불 · 식료품')).toBeInTheDocument()
    show({ transaction: tx({ type: 'adjustment', total: { minor: -70, currency: 'JPY' } }) })
    expect(screen.getByText('-70엔')).toBeInTheDocument()
  })

  it('다른 통화는 엔 금액을 함께 보이고 추정이면 「약」을 붙인다', () => {
    const entries = [{ amount_state: 'estimated' } as LedgerEntry]
    show({
      transaction: tx({ total: { minor: 1250, currency: 'USD' }, base_minor_jpy: 1950, entries }),
    })
    expect(screen.getByText('12.50 USD')).toBeInTheDocument()
    expect(screen.getByText('약 1,950엔')).toBeInTheDocument()
  })

  it('금액 숨김을 켜면 화면과 읽는 문장 모두에 금액이 없다', () => {
    const { container } = show(
      { transaction: tx({ total: { minor: 1250, currency: 'USD' }, base_minor_jpy: 1950 }) },
      true,
    )
    expect(container.innerHTML).toContain('•••••')
    expect(container.innerHTML).not.toMatch(/12\.50|1,950|1950/)
  })

  it('버튼으로 작업을 열어 실행하고 Escape로 닫는다', async () => {
    const onDelete = vi.fn()
    const onCategorize = vi.fn()
    show({ onDelete, onCategorize })
    const more = screen.getByRole('button', { name: '슈퍼 작업' })
    expect(screen.queryByTestId('transaction-actions')).toBeNull()
    await userEvent.click(more)
    await userEvent.click(screen.getByRole('button', { name: '분류 변경' }))
    expect(onCategorize).toHaveBeenCalledTimes(1)
    expect(more).toHaveFocus()
    await userEvent.click(more)
    await userEvent.keyboard('{Escape}')
    expect(screen.queryByTestId('transaction-actions')).toBeNull()
    await userEvent.click(more)
    await userEvent.click(screen.getByRole('button', { name: '삭제' }))
    expect(onDelete).toHaveBeenCalledTimes(1)
  })

  it('손가락으로 왼쪽으로 밀면 열리고 오른쪽으로 밀면 닫힌다', () => {
    show({ onDelete: () => {} })
    const row = screen.getByTestId('transaction-row')
    const swipe = (from: number, to: number, y = 0, pointerType = 'touch') => {
      fireEvent.pointerDown(row, { clientX: from, clientY: 0, pointerType })
      fireEvent.pointerUp(row, { clientX: to, clientY: y, pointerType })
    }
    swipe(200, 100, 150)
    swipe(200, 180)
    swipe(200, 100, 0, 'mouse')
    expect(screen.queryByTestId('transaction-actions')).toBeNull()
    swipe(200, 100)
    expect(screen.getByTestId('transaction-actions')).toBeInTheDocument()
    swipe(100, 200)
    expect(screen.queryByTestId('transaction-actions')).toBeNull()
  })

  it('여러 건 선택은 체크 칸으로 하고 상세로 가지 않는다', async () => {
    const onSelectChange = vi.fn()
    show({ onSelectChange })
    await userEvent.click(screen.getByRole('checkbox', { name: '슈퍼 선택' }))
    expect(onSelectChange).toHaveBeenCalledExactlyOnceWith(true)
  })
})
