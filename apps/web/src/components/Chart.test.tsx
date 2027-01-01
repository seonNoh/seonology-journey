import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import i18n from '@/app/i18n'
import { BarChart, LineChart, RatioBar, SpendCalendar } from './Chart'

const yen = (v: number) => `${v}엔`
/** 표의 줄마다 칸의 글자 */
const cells = () =>
  within(screen.getByRole('table'))
    .getAllByRole('row')
    .map((r) => Array.from(r.children, (c) => c.textContent))

beforeEach(() => i18n.changeLanguage('ko'))

describe('차트', () => {
  it('막대는 값의 비율로 그리고 같은 값의 표를 항상 둔다', async () => {
    const { container } = render(
      <BarChart
        title="일별 지출"
        format={yen}
        points={[
          { label: '1일', value: 100 },
          { label: '2일', value: 50 },
          { label: '3일', value: 0 },
        ]}
      />,
    )
    const heights = [...container.querySelectorAll('rect')].map((r) => r.getAttribute('height'))
    expect(heights).toEqual(['100', '50', '0'])
    expect(container.querySelector('svg')!.closest('[aria-hidden]')).not.toBeNull()
    expect(cells()).toEqual([
      ['항목', '금액'],
      ['1일', '100엔'],
      ['2일', '50엔'],
      ['3일', '0엔'],
    ])
    const table = screen.getByRole('table').parentElement
    expect(table).toHaveClass('sr-only')
    await userEvent.click(screen.getByRole('button', { name: '표로 보기' }))
    expect(table).not.toHaveClass('sr-only')
    expect(screen.getByRole('button', { name: '표 닫기' })).toHaveAttribute('aria-expanded', 'true')
  })

  it('환불이 더 많은 날은 0 아래로 그린다', () => {
    const { container } = render(
      <BarChart
        title="일별 지출"
        format={yen}
        points={[
          { label: '1일', value: 100 },
          { label: '2일', value: -100 },
        ]}
      />,
    )
    const [up, down] = container.querySelectorAll('rect')
    expect([up.getAttribute('y'), up.getAttribute('height')]).toEqual(['0', '50'])
    expect([down.getAttribute('y'), down.getAttribute('height')]).toEqual(['50', '50'])
  })

  it('선은 자료가 없는 곳에서 끊고 표에는 빈 값을 적는다', () => {
    const { container } = render(
      <LineChart
        title="추이"
        format={yen}
        labels={['1월', '2월', '3월', '4월']}
        series={[
          { key: 'now', label: '올해', values: [10, 20, null, 5] },
          { key: 'old', label: '지난해', values: [0, 0, 0, 0] },
        ]}
      />,
    )
    expect(container.querySelectorAll('[data-series=now]')).toHaveLength(2)
    const old = container.querySelector('[data-series=old]')!
    expect(old).toHaveAttribute('stroke-dasharray')
    expect(cells()[3]).toEqual(['3월', '-', '0엔'])
  })

  it('비율 띠는 네 가지 색까지 쓰고 나머지를 기타로 합치며, 표에는 모두 남긴다', () => {
    const { container } = render(
      <RatioBar
        title="분류"
        format={yen}
        items={[5, 40, 20, 15, 10, 10, -3].map((value, i) => ({
          key: `k${i}`,
          label: `분류${i}`,
          value,
        }))}
      />,
    )
    const parts = [...container.querySelectorAll('[data-part]')]
    expect(parts.map((p) => p.getAttribute('data-part'))).toEqual([
      'k1',
      'k2',
      'k3',
      'k4',
      'chart-other',
    ])
    expect(parts[0]).toHaveClass('bg-chart-1')
    expect(parts[4]).toHaveClass('bg-chart-other')
    expect(parts[4]).toHaveAttribute('title', '기타 15엔')
    expect(cells()).toHaveLength(8)
    expect(cells()[1]).toEqual(['분류1', '40엔', '40.0%'])
    expect(cells()[7]).toEqual(['분류6', '-3엔', '-'])
  })

  it('달력은 월 시작일이 1일이 아닌 기간도 요일에 맞추고 날짜를 고른다', async () => {
    const onSelect = vi.fn()
    const { container } = render(
      <SpendCalendar
        title="지출 달력"
        from="2020-11-25"
        to="2020-12-24"
        days={[
          { date: '2020-12-01', value: 200 },
          { date: '2020-12-02', value: 100 },
        ]}
        format={yen}
        onSelect={onSelect}
      />,
    )
    const buttons = screen.getAllByRole('button', { name: /월/ })
    expect(buttons).toHaveLength(30)
    // 11월 25일은 수요일이므로 네 번째 칸에서 시작한다
    expect(buttons[0]).toHaveStyle({ gridColumnStart: '4' })
    expect(container.querySelector('[data-spend="2020-12-02"]')).toHaveStyle({ width: '50%' })
    await userEvent.click(screen.getByRole('button', { name: '2020년 12월 1일 화요일, 200엔' }))
    expect(onSelect).toHaveBeenCalledExactlyOnceWith('2020-12-01')
    expect(cells()).toHaveLength(31)
  })

  it('자료가 없으면 그림 대신 알린다', () => {
    const { container } = render(<BarChart title="지출" format={yen} points={[]} />)
    expect(screen.getByText('자료가 없습니다')).toBeInTheDocument()
    expect(container.querySelector('svg')).toBeNull()
  })
})
