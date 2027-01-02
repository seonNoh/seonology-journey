import { StrictMode } from 'react'
import { QueryClientProvider, type QueryClient } from '@tanstack/react-query'
import { configure, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/api/client'
import { qk } from '@/api/keys'
import type { Trip } from '@/api/types'
import i18n from '@/app/i18n'
import { ja } from '@/app/locales/ja'
import { ko } from '@/app/locales/ko'
import { createQueryClient } from '@/app/queryClient'
import { ToastProvider } from '@/components/Toast'
import { UploadProvider, useUpload } from '../UploadProvider'

// 첫 시험이 올리기 목록의 코드를 받는다. 기기가 바쁘면 기본값 1초를 넘긴다
configure({ asyncUtilTimeout: 10_000 })

// jsdom에는 Worker가 없다. 계산은 digest.test.ts가 확인한다
vi.mock('./hash', () => ({ hashFile: async (file: File) => `sha-${file.name}` }))

const tripOf = (id: string, title: string) =>
  ({
    id,
    title,
    start_date: '2026-12-03',
    end_date: '2026-12-04',
    status: 'planning',
  }) as unknown as Trip
const duplicate = {
  data: { status: 'done', existing_media_id: 'dup', uploaded_parts: [] },
  response: new Response(null, { status: 200 }),
}
const png = () => new File(['x'], 'a.png', { type: 'image/png' })
const choose = (...files: File[]) =>
  fireEvent.change(screen.getByTestId('upload-input'), { target: { files } })

let qc: QueryClient

function Opener() {
  const { openPicker } = useUpload()
  return <button onClick={openPicker}>open-picker</button>
}

const open = (entry = '/gallery') =>
  render(
    <StrictMode>
      <QueryClientProvider client={qc}>
        <ToastProvider>
          <MemoryRouter initialEntries={[entry]}>
            <UploadProvider tripId="t1">
              <Opener />
            </UploadProvider>
          </MemoryRouter>
        </ToastProvider>
      </QueryClientProvider>
    </StrictMode>,
  )

beforeEach(async () => {
  await i18n.changeLanguage('ko')
  qc = createQueryClient()
  const trips = [tripOf('t1', '첫 여행'), tripOf('t2', '둘째 여행')]
  qc.setQueryData(qk.trips, trips)
  // 시작하지 못한 업로드는 서버에 없다
  vi.spyOn(api, 'GET').mockImplementation((async (path: string) =>
    path === '/api/v1/uploads/{id}'
      ? { response: new Response(null, { status: 404 }) }
      : {
          data: { items: trips, nextCursor: null },
          response: new Response(null, { status: 200 }),
        }) as never)
})
afterEach(() => {
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
  qc.clear()
})

describe('올리기', () => {
  it('여행 밖에서는 올릴 여행을 고르고, 고른 여행으로 보낸다', async () => {
    const post = vi.spyOn(api, 'POST').mockResolvedValue(duplicate as never)
    open()
    fireEvent.click(screen.getByText('open-picker'))
    fireEvent.change(await screen.findByTestId('upload-trip'), { target: { value: 't2' } })
    // 파일 선택 창은 누른 동작 안에서 바로 열린다
    const click = vi.spyOn(screen.getByTestId('upload-input'), 'click')
    fireEvent.click(screen.getByTestId('upload-choose'))
    expect(click).toHaveBeenCalledTimes(1)
    expect(screen.queryByTestId('upload-trip')).not.toBeInTheDocument()
    choose(png())
    expect(await screen.findByTestId('upload-target')).toHaveTextContent('둘째 여행')
    await waitFor(() => expect(post).toHaveBeenCalled())
    expect(post.mock.calls[0]?.[1]).toMatchObject({ body: { trip_id: 't2' } })
  })

  it('여행 안에서는 시트 없이 바로 파일 선택 창을 연다', () => {
    open('/trips/t1')
    const click = vi.spyOn(screen.getByTestId('upload-input'), 'click')
    fireEvent.click(screen.getByText('open-picker'))
    expect(click).toHaveBeenCalledTimes(1)
  })

  it('효과가 두 번 실행되어도 고른 파일마다 한 번만 보낸다', async () => {
    const post = vi.spyOn(api, 'POST').mockResolvedValue(duplicate as never)
    open('/trips/t1')
    choose(png())
    await waitFor(() => expect(post).toHaveBeenCalledTimes(1))
    choose(new File(['y'], 'b.png', { type: 'image/png' }))
    await waitFor(() => expect(post).toHaveBeenCalledTimes(2))
    expect(await screen.findAllByText(ko.uploadQueue.state.duplicate)).toHaveLength(2)
    expect(post).toHaveBeenCalledTimes(2)
  })

  it.each([
    ['ko', ko.uploadQueue],
    ['ja', ja.uploadQueue],
  ])('실패한 이유를 %s 문구로 알리고 다시 올릴 수 있게 남긴다', async (lang, text) => {
    await i18n.changeLanguage(lang)
    const post = vi.spyOn(api, 'POST').mockResolvedValue({
      error: { error: { code: 'FORBIDDEN' } },
      response: new Response(null, { status: 403 }),
    } as never)
    open()
    choose(png())
    await waitFor(() =>
      expect(screen.getByRole('alert')).toHaveTextContent(
        (lang === 'ko' ? ko : ja).error.FORBIDDEN,
      ),
    )
    expect(screen.getByTestId('upload-item')).toHaveTextContent(text.state.error)
    post.mockResolvedValue(duplicate as never)
    fireEvent.click(screen.getByTestId('upload-retry'))
    expect(await screen.findByText(text.state.duplicate)).toBeInTheDocument()
  })

  it('받지 않는 형식은 보내지 않고, 다시 올리기 없이 닫기만 보인다', async () => {
    const post = vi.spyOn(api, 'POST')
    open('/trips/t1')
    choose(new File(['%PDF'], 'a.pdf', { type: 'application/pdf' }))
    expect(await screen.findByText(ko.uploadQueue.reason.type)).toBeInTheDocument()
    expect(screen.queryByTestId('upload-retry')).not.toBeInTheDocument()
    fireEvent.click(screen.getByTestId('upload-dismiss'))
    expect(screen.queryByTestId('upload-tray')).not.toBeInTheDocument()
    expect(post).not.toHaveBeenCalled()
  })
})
