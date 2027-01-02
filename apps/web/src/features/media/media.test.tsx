import { QueryClientProvider, type QueryClient } from '@tanstack/react-query'
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/api/client'
import { qk } from '@/api/hooks'
import type { MediaItem, Trip } from '@/api/types'
import i18n from '@/app/i18n'
import { ko } from '@/app/locales/ko'
import { createQueryClient } from '@/app/queryClient'
import { ToastProvider, UNDO_MS } from '@/components/Toast'
import { GalleryPage } from '@/pages/GalleryPage'
import { MediaPage } from '@/pages/MediaPage'
import {
  anchorAt,
  anchorOffset,
  buildLayout,
  dayAtPosition,
  daysAround,
  GAP,
  HEADER,
  rangeBetween,
  SECTION_GAP,
} from './grid/layout'
import { playbackSource } from './grid/MediaStage'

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
let post: ReturnType<typeof vi.spyOn>

const dateOf = (m: MediaItem) => m.taken_on ?? m.created_at.slice(0, 10)
type Query = Record<string, string | number | boolean | undefined>

/** 시험용 서버의 조회 조건 가운데 격자가 쓰는 것 */
const matching = (q: Query) =>
  media.filter(
    (m) =>
      (!q.mediaType || m.media_type === q.mediaType) &&
      (!q.from || dateOf(m) >= String(q.from)) &&
      (!q.to || dateOf(m) <= String(q.to)),
  )

function respond(path: string, q: Query, id?: string): unknown {
  if (path === '/api/v1/media') return { items: matching(q), nextCursor: null }
  if (path === '/api/v1/media/dates') {
    const counts = new Map<string, number>()
    for (const m of matching(q)) counts.set(dateOf(m), (counts.get(dateOf(m)) ?? 0) + 1)
    return { items: [...counts].map(([date, count]) => ({ date, count })), nextCursor: null }
  }
  if (path === '/api/v1/media/{mediaId}') {
    const m = media.find((x) => x.id === id)!
    return {
      media: m,
      variants: m.variants ?? [],
      transaction_ids: [],
      burst: [],
      deleted_at: m.deleted_at ?? null,
    }
  }
  if (path === '/api/v1/trips/{tripId}') return { trip: tripOf('t1', '첫 여행'), days: [] }
  return { items: path === '/api/v1/trips' ? qc.getQueryData(qk.trips) : [], nextCursor: null }
}

const listCalls = (path: string) =>
  get.mock.calls
    .filter((c: unknown[]) => c[0] === path)
    .map((c: unknown[]) => (c[1] as { params: { query: Query } }).params.query)
const batches = () =>
  post.mock.calls.map(
    (c: unknown[]) => (c[1] as { body: { action: string; items: unknown[] } }).body,
  )

function renderGallery(entry = '/gallery') {
  qc.setQueryData(qk.trips, [tripOf('t1', '첫 여행'), tripOf('t2', '둘째 여행')])
  render(
    <QueryClientProvider client={qc}>
      <ToastProvider>
        <MemoryRouter initialEntries={[entry]}>
          <Routes>
            <Route path="/gallery" element={<GalleryPage />} />
            <Route path="/media/:mediaId" element={<MediaPage />} />
          </Routes>
        </MemoryRouter>
      </ToastProvider>
    </QueryClientProvider>,
  )
}

