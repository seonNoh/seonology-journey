import { useState } from 'react'
import { act, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import i18n from '@/app/i18n'
import { Sheet } from './Sheet'

const depth = () => (window.history.state as { journeyLayer?: number } | null)?.journeyLayer ?? 0
/** 예약된 기록 맞추기와 popstate가 끝날 때까지 기다린다 */
const settle = () => act(() => new Promise((r) => setTimeout(r, 60)))
const back = async () => {
  act(() => window.history.back())
  await settle()
}

function Harness({ dirty = false, onClosed }: { dirty?: boolean; onClosed?: () => void }) {
  const [open, setOpen] = useState(false)
  const [, rerender] = useState(0)
  return (
    <>
      <button type="button" onClick={() => setOpen(true)}>
        열기
      </button>
      <Sheet
        open={open}
        title="카드"
        dirty={dirty}
        confirmDiscardMessage="카드가 저장되지 않았습니다."
        // 부모가 그릴 때마다 새 함수가 넘어온다
        onClose={() => {
          setOpen(false)
          onClosed?.()
        }}
      >
        <input aria-label="첫째" onChange={() => rerender((n) => n + 1)} />
        <input aria-label="둘째" onChange={() => rerender((n) => n + 1)} />
      </Sheet>
    </>
  )
}

const openSheet = async () => {
  await userEvent.click(screen.getByRole('button', { name: '열기' }))
  await settle()
}

beforeEach(async () => {
  await i18n.changeLanguage('ko')
  window.history.replaceState(null, '', '/trips')
})

describe('Sheet 초점', () => {
  it('부모가 다시 그려도 입력하던 칸에 초점이 남는다', async () => {
    render(<Harness />)
    await openSheet()
    expect(screen.getByLabelText('첫째')).toHaveFocus()
    await userEvent.click(screen.getByLabelText('둘째'))
    await userEvent.keyboard('xyz')
    expect(screen.getByLabelText('둘째')).toHaveValue('xyz')
    expect(screen.getByLabelText('첫째')).toHaveValue('')
  })

  it('닫으면 연 버튼으로 초점이 돌아온다', async () => {
    render(<Harness />)
    await openSheet()
    await userEvent.keyboard('{Escape}')
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(screen.getByRole('button', { name: '열기' })).toHaveFocus()
  })

  it('Tab은 시트 안에서만 돈다', async () => {
    render(<Harness />)
    await openSheet()
    await userEvent.click(screen.getByLabelText('둘째'))
    await userEvent.tab()
    expect(screen.getByRole('button', { name: '닫기' })).toHaveFocus()
    await userEvent.tab({ shift: true })
    expect(screen.getByLabelText('둘째')).toHaveFocus()
  })
})

describe('Sheet 저장하지 않은 내용', () => {
  const ways: [string, () => Promise<void>][] = [
    ['바깥', () => userEvent.click(screen.getByTestId('sheet-backdrop'))],
    ['Escape', async () => void (await userEvent.keyboard('{Escape}'))],
    ['닫기 버튼', () => userEvent.click(screen.getByRole('button', { name: '닫기' }))],
    ['뒤로 가기', back],
  ]

  it.each(ways)('%s: 먼저 묻고, 계속 입력하면 내용이 남는다', async (_, leave) => {
    const onClosed = vi.fn()
    render(<Harness dirty onClosed={onClosed} />)
    await openSheet()
    await userEvent.keyboard('메모')
    await leave()
    expect(screen.getByRole('alertdialog')).toHaveTextContent('카드가 저장되지 않았습니다.')
    expect(onClosed).not.toHaveBeenCalled()

    await userEvent.click(screen.getByTestId('confirm-cancel'))
    await settle()
    expect(screen.queryByRole('alertdialog')).toBeNull()
    expect(screen.getByLabelText('첫째')).toHaveValue('메모')
    expect(depth()).toBe(1)
  })

  it.each(ways)('%s: 닫기를 고르면 닫힌다', async (_, leave) => {
    const onClosed = vi.fn()
    render(<Harness dirty onClosed={onClosed} />)
    await openSheet()
    await leave()
    await userEvent.click(screen.getByTestId('confirm-ok'))
    await settle()
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(onClosed).toHaveBeenCalledTimes(1)
    expect(depth()).toBe(0)
  })

  it('확인 창에서 Escape를 누르면 확인 창만 닫힌다', async () => {
    render(<Harness dirty />)
    await openSheet()
    await userEvent.keyboard('{Escape}')
    await userEvent.keyboard('{Escape}')
    expect(screen.queryByRole('alertdialog')).toBeNull()
    expect(screen.getByRole('dialog')).toBeInTheDocument()
  })

  it('고친 내용이 없으면 묻지 않고 닫는다', async () => {
    render(<Harness />)
    await openSheet()
    await userEvent.click(screen.getByTestId('sheet-backdrop'))
    expect(screen.queryByRole('alertdialog')).toBeNull()
    expect(screen.queryByRole('dialog')).toBeNull()
  })
})

describe('Sheet 뒤로 가기', () => {
  it('화면을 떠나지 않고 시트만 닫는다', async () => {
    render(<Harness />)
    await openSheet()
    expect(depth()).toBe(1)
    await back()
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(window.location.pathname).toBe('/trips')
    expect(depth()).toBe(0)
  })

  it('버튼으로 닫으면 쌓은 기록을 되돌린다', async () => {
    render(<Harness />)
    await openSheet()
    await userEvent.click(screen.getByRole('button', { name: '닫기' }))
    await waitFor(() => expect(depth()).toBe(0))
    expect(window.location.pathname).toBe('/trips')
  })

  it('시트를 닫고 다른 시트를 바로 열어도 새 시트가 남는다', async () => {
    function Swap() {
      const [which, setWhich] = useState<'menu' | 'form' | null>('menu')
      return (
        <>
          <Sheet open={which === 'menu'} title="메뉴" onClose={() => setWhich(null)}>
            <button type="button" onClick={() => setWhich('form')}>
              일정
            </button>
          </Sheet>
          <Sheet open={which === 'form'} title="양식" onClose={() => setWhich(null)}>
            <input aria-label="제목" />
          </Sheet>
        </>
      )
    }
    render(<Swap />)
    await settle()
    await userEvent.click(screen.getByRole('button', { name: '일정' }))
    await settle()
    expect(screen.getByRole('dialog', { name: '양식' })).toBeInTheDocument()
    expect(depth()).toBe(1)
    await back()
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('닫으면서 다른 화면으로 이동하면 이동을 되돌리지 않는다', async () => {
    render(<Harness onClosed={() => window.history.pushState(null, '', '/trips/1')} />)
    await openSheet()
    await userEvent.keyboard('{Escape}')
    await settle()
    expect(window.location.pathname).toBe('/trips/1')
  })
})
