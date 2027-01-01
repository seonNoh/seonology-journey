import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router'
import { beforeEach, describe, expect, it, vi } from 'vitest'

const sendReceipt = vi.hoisted(() => vi.fn())
const notify = vi.hoisted(() => vi.fn())
vi.mock('@/api/receipts', () => ({ sendReceipt }))
vi.mock('./Toast', () => ({ useToast: () => ({ notify }) }))
vi.mock('@/features/media/UploadProvider', () => ({
  UploadProvider: ({ children }: { children: React.ReactNode }) => children,
  useUpload: () => ({ openCamera: () => {}, openPicker: () => {} }),
}))
vi.mock('@/hooks/useActiveTrip', () => ({ useActiveTripId: () => undefined }))

import { ApiError } from '@/api/client'
import i18n from '@/app/i18n'
import { AppShell } from './AppShell'

function Where() {
  const { pathname, search } = useLocation()
  return <p data-testid="where">{pathname + search}</p>
}
const open = (path = '/') =>
  render(
    <QueryClientProvider client={new QueryClient()}>
      <MemoryRouter initialEntries={[path]}>
        <Routes>
          <Route element={<AppShell features={['ledger']} />}>
            <Route path="*" element={<Where />} />
          </Route>
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
const shoot = (file: File) =>
  fireEvent.change(screen.getByTestId('receipt-input'), { target: { files: [file] } })
const photo = () =>
  new File(['x'], 'r.jpg', { type: 'image/jpeg', lastModified: 1_600_000_000_000 })

beforeEach(async () => {
  await i18n.changeLanguage('ko')
  vi.stubGlobal('matchMedia', () => ({
    matches: false,
    addEventListener: () => {},
    removeEventListener: () => {},
  }))
  sendReceipt.mockReset()
  notify.mockReset()
})

describe('AppShell', () => {
  it('가계부 첫 화면에는 뒤로 버튼이 없고 그 아래 화면에는 있다', () => {
    const first = open('/ledger')
    expect(screen.queryByRole('button', { name: '뒤로' })).toBeNull()
    first.unmount()
    open('/ledger/new')
    expect(screen.getByRole('button', { name: '뒤로' })).toBeInTheDocument()
  })

  it('장소 첫 화면에는 뒤로 버튼이 없고 그 아래 화면과 추천에는 있다', () => {
    const first = open('/places')
    expect(screen.queryByRole('button', { name: '뒤로' })).toBeNull()
    first.unmount()
    const map = open('/places/map')
    expect(screen.getByRole('button', { name: '뒤로' })).toBeInTheDocument()
    map.unmount()
    open('/discover')
    expect(screen.getByRole('button', { name: '뒤로' })).toBeInTheDocument()
  })

  it('기록 버튼에서 장소 등록으로 간다', async () => {
    open()
    await userEvent.click(screen.getByTestId('capture-fab'))
    await userEvent.click(screen.getByTestId('capture-place'))
    expect(screen.getByTestId('where')).toHaveTextContent('/places?add=1')
  })

  it('기록 버튼에서 지출 입력으로 간다', async () => {
    open()
    await userEvent.click(screen.getByTestId('capture-fab'))
    expect(screen.getAllByRole('menuitem').map((i) => i.textContent)).toEqual([
      '영수증 찍기',
      '지출 입력',
      '장소 기록',
      '사진 찍기',
      '사진 올리기',
    ])
    await userEvent.click(screen.getByTestId('capture-expense'))
    expect(screen.getByTestId('where')).toHaveTextContent('/ledger/new')
  })

  it('영수증 찍기는 카메라를 열고, 등록되면 확인함에서 상태를 보인다', async () => {
    sendReceipt.mockImplementation((_qc, _files, o) => o.onCreated({ scan: { id: 'S1' } }))
    open()
    const input = screen.getByTestId('receipt-input')
    expect(input).toHaveAttribute('capture', 'environment')
    const click = vi.spyOn(input, 'click')
    await userEvent.click(screen.getByTestId('capture-fab'))
    await userEvent.click(screen.getByTestId('capture-receipt'))
    expect(click).toHaveBeenCalledTimes(1)
    const file = photo()
    shoot(file)
    await waitFor(() => expect(screen.getByTestId('where')).toHaveTextContent('/review?scan=S1'))
    expect(sendReceipt.mock.lastCall?.[1]).toEqual([file])
    expect(sendReceipt.mock.lastCall?.[2]).toMatchObject({
      source: 'camera',
      capturedAt: new Date(1_600_000_000_000),
    })
  })

  it('올리지 못하면 이유를 알리고 화면을 옮기지 않는다', async () => {
    sendReceipt.mockRejectedValue(new ApiError(0, 'NETWORK', 'raw'))
    open()
    shoot(photo())
    await waitFor(() => expect(notify).toHaveBeenCalledTimes(1))
    expect(notify.mock.lastCall).toEqual([i18n.t('error.NETWORK'), 'error'])
    expect(screen.getByTestId('where').textContent).toBe('/')
  })
})
