import { useState } from 'react'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { Money } from '@/api/types'
import i18n from '@/app/i18n'
import { MoneyInput } from './MoneyInput'

const seen = vi.fn<(m: Money | null) => void>()
function Harness({
  initial = null,
  unit = 'JPY',
  ...rest
}: {
  initial?: Money | null
  unit?: string
  allowNegative?: boolean
}) {
  const [value, setValue] = useState<Money | null>(initial)
  const [currency, setCurrency] = useState(unit)
  return (
    <>
      <MoneyInput
        label="금액"
        value={value}
        currency={currency}
        currencies={['JPY', 'USD']}
        onCurrencyChange={setCurrency}
        onChange={(m) => {
          seen(m)
          setValue(m)
        }}
        {...rest}
      />
      <button type="button" onClick={() => setValue({ minor: 900, currency })}>
        채우기
      </button>
      <button type="button" onClick={() => setValue(null)}>
        비우기
      </button>
    </>
  )
}
const field = () => screen.getByLabelText('금액')
const last = () => seen.mock.lastCall?.[0]

beforeEach(async () => {
  await i18n.changeLanguage('ko')
  seen.mockReset()
})

describe('MoneyInput', () => {
  it('엔은 소수점을 받지 않고, 벗어나면 쉼표를 넣어 보인다', async () => {
    render(<Harness />)
    await userEvent.type(field(), '12345.6')
    expect(field()).toHaveValue('123456')
    expect(last()).toEqual({ minor: 123456, currency: 'JPY' })
    await userEvent.tab()
    expect(field()).toHaveValue('123,456')
  })

  it('달러는 소수 둘째 자리까지 받고 최소 단위로 알린다', async () => {
    render(<Harness unit="USD" />)
    await userEvent.type(field(), '12.')
    expect(field()).toHaveValue('12.')
    expect(last()).toEqual({ minor: 1200, currency: 'USD' })
    await userEvent.type(field(), '345')
    expect(field()).toHaveValue('12.34')
    expect(last()).toEqual({ minor: 1234, currency: 'USD' })
    await userEvent.clear(field())
    expect(last()).toBeNull()
    await userEvent.type(field(), '7')
    await userEvent.tab()
    expect(field()).toHaveValue('7.00')
  })

  it('더하고 뺀 값을 알리고 벗어나면 결과만 남긴다', async () => {
    render(<Harness />)
    await userEvent.type(field(), '1200')
    await userEvent.click(screen.getByRole('button', { name: '더하기' }))
    expect(field()).toHaveFocus()
    expect(last()).toBeNull()
    expect(field()).toHaveAttribute('aria-invalid', 'false')
    await userEvent.keyboard('300')
    await userEvent.click(screen.getByRole('button', { name: '빼기' }))
    await userEvent.keyboard('50')
    expect(last()).toEqual({ minor: 1450, currency: 'JPY' })
    expect(screen.getByText('= 1,450엔')).toBeInTheDocument()
    await userEvent.tab()
    expect(field()).toHaveValue('1,450')
  })

  it('음수는 허용한 칸에서만 받는다', async () => {
    const { unmount } = render(<Harness />)
    await userEvent.type(field(), '100-300')
    expect(last()).toBeNull()
    expect(field()).toHaveAttribute('aria-invalid', 'true')
    unmount()
    render(<Harness allowNegative />)
    await userEvent.click(screen.getByRole('button', { name: '빼기' }))
    await userEvent.keyboard('300')
    expect(last()).toEqual({ minor: -300, currency: 'JPY' })
  })

  it('통화를 바꾸면 자리를 맞추고, 값이 달라지면 고치지 않고 알린다', async () => {
    render(<Harness unit="USD" initial={{ minor: 1200, currency: 'USD' }} />)
    const unit = screen.getByRole('combobox', { name: '통화' })
    await userEvent.selectOptions(unit, 'JPY')
    expect(last()).toEqual({ minor: 12, currency: 'JPY' })
    expect(field()).toHaveValue('12')
    await userEvent.selectOptions(unit, 'USD')
    expect(last()).toEqual({ minor: 1200, currency: 'USD' })
    await userEvent.type(field(), '.50')
    await userEvent.selectOptions(unit, 'JPY')
    expect(last()).toBeNull()
    expect(field()).toHaveAttribute('aria-invalid', 'true')
    expect(screen.getByText('JPY 금액은 소수 없이 입력해 주세요.')).toBeInTheDocument()
    // 지워서 고칠 수 있다
    await userEvent.type(field(), '{Backspace}{Backspace}{Backspace}')
    expect(last()).toEqual({ minor: 12, currency: 'JPY' })
  })

  it('밖에서 바꾼 값을 따른다', async () => {
    render(<Harness />)
    await userEvent.type(field(), '50')
    await userEvent.click(screen.getByRole('button', { name: '채우기' }))
    expect(field()).toHaveValue('900')
    await userEvent.click(screen.getByRole('button', { name: '비우기' }))
    expect(field()).toHaveValue('')
  })

  it('숫자가 아닌 글자와 잘못 붙은 쉼표를 값으로 읽지 않는다', async () => {
    render(<Harness unit="USD" />)
    await userEvent.type(field(), 'a1b')
    expect(field()).toHaveValue('1')
    await userEvent.clear(field())
    await userEvent.click(field())
    await userEvent.paste('12,50')
    expect(last()).toBeNull()
    await userEvent.clear(field())
    await userEvent.paste('1,234.50')
    expect(last()).toEqual({ minor: 123450, currency: 'USD' })
  })
})
