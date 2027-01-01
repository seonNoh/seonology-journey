import { readdirSync, readFileSync } from 'node:fs'
import { join } from 'node:path'
import { act, fireEvent, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import i18n from '@/app/i18n'
import { BottomNav } from './BottomNav'
import { CaptureFab } from './CaptureFab'
import { Chip } from './Chip'
import { Icon } from './Icon'
import { LABELS } from './labels'
import { ListRow } from './ListRow'
import { categoryIcon } from './moreIcons'
import { navItems } from './nav'
import { Progress, Ring } from './Progress'
import { SyncBadge } from './SyncBadge'
import { Tabs } from './Tabs'
import { ToastProvider, useToast } from './Toast'

beforeEach(() => i18n.changeLanguage('ko'))
afterEach(() => vi.useRealTimers())

describe('Icon', () => {
  it('나눠 받는 아이콘도 그리고 `-filled`는 안을 채운다', () => {
    const svg = (el: React.ReactElement) => render(el).container.querySelector('svg')!
    expect(svg(<Icon name="heart" />)).toHaveAttribute('fill', 'none')
    expect(svg(<Icon name="heart-filled" />)).toHaveAttribute('fill', 'currentColor')
  })

  it('받기 전에는 같은 크기의 빈 칸과 이름을 두고, 받으면 그린다', async () => {
    vi.resetModules()
    const fresh = await import('./Icon')
    const { container } = render(<fresh.Icon name="search" size={20} label="검색" />)
    expect(container.querySelector('svg')).toBeNull()
    expect(screen.getByRole('img', { name: '검색' }).firstElementChild).toHaveStyle({
      width: '20px',
      height: '20px',
    })
    await act(() => fresh.loadMoreIcons())
    expect(container.querySelector('svg')).not.toBeNull()
  })

  it('크기에 맞는 선 굵기를 쓴다', () => {
    const stroke = (el: React.ReactElement) =>
      render(el).container.querySelector('svg')!.getAttribute('stroke-width')
    expect(stroke(<Icon name="plus" size={16} />)).toBe('1.5')
    expect(stroke(<Icon name="plus" size={20} />)).toBe('1.75')
    expect(stroke(<Icon name="plus" size={24} />)).toBe('2')
  })

  it('가계부 분류의 아이콘은 있는 이름만 쓰고 모르는 이름은 꼬리표로 그린다', () => {
    expect(categoryIcon('shopping-basket')).toBe('shopping-basket')
    expect(categoryIcon('utensils')).toBe('utensils')
    expect(categoryIcon('unknown')).toBe('tag')
  })

  it('부품 코드에 HTML 주입이 없다', () => {
    const dir = import.meta.dirname
    for (const f of readdirSync(dir).filter((n) => /\.tsx?$/.test(n) && !n.includes('.test.'))) {
      const text = readFileSync(join(dir, f), 'utf8')
      expect(text, f).not.toContain('dangerouslySetInnerHTML')
    }
  })
})

describe('Toast', () => {
  function Fire({ onAction, kind }: { onAction?: () => void; kind?: 'error' }) {
    const { notify } = useToast()
    return (
      <button
        type="button"
        onClick={() =>
          notify('삭제했습니다', kind, onAction && { action: { label: '되돌리기', onAction } })
        }
      >
        알림
      </button>
    )
  }
  const fire = (el: React.ReactElement) => {
    vi.useFakeTimers()
    render(<ToastProvider>{el}</ToastProvider>)
    fireEvent.click(screen.getByRole('button', { name: '알림' }))
  }
  const pass = (ms: number) => act(() => void vi.advanceTimersByTime(ms))

  it('되돌리기 알림은 5초 뒤 사라진다', () => {
    const onAction = vi.fn()
    fire(<Fire onAction={onAction} />)
    pass(4999)
    expect(screen.getByTestId('toast')).toBeInTheDocument()
    pass(1)
    expect(screen.queryByTestId('toast')).toBeNull()
    expect(onAction).not.toHaveBeenCalled()
  })

  it('되돌리기를 누르면 한 번 실행하고 바로 닫힌다', () => {
    const onAction = vi.fn()
    fire(<Fire onAction={onAction} />)
    fireEvent.click(screen.getByRole('button', { name: '되돌리기' }))
    expect(onAction).toHaveBeenCalledTimes(1)
    expect(screen.queryByTestId('toast')).toBeNull()
  })

  it('기존 호출은 4초, 오류는 8초를 유지한다', () => {
    fire(<Fire />)
    pass(4000)
    expect(screen.queryByTestId('toast')).toBeNull()
  })

  it('오류 알림은 8초 동안 보인다', () => {
    fire(<Fire kind="error" />)
    pass(7999)
    expect(screen.getByRole('alert')).toBeInTheDocument()
    pass(1)
    expect(screen.queryByRole('alert')).toBeNull()
  })
})

describe('메뉴', () => {
  const renderNav = (path: string) =>
    render(
      <MemoryRouter initialEntries={[path]}>
        <BottomNav />
      </MemoryRouter>,
    )

  it('2단계 메뉴는 오늘, 여행, 사진, 설정이고 사진은 항상 /gallery로 간다', () => {
    renderNav('/trips/abc/gallery')
    const links = screen.getAllByRole('link')
    expect(links.map((l) => [l.textContent, l.getAttribute('href')])).toEqual([
      ['오늘', '/'],
      ['여행', '/trips'],
      ['사진', '/gallery'],
      ['설정', '/settings'],
    ])
    expect(screen.getByRole('link', { name: '여행' })).toHaveAttribute('aria-current', 'page')
    expect(screen.getByRole('link', { name: '사진' })).not.toHaveAttribute('aria-current')
  })

  it('가계부 메뉴는 확인함과 영수증 화면에서도 선택된다', () => {
    const active = (path: string) =>
      navItems('bar', ['ledger'])
        .filter((i) => i.isActive(path))
        .map((i) => i.key)
    expect(navItems('bar', ['ledger'])).toHaveLength(5)
    for (const p of ['/ledger', '/ledger/new', '/review', '/receipts/r1'])
      expect(active(p), p).toEqual(['ledger'])
    expect(active('/trips/t1/ledger')).toEqual(['trips'])
  })

  it('뒤 단계 메뉴는 켤 때만 보이고 가계 현황은 왼쪽 메뉴에만 있다', () => {
    const all = ['places', 'ledger', 'household'] as const
    expect(navItems('rail').map((i) => i.key)).toEqual(['today', 'trips', 'photos', 'settings'])
    expect(navItems('rail', all).map((i) => i.key)).toContain('household')
    expect(navItems('bar', all).map((i) => i.key)).not.toContain('household')
  })

  it('일본어 문구에 한글이 없고 두 언어의 키가 같다', async () => {
    expect(Object.keys(LABELS.ja)).toEqual(Object.keys(LABELS.ko))
    expect(Object.values(LABELS.ja).join('')).not.toMatch(/[가-힣]/)
    await i18n.changeLanguage('ja')
    renderNav('/')
    expect(screen.getByRole('link', { name: '今日' })).toBeInTheDocument()
  })
})

describe('CaptureFab', () => {
  const setup = () => {
    const onSelect = vi.fn()
    render(
      <CaptureFab
        actions={[
          { key: 'a', label: '사진 찍기', icon: 'camera', onSelect: () => {} },
          { key: 'b', label: '사진 올리기', icon: 'images', onSelect },
        ]}
      />,
    )
    return onSelect
  }

  it('펼친 메뉴에서 화살표로 골라 실행한다', async () => {
    const onSelect = setup()
    const fab = screen.getByTestId('capture-fab')
    await userEvent.click(fab)
    expect(fab).toHaveAttribute('aria-expanded', 'true')
    expect(screen.getByRole('menuitem', { name: '사진 찍기' })).toHaveFocus()
    await userEvent.keyboard('{ArrowDown}{Enter}')
    expect(onSelect).toHaveBeenCalledTimes(1)
    expect(screen.queryByRole('menu')).toBeNull()
  })

  it('Escape로 닫으면 버튼으로 초점이 돌아온다', async () => {
    setup()
    await userEvent.click(screen.getByTestId('capture-fab'))
    await userEvent.keyboard('{Escape}')
    expect(screen.queryByRole('menu')).toBeNull()
    expect(screen.getByTestId('capture-fab')).toHaveFocus()
  })

  it('동작이 없으면 버튼을 그리지 않는다', () => {
    render(<CaptureFab actions={[]} />)
    expect(screen.queryByTestId('capture-fab')).toBeNull()
  })
})

describe('작은 부품', () => {
  it('Tabs는 화살표로 옮기고 끝에서 처음으로 돈다', async () => {
    const onChange = vi.fn()
    render(
      <Tabs
        label="기간"
        value="b"
        onChange={onChange}
        items={[
          { key: 'a', label: '주' },
          { key: 'b', label: '월' },
        ]}
      />,
    )
    await userEvent.click(screen.getByRole('tab', { selected: true }))
    await userEvent.keyboard('{ArrowRight}')
    expect(onChange).toHaveBeenLastCalledWith('a')
    expect(screen.getByRole('tab', { name: '주' })).toHaveFocus()
  })

  it('Progress와 Ring은 값을 글자로도 알리고 범위를 벗어난 값을 자른다', () => {
    render(
      <>
        <Progress label="예산" value={150} max={100} valueText="50엔 초과" tone="error" />
        <Ring label="적립" value={5} max={0} valueText="0원" />
      </>,
    )
    const [bar, ring] = screen.getAllByRole('progressbar')
    expect(bar).toHaveAttribute('aria-valuenow', '100')
    expect(bar).toHaveAttribute('aria-valuetext', '50엔 초과')
    expect(ring).toHaveAttribute('aria-valuenow', '0')
    expect(screen.getByText('50엔 초과')).toBeInTheDocument()
  })

  it('Chip, ListRow, SyncBadge의 상태와 역할', () => {
    render(
      <MemoryRouter>
        <Chip selected>전체</Chip>
        <ListRow title="하코다테" subtitle="3박 4일" to="/trips/1" icon="luggage" />
        <ListRow title="언어" onClick={() => {}} />
        <SyncBadge state="attention" count={2} />
      </MemoryRouter>,
    )
    expect(screen.getByRole('button', { name: '전체' })).toHaveAttribute('aria-pressed', 'true')
    expect(screen.getByRole('link', { name: /하코다테/ })).toHaveClass('min-h-[76px]')
    expect(screen.getByRole('button', { name: '언어' })).toHaveClass('min-h-12')
    expect(screen.getByTestId('sync-attention')).toHaveTextContent('확인 필요2')
  })
})
