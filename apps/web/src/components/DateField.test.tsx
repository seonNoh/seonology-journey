import { fireEvent, render, screen } from '@testing-library/react'
import { beforeEach, expect, it, vi } from 'vitest'
import i18n from '@/app/i18n'
import { DateField, isLocalDate } from './DateField'

beforeEach(() => i18n.changeLanguage('ko'))

it('달력에 있는 현지 날짜만 받는다', () => {
  expect(isLocalDate('2028-02-29')).toBe(true)
  expect(isLocalDate('2027-02-29')).toBe(false)
  expect(isLocalDate('2027-2-1')).toBe(false)
  expect(isLocalDate('')).toBe(false)
})

it('고른 날짜를 그대로 알리고 읽는 날짜를 함께 보인다', () => {
  const onChange = vi.fn()
  render(<DateField label="날짜" value="2020-12-29" onChange={onChange} />)
  expect(screen.getByText('2020년 12월 29일 화요일')).toBeInTheDocument()
  fireEvent.change(screen.getByLabelText('날짜'), { target: { value: '2020-12-31' } })
  expect(onChange).toHaveBeenCalledExactlyOnceWith('2020-12-31')
})

it('비울 수 없는 칸은 비운 채 벗어나면 이전 날짜로 돌아간다', () => {
  const onChange = vi.fn()
  render(<DateField label="날짜" value="2020-12-29" onChange={onChange} />)
  const input = screen.getByLabelText('날짜')
  fireEvent.change(input, { target: { value: '' } })
  expect(input).toHaveValue('')
  fireEvent.blur(input)
  expect(input).toHaveValue('2020-12-29')
  expect(onChange).not.toHaveBeenCalled()
})

it('비울 수 있는 칸은 null을 알리고, 범위 밖의 날짜는 알리지 않는다', () => {
  const onChange = vi.fn()
  render(
    <DateField label="날짜" value="2020-12-29" min="2020-12-01" clearable onChange={onChange} />,
  )
  const input = screen.getByLabelText('날짜')
  fireEvent.change(input, { target: { value: '2020-11-30' } })
  expect(onChange).not.toHaveBeenCalled()
  expect(input).toHaveAttribute('aria-invalid', 'true')
  fireEvent.change(input, { target: { value: '' } })
  expect(onChange).toHaveBeenCalledExactlyOnceWith(null)
})