beforeEach(async () => {
  await i18n.changeLanguage('ko')
  qc = createQueryClient()
  get = vi.spyOn(api, 'GET').mockImplementation((async (
    path: string,
    init?: { params?: { query?: Query; path?: { mediaId?: string } } },
  ) => ({
    data: respond(path, init?.params?.query ?? {}, init?.params?.path?.mediaId),
    response: new Response(null, { status: 200 }),
  })) as never)
  post = vi.spyOn(api, 'POST').mockImplementation((async (
    _path: string,
    { body }: { body: { items: { id: string }[] } },
  ) => ({
    data: { succeeded: body.items.map((x) => x.id), conflicts: [], missing: [] },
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

describe('가상 격자의 배치', () => {
  const counts = [
    { date: '2026-12-05', count: 7 },
    { date: '2026-12-04', count: 0 },
    { date: '2026-12-03', count: 1 },
    { date: '2026-12-01', count: 30 },
  ]
  // 칸 98에 간격 2를 더해 한 줄이 100이다
  const l = buildLayout(counts, 3 * 98 + 2 * GAP, 3)

  it('날짜마다 제목과 줄 수만큼 높이를 더하고, 사진이 없는 날짜는 뺀다', () => {
    expect(l.pitch).toBe(100)
    const second = HEADER + 300 - GAP + SECTION_GAP
    expect(l.days.map((d) => [d.date, d.first, d.top])).toEqual([
      ['2026-12-05', 0, 0],
      ['2026-12-03', 7, second],
      ['2026-12-01', 8, second + HEADER + 100 - GAP + SECTION_GAP],
    ])
    expect(l.total).toBe(38)
    expect([0, 6, 7, 8, 37].map((p) => dayAtPosition(l, p))).toEqual([0, 0, 1, 2, 2])
  })

  it('보이는 범위의 날짜와 줄만 고르고, 격자 밖이면 비운다', () => {
    expect(rangeBetween(l, -50, HEADER + 150)).toEqual({
      startDay: 0,
      startRow: 0,
      endDay: 0,
      endRow: 1,
    })
    const last = l.days[2]!
    expect(rangeBetween(l, last.top + HEADER + 250, 99_999)).toMatchObject({
      startDay: 2,
      startRow: 2,
      endRow: 9,
    })
    expect(rangeBetween(l, l.height + 1, l.height + 500).endDay).toBe(-1)
    expect(rangeBetween(buildLayout([], 300, 3), 0, 500).endDay).toBe(-1)
  })

  it('앞의 날짜가 줄거나 열 수가 바뀌어도 화면 위쪽의 사진을 찾는다', () => {
    const y = l.days[2]!.top + HEADER + 420
    const anchor = anchorAt(l, y)!
    expect(anchor).toEqual({ date: '2026-12-01', item: 12, offset: 20 })
    const fewer = buildLayout(counts.slice(2), 298, 3)
    expect(anchorOffset(fewer, anchor)).toBe(fewer.days[1]!.top + HEADER + 420)
    const wide = buildLayout(counts, 598, 6)
    expect(anchorOffset(wide, anchor)).toBe(wide.days[2]!.top + HEADER + 2 * wide.pitch + 20)
    expect(anchorOffset(buildLayout(counts.slice(0, 1), 298, 3), anchor)).toBeNull()
  })

  it('크게 보기는 앞뒤로 지정한 장수가 들어가는 날짜까지 읽는다', () => {
    expect(daysAround(l, 7, 3)).toEqual([0, 2])
    expect(daysAround(l, 20, 3)).toEqual([2, 2])
    expect(daysAround(l, 0, 3)).toEqual([0, 0])
  })
})

describe('동영상의 재생 주소', () => {
  const clip = photo('v', {
    media_type: 'video',
    mime_type: 'video/mp4',
    original_url: 'https://r2/original',
  })
  const playback = { kind: 'playback', url: 'https://r2/playback' } as never

  it('재생본을 먼저 쓰고, 없으면 보관된 원본을 쓴다', () => {
    expect(playbackSource(clip, [playback])).toEqual({
      url: 'https://r2/playback',
      converted: true,
    })
    expect(playbackSource(clip)).toEqual({ url: 'https://r2/original', converted: false })
  })

  it('원본이 아직 없거나 브라우저가 재생할 수 없는 MOV이면 null이다', () => {
    expect(playbackSource({ ...clip, original_state: 'pending' })).toBeNull()
    vi.spyOn(HTMLMediaElement.prototype, 'canPlayType').mockReturnValue('')
    expect(playbackSource({ ...clip, mime_type: 'video/quicktime' })).toBeNull()
    expect(playbackSource({ ...clip, mime_type: 'video/quicktime' }, [playback])).not.toBeNull()
  })
})

describe('갤러리', () => {
  it('주소의 type, q, fav를 100개 이하의 조회 조건으로 보낸다', async () => {
    media = [photo('q1', { media_type: 'video' })]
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

  it('날짜별 수를 사진과 동영상으로 나눠 세고, 예약 바우처는 보이지 않는다', async () => {
    media = [
      photo('a1', { taken_on: '2026-12-04' }),
      photo('a2', { taken_on: '2026-12-03', media_type: 'video' }),
      photo('a3', { taken_on: '2026-12-03', media_type: 'voucher' }),
    ]
    renderGallery()
    await waitFor(() => expect(screen.getAllByTestId('photo-item')).toHaveLength(2))
    expect(listCalls('/api/v1/media/dates').map((q: Query) => q.mediaType)).toEqual([
      'photo',
      'video',
    ])
    expect(screen.getByTestId('day-grid')).toHaveAttribute('data-total', '2')
    // 날짜마다 그 날짜만 읽는다
    expect(
      listCalls('/api/v1/media')
        .map((q: Query) => `${q.from}~${q.to}`)
        .sort(),
    ).toEqual(['2026-12-03~2026-12-03', '2026-12-04~2026-12-04'])
  })

  it('문장 검색은 서버가 보낸 순서를 그대로 쓰고 날짜별 수를 읽지 않는다', async () => {
    media = [
      photo('old', { taken_at: '2024-01-01T00:00:00Z' }),
      photo('new', { taken_at: '2026-12-01T00:00:00Z' }),
      photo('mid', { taken_at: '2025-01-01T00:00:00Z' }),
    ]
    renderGallery('/gallery?q=바다')
    await waitFor(() => expect(screen.getAllByTestId('photo-item')).toHaveLength(3))
    expect(screen.getAllByTestId('photo-item').map((x) => x.dataset.mediaId)).toEqual([
      'old',
      'new',
      'mid',
    ])
    expect(listCalls('/api/v1/media/dates')).toEqual([])
  })

  it('고른 사진을 휴지통으로 옮기고, 되돌리면 서버가 알려 준 버전으로 다시 보낸다', async () => {
    media = [photo('s1', { version: 3 }), photo('s2'), photo('s3')]
    renderGallery()
    await waitFor(() => expect(screen.getAllByTestId('photo-item')).toHaveLength(3))
    fireEvent.click(screen.getByTestId('gallery-select'))
    expect(screen.getByTestId('selection-trash')).toBeDisabled()
    for (const i of [0, 1]) fireEvent.click(screen.getAllByTestId('photo-item')[i]!.firstChild!)
    expect(screen.getByTestId('selection-count')).toHaveTextContent('2장')
    expect(screen.queryByTestId('lightbox')).not.toBeInTheDocument()

    const answer = (data: object) =>
      post.mockResolvedValueOnce({ data, response: new Response(null, { status: 200 }) } as never)
    answer({ succeeded: ['s1'], conflicts: [{ id: 's2', version: 9 }], missing: [] })
    media = media.slice(1)
    fireEvent.click(screen.getByTestId('selection-trash'))
    const toast = await screen.findByTestId('toast')
    expect(toast).toHaveTextContent('1장을 휴지통으로 옮겼습니다. 1장은 다른 기기에서 먼저 바뀌어')
    await waitFor(() => expect(screen.queryByTestId('selection-bar')).not.toBeInTheDocument())
    expect(screen.getAllByTestId('photo-item')).toHaveLength(2)

    answer({ succeeded: [], conflicts: [{ id: 's1', version: 7 }], missing: [] })
    fireEvent.click(screen.getByTestId('toast-action'))
    await screen.findByText('1장을 복원했습니다.')
    expect(batches()).toEqual([
      {
        action: 'trash',
        items: [
          { id: 's1', version: 3 },
          { id: 's2', version: 1 },
        ],
      },
      { action: 'restore', items: [{ id: 's1', version: 4 }] },
      { action: 'restore', items: [{ id: 's1', version: 7 }] },
    ])
  })

  it('길게 누르면 선택을 시작하고, 손을 뗄 때 사진을 열지 않는다', async () => {
    media = [photo('l1'), photo('l2')]
    renderGallery()
    await waitFor(() => expect(screen.getAllByTestId('photo-item')).toHaveLength(2))
    vi.useFakeTimers()
    const button = screen.getAllByTestId('photo-item')[0]!.firstChild!
    fireEvent.pointerDown(button, { button: 0 })
    act(() => void vi.advanceTimersByTime(600))
    fireEvent.pointerUp(button)
    fireEvent.click(button)
    expect(screen.getByTestId('selection-count')).toHaveTextContent('1장')
    expect(screen.queryByTestId('lightbox')).not.toBeInTheDocument()
    fireEvent.keyDown(document, { key: 'Escape' })
    expect(screen.queryByTestId('selection-bar')).not.toBeInTheDocument()
  })
})

describe('사진 한 장', () => {
  it('상태가 없는 이전 사진은 원본이 있고 처리가 끝난 것으로 본다', async () => {
    media = [photo('p1', { byte_size: 2_500_000, width_px: 4032, height_px: 3024 })]
    renderGallery('/media/p1')
    const info = await screen.findByTestId('media-info')
    expect(info).toHaveTextContent('보관됨')
    expect(info).toHaveTextContent('완료')
    expect(info).toHaveTextContent('4032 × 3024 · 2.5MB')
    expect(screen.getByTestId('media-download')).toBeEnabled()
  })

  it('재생할 수 없는 동영상은 오류 대신 변환 안내를 보인다', async () => {
    media = [
      photo('p2', {
        media_type: 'video',
        mime_type: 'video/quicktime',
        original_url: 'https://r2/clip.mov',
      }),
    ]
    vi.spyOn(HTMLMediaElement.prototype, 'canPlayType').mockReturnValue('')
    renderGallery('/media/p2')
    expect(await screen.findByTestId('video-notice')).toHaveTextContent(ko.gallery.needsConvert)
    expect(screen.queryByTestId('lightbox-video')).not.toBeInTheDocument()
  })

  it('휴지통의 사진에는 복원만 둔다', async () => {
    media = [photo('p3', { deleted_at: '2026-12-30T00:00:00Z', version: 5 })]
    renderGallery('/media/p3')
    fireEvent.click(await screen.findByTestId('media-restore'))
    await screen.findByTestId('toast')
    expect(batches()).toEqual([{ action: 'restore', items: [{ id: 'p3', version: 5 }] }])
    expect(screen.queryByTestId('media-trash')).not.toBeInTheDocument()
  })
})
