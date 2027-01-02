import { QueryClientProvider, type QueryClient } from '@tanstack/react-query'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { api, ApiError } from '@/api/client'
import type { Album, MediaItem } from '@/api/types'
import i18n from '@/app/i18n'
import { createQueryClient } from '@/app/queryClient'
import { ToastProvider } from '@/components/Toast'
import { AlbumPage } from '@/pages/AlbumPage'
import { AlbumPickerSheet } from './AlbumPickerSheet'
import { moveTo, sortByOrder } from './order'

const photo = (id: string) =>
  ({
    id,
    media_type: 'photo',
    is_favorite: false,
    ai_tags: [],
    created_at: '2026-12-03T03:00:00Z',
    version: 1,
  }) as unknown as MediaItem

const albumOf = (extra: Partial<Album> = {}): Album => ({
  id: 'a1',
  title: '가을',
  trip_id: null,
  cover_media_id: null,
  item_count: 3,
  media_ids: ['m1', 'm2', 'm3'],
  created_by: 's',
  version: 4,
  updated_at: '2026-12-03T03:00:00Z',
  ...extra,
})

const ok = (data: unknown) => ({ data, response: new Response(null, { status: 200 }) })
let qc: QueryClient
let albums: Album[]
let put: ReturnType<typeof vi.spyOn>
let post: ReturnType<typeof vi.spyOn>

beforeEach(async () => {
  await i18n.changeLanguage('ko')
  qc = createQueryClient()
  albums = [albumOf()]
  vi.spyOn(api, 'GET').mockImplementation((async (path: string) =>
    ok({
      items:
        path === '/api/v1/albums'
          ? albums
          : path === '/api/v1/media'
            ? albums[0].media_ids.map(photo)
            : [],
      nextCursor: null,
    })) as never)
  put = vi.spyOn(api, 'PUT').mockImplementation((async (
    _path: string,
    { body }: { body: { version: number; add?: string[]; remove?: string[]; order?: string[] } },
  ) => {
    const old = albums[0]
    if (body.version !== old.version) throw new ApiError(409, 'VERSION_CONFLICT', 'raw')
    const kept = old.media_ids.filter((id) => !body.remove?.includes(id))
    const media_ids = body.order ?? [...kept, ...(body.add ?? [])]
    albums = [{ ...old, media_ids, item_count: media_ids.length, version: old.version + 1 }]
    return ok(albums[0])
  }) as never)
  post = vi.spyOn(api, 'POST').mockResolvedValue(ok(albumOf({ id: 'a2', title: '새것' })) as never)
})
afterEach(() => {
  vi.restoreAllMocks()
  qc.clear()
})

const show = (ui: React.ReactNode) =>
  render(
    <QueryClientProvider client={qc}>
      <ToastProvider>
        <MemoryRouter initialEntries={['/albums/a1']}>{ui}</MemoryRouter>
      </ToastProvider>
    </QueryClientProvider>,
  )
const bodies = () => put.mock.calls.map((c: unknown[]) => (c[1] as { body: unknown }).body)
const shown = () => screen.getAllByTestId('album-photo').map((el) => el.dataset.mediaId)

describe('앨범 순서', () => {
  it('앞으로 옮기면 그 사진의 앞에, 뒤로 옮기면 뒤에 놓인다', () => {
    expect(moveTo(['a', 'b', 'c', 'd'], 'd', 'b')).toEqual(['a', 'd', 'b', 'c'])
    expect(moveTo(['a', 'b', 'c', 'd'], 'a', 'c')).toEqual(['b', 'c', 'a', 'd'])
    expect(moveTo(['a', 'b'], 'x', 'b')).toEqual(['a', 'b'])
  })
  it('순서에 없는 항목은 뒤에 남긴다', () => {
    const items = ['a', 'b', 'c'].map((id) => ({ id }))
    expect(sortByOrder(items, ['c', 'a']).map((x) => x.id)).toEqual(['c', 'a', 'b'])
  })
})

describe('앨범 화면', () => {
  const page = (
    <Routes>
      <Route path="/albums/:albumId" element={<AlbumPage />} />
    </Routes>
  )

  it('뒤로 버튼은 불러오지 않은 사진까지 모든 번호를 새 순서로 보낸다', async () => {
    show(page)
    await userEvent.click(await screen.findByTestId('album-edit'))
    const first = (await screen.findAllByTestId('album-photo'))[0]
    await userEvent.click(within(first).getByRole('button'))
    expect(screen.getByTestId('album-forward')).toBeDisabled()
    await userEvent.click(screen.getByTestId('album-backward'))
    await waitFor(() => expect(bodies()).toEqual([{ version: 4, order: ['m2', 'm1', 'm3'] }]))
    await waitFor(() => expect(shown()).toEqual(['m2', 'm1', 'm3']))
  })

  it('순서를 먼저 고친 기기가 있으면 덮어쓰지 않고 알린다', async () => {
    show(page)
    await userEvent.click(await screen.findByTestId('album-edit'))
    await userEvent.click(within(screen.getAllByTestId('album-photo')[0]).getByRole('button'))
    albums = [albumOf({ version: 9 })]
    await userEvent.click(screen.getByTestId('album-backward'))
    expect(await screen.findByText(/먼저 수정된 앨범/)).toBeInTheDocument()
    expect(bodies()).toHaveLength(1)
    await waitFor(() => expect(shown()).toEqual(['m1', 'm2', 'm3']))
  })
})

describe('앨범에 추가', () => {
  it('앨범에 없는 사진만 보내고, 버전이 다르면 최신 버전으로 한 번 더 보낸다', async () => {
    const onClose = vi.fn()
    const onAdded = vi.fn()
    show(<AlbumPickerSheet open onClose={onClose} onAdded={onAdded} mediaIds={['m1', 'm9']} />)
    const row = await screen.findByTestId('album-picker-row')
    albums = [albumOf({ version: 7 })]
    await userEvent.click(row)
    await waitFor(() => expect(onAdded).toHaveBeenCalledOnce())
    expect(bodies()).toEqual([
      { version: 4, add: ['m9'] },
      { version: 7, add: ['m9'] },
    ])
    expect(onClose).toHaveBeenCalledOnce()
  })

  it('모두 들어 있으면 보내지 않는다', async () => {
    show(<AlbumPickerSheet open onClose={() => {}} mediaIds={['m1']} />)
    await userEvent.click(await screen.findByTestId('album-picker-row'))
    expect(await screen.findByText(/이미 앨범에 있습니다/)).toBeInTheDocument()
    expect(put).not.toHaveBeenCalled()
  })

  it('새 앨범을 만들면서 사진을 함께 넣는다', async () => {
    const onAdded = vi.fn()
    show(<AlbumPickerSheet open onClose={() => {}} onAdded={onAdded} mediaIds={['m1', 'm2']} />)
    await userEvent.click(await screen.findByTestId('album-picker-new'))
    await userEvent.type(screen.getByTestId('album-title-input'), ' 새것 ')
    await userEvent.click(screen.getByTestId('album-save'))
    await waitFor(() => expect(onAdded).toHaveBeenCalledOnce())
    expect((post.mock.calls[0][1] as { body: unknown }).body).toMatchObject({
      title: '새것',
      trip_id: null,
      media_ids: ['m1', 'm2'],
    })
  })
})
