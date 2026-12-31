import { QueryClientProvider, type QueryClient } from '@tanstack/react-query'
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/api/client'
import { qk } from '@/api/hooks'
import type { MediaItem, Trip } from '@/api/types'
import i18n from '@/app/i18n'
import { ja } from '@/app/locales/ja'
import { ko } from '@/app/locales/ko'
import { createQueryClient } from '@/app/queryClient'
import { ToastProvider, UNDO_MS } from '@/components/Toast'
import { GalleryPage } from '@/pages/GalleryPage'
import { UploadProvider, useUpload } from './UploadProvider'

const photo = (id: string, extra: Partial<MediaItem> = {}) =>
  ({
    id,
    trip_id: 't1',
    media_type: 'photo',
    is_favorite: false,
    ai_status: 'done',
    ai_tags: [],
    thumb_sm_url: `/${id}.webp`,
    created_at: '2026-12-03T03:00:00Z',
    version: 1,
    ...extra,
  }) as unknown as MediaItem

const tripOf = (id: string, title: string) =>
  ({
    id,
    title,
    start_date: '2026-12-03',
    end_date: '2026-12-04',
    status: 'planning',
  }) as unknown as Trip

let qc: QueryClient
let media: MediaItem[]
let get: ReturnType<typeof vi.spyOn>
let remove: ReturnType<typeof vi.spyOn>

function Opener() {
  const { openPicker } = useUpload()
  return <button onClick={openPicker}>open-picker</button>
}

function renderGallery(entry = '/gallery') {
  qc.setQueryData(qk.trips, [tripOf('t1', '첫 여행'), tripOf('t2', '둘째 여행')])
  render(
    <QueryClientProvider client={qc}>
      <ToastProvider>
        <MemoryRouter initialEntries={[entry]}>
          <UploadProvider tripId="t1">
            <GalleryPage />
            <Opener />
          </UploadProvider>
        </MemoryRouter>
      </ToastProvider>
    </QueryClientProvider>,
  )
}

beforeEach(async () => {
  await i18n.changeLanguage('ko')
  qc = createQueryClient()
  get = vi.spyOn(api, 'GET').mockImplementation((async (path: string) => ({
    data: {
      items:
        path === '/api/v1/media'
          ? media
          : path === '/api/v1/trips'
            ? qc.getQueryData(qk.trips)
            : [],
      nextCursor: null,
    },
    response: new Response(null, { status: 200 }),
  })) as never)
  remove = vi.spyOn(api, 'DELETE').mockResolvedValue({
    response: new Response(null, { status: 204 }),
  } as never)
})

afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
  qc.clear()
})

describe('갤러리', () => {
  it('주소의 type, q, fav를 100개 이하의 조회 조건으로 보낸다', async () => {
    media = [photo('q1')]
    renderGallery('/gallery?type=video&q=바다&fav=1')
    await screen.findByTestId('photo-item')
    const query = get.mock.calls.find((c: unknown[]) => c[0] === '/api/v1/media')?.[1] as {
      params: { query: Record<string, unknown> }
    }
    expect(query.params.query).toMatchObject({ mediaType: 'video', q: '바다', favorite: true })
    expect(query.params.query.limit).toBeLessThanOrEqual(100)
  })

  it('사진을 삭제하면 바로 숨기고, 되돌리면 요청 없이 돌아온다', async () => {
    media = [photo('d1'), photo('d2')]
    renderGallery()
    await waitFor(() => expect(screen.getAllByTestId('photo-item')).toHaveLength(2))
    vi.useFakeTimers()
    fireEvent.click(screen.getAllByTestId('photo-item')[0]!.querySelector('button')!)
    fireEvent.click(screen.getByTestId('lightbox-delete'))
    expect(screen.getAllByTestId('photo-item')).toHaveLength(1)
    expect(screen.getByTestId('lightbox')).toHaveTextContent('1 / 1')
    fireEvent.click(screen.getByRole('button', { name: ko.common.undo }))
    expect(screen.getAllByTestId('photo-item')).toHaveLength(2)
    await act(() => vi.advanceTimersByTimeAsync(UNDO_MS * 2))
    expect(remove).not.toHaveBeenCalled()
  })

  it('마지막 사진을 삭제하면 크게 보기를 닫고 5초 뒤에 삭제한다', async () => {
    media = [photo('d3')]
    renderGallery()
    fireEvent.click((await screen.findByTestId('photo-item')).querySelector('button')!)
    vi.useFakeTimers()
    fireEvent.click(screen.getByTestId('lightbox-delete'))
    expect(screen.queryByTestId('lightbox')).not.toBeInTheDocument()
    await act(() => vi.advanceTimersByTimeAsync(UNDO_MS + 100))
    expect(remove).toHaveBeenCalledTimes(1)
  })
})

describe('올리기', () => {
  const png = () => new File(['x'], 'a.png', { type: 'image/png' })

  it('여행 밖에서는 올릴 여행을 고르고, 고른 여행으로 보낸다', async () => {
    media = []
    const post = vi.spyOn(api, 'POST').mockResolvedValue({
      data: { media: photo('dup') },
      response: new Response(null, { status: 200 }),
    } as never)
    renderGallery()
    fireEvent.click(screen.getByText('open-picker'))
    fireEvent.change(await screen.findByTestId('upload-trip'), { target: { value: 't2' } })
    fireEvent.click(screen.getByTestId('upload-choose'))
    fireEvent.change(screen.getByTestId('upload-input'), { target: { files: [png()] } })
    expect(await screen.findByTestId('upload-target')).toHaveTextContent('둘째 여행')
    await waitFor(() => expect(post).toHaveBeenCalled())
    expect(post.mock.calls[0]?.[1]).toMatchObject({ params: { path: { tripId: 't2' } } })
  })

  it.each([
    ['ko', ko.upload.storageError],
    ['ja', ja.upload.storageError],
  ])('저장소 오류를 %s 문구로 알리고 다시 올릴 수 있게 남긴다', async (lang, text) => {
    await i18n.changeLanguage(lang)
    media = []
    vi.spyOn(api, 'POST').mockResolvedValue({
      data: {
        upload: { media_id: 'm', object_key: 'k', upload_url: 'http://r2.test/k', headers: {} },
      },
      response: new Response(null, { status: 200 }),
    } as never)
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response(null, { status: 500 })))
    renderGallery()
    fireEvent.change(screen.getByTestId('upload-input'), { target: { files: [png()] } })
    expect(await screen.findByText(`a.png: ${text}`)).toBeInTheDocument()
    expect(screen.getByTestId('upload-retry')).toBeInTheDocument()
  })
})
