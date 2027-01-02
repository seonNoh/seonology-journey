import { useState } from 'react'
import { QueryClientProvider, type QueryClient } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/api/client'
import type { ShareLink } from '@/api/types'
import i18n from '@/app/i18n'
import { ko } from '@/app/locales/ko'
import { createQueryClient } from '@/app/queryClient'
import { ToastProvider } from '@/components/Toast'
import ShareSheet from './ShareSheet'
import type { ShareTarget } from './types'

const URL_ONCE = 'https://journey.test/s/tok-once'
const DAY = 86_400_000
const link = (id: string, change: Partial<ShareLink> = {}): ShareLink => ({
  id,
  kind: 'trip',
  trip_id: 't1',
  album_id: null,
  title: id,
  include_plan: false,
  allow_original: false,
  expires_at: new Date(Date.now() + DAY).toISOString(),
  revoked_at: null,
  view_count: 0,
  created_at: new Date().toISOString(),
  ...change,
})
const trip: ShareTarget = { kind: 'trip', tripId: 't1', title: '겨울 여행' }
const album: ShareTarget = { kind: 'album', albumId: 'a1', title: '베스트' }

let qc: QueryClient
let links: ShareLink[]

function Host({ target }: { target: ShareTarget }) {
  const [open, setOpen] = useState(true)
  return (
    <>
      <button onClick={() => setOpen(true)}>reopen</button>
      <ShareSheet open={open} onClose={() => setOpen(false)} target={target} />
    </>
  )
}
const show = (target: ShareTarget) =>
  render(
    <QueryClientProvider client={qc}>
      <ToastProvider>
        <Host target={target} />
      </ToastProvider>
    </QueryClientProvider>,
  )
const mockCreate = () =>
  vi.spyOn(api, 'POST').mockImplementation((async (_path: string, { body }: { body: never }) => {
    const made = link((body as ShareLink).id, body)
    links.unshift(made)
    return { data: { ...made, url: URL_ONCE }, response: new Response(null, { status: 201 }) }
  }) as never)

beforeEach(async () => {
  await i18n.changeLanguage('ko')
  qc = createQueryClient()
  links = []
  vi.spyOn(api, 'GET').mockImplementation((async () => ({
    data: { items: [...links], nextCursor: null },
    response: new Response(null, { status: 200 }),
  })) as never)
})
afterEach(() => {
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
  qc.clear()
})

describe('공유 시트', () => {
  it('기본값은 14일이고 일정과 원본을 공개하지 않는다', async () => {
    const post = mockCreate()
    show(trip)
    expect(screen.getByText(ko.share.planHint)).toHaveTextContent(
      '숙소 외 일반 카드 제목에 적은 내용은 그대로 공개됩니다.',
    )
    const days = within(screen.getByTestId('share-days')).getAllByRole('option')
    expect(Math.max(...days.map((o) => Number((o as HTMLOptionElement).value)))).toBe(90)
    fireEvent.click(screen.getByTestId('share-create'))
    await screen.findByTestId('share-url')
    expect(post.mock.calls[0]?.[1]).toMatchObject({
      body: {
        kind: 'trip',
        trip_id: 't1',
        title: '겨울 여행',
        include_plan: false,
        allow_original: false,
        expires_in_days: 14,
      },
    })
  })

  it('고른 값을 보낸다', async () => {
    const post = mockCreate()
    show(trip)
    fireEvent.change(screen.getByTestId('share-name'), { target: { value: ' 도쿄 ' } })
    fireEvent.change(screen.getByTestId('share-days'), { target: { value: '90' } })
    fireEvent.click(screen.getByRole('switch', { name: ko.share.plan }))
    fireEvent.click(screen.getByRole('switch', { name: ko.share.original }))
    fireEvent.click(screen.getByTestId('share-create'))
    await screen.findByTestId('share-url')
    expect(post.mock.calls[0]?.[1]).toMatchObject({
      body: { title: '도쿄', include_plan: true, allow_original: true, expires_in_days: 90 },
    })
  })

  it('앨범에는 일정 포함이 없다', async () => {
    const post = mockCreate()
    show(album)
    expect(screen.queryByRole('switch', { name: ko.share.plan })).not.toBeInTheDocument()
    expect(screen.queryByText(ko.share.planHint)).not.toBeInTheDocument()
    fireEvent.click(screen.getByTestId('share-create'))
    await screen.findByTestId('share-url')
    const { body } = post.mock.calls[0]?.[1] as unknown as { body: object }
    expect(body).toMatchObject({ kind: 'album', album_id: 'a1' })
    expect(body).not.toHaveProperty('include_plan')
    expect(body).not.toHaveProperty('trip_id')
  })

  it('주소를 복사하고, 닫으면 주소가 화면과 저장소와 조회 캐시에 남지 않는다', async () => {
    const writeText = vi.fn(async () => {})
    vi.stubGlobal(
      'navigator',
      Object.assign(Object.create(navigator), { clipboard: { writeText } }),
    )
    mockCreate()
    show(trip)
    fireEvent.click(screen.getByTestId('share-create'))
    expect(await screen.findByTestId('share-url')).toHaveValue(URL_ONCE)
    expect(screen.getByText(ko.share.once)).toBeInTheDocument()
    fireEvent.click(screen.getByTestId('share-copy'))
    expect(await screen.findByText(ko.share.copied)).toBeInTheDocument()
    expect(writeText).toHaveBeenCalledWith(URL_ONCE)

    expect(await screen.findAllByTestId('share-link')).toHaveLength(1)
    fireEvent.click(screen.getByRole('button', { name: ko.common.close }))
    fireEvent.click(screen.getByText('reopen'))
    expect(await screen.findByTestId('share-create')).toBeInTheDocument()
    expect(screen.queryByTestId('share-url')).not.toBeInTheDocument()
    const kept = [
      JSON.stringify(
        qc
          .getQueryCache()
          .getAll()
          .map((q) => q.state.data),
      ),
      JSON.stringify({ ...localStorage }),
      JSON.stringify({ ...sessionStorage }),
      JSON.stringify(window.history.state),
    ].join()
    expect(kept).not.toContain('tok-once')
  })

  it('복사가 막히면 직접 복사하도록 알린다', async () => {
    vi.stubGlobal('navigator', Object.assign(Object.create(navigator), { clipboard: undefined }))
    mockCreate()
    show(trip)
    fireEvent.click(screen.getByTestId('share-create'))
    fireEvent.click(await screen.findByTestId('share-copy'))
    expect(await screen.findByText(ko.share.copyFailed)).toBeInTheDocument()
  })

  it('이 여행의 사용 중인 링크만 보이고, 확인한 뒤 중지한다', async () => {
    links = [
      link('mine'),
      link('revoked', { revoked_at: new Date().toISOString() }),
      link('expired', { expires_at: new Date(Date.now() - DAY).toISOString() }),
      link('other', { trip_id: 't2' }),
      link('album', { kind: 'album', trip_id: null, album_id: 'a1' }),
    ]
    const del = vi.spyOn(api, 'DELETE').mockImplementation((async () => {
      links = links.filter((l) => l.id !== 'mine')
      return { response: new Response(null, { status: 204 }) }
    }) as never)
    show(trip)
    const rows = await screen.findAllByTestId('share-link')
    expect(rows).toHaveLength(1)
    expect(rows[0]).toHaveTextContent('mine')
    fireEvent.click(screen.getByTestId('share-stop'))
    expect(del).not.toHaveBeenCalled()
    fireEvent.click(screen.getByTestId('confirm-ok'))
    await waitFor(() => expect(screen.queryByTestId('share-link')).not.toBeInTheDocument())
    expect(del.mock.calls[0]?.[1]).toMatchObject({ params: { path: { id: 'mine' } } })
  })

  it('방금 만든 링크를 중지하면 주소도 지운다', async () => {
    mockCreate()
    vi.spyOn(api, 'DELETE').mockImplementation((async () => {
      links = []
      return { response: new Response(null, { status: 204 }) }
    }) as never)
    show(trip)
    fireEvent.click(screen.getByTestId('share-create'))
    await screen.findByTestId('share-url')
    fireEvent.click(await screen.findByTestId('share-stop'))
    fireEvent.click(screen.getByTestId('confirm-ok'))
    await waitFor(() => expect(screen.queryByTestId('share-url')).not.toBeInTheDocument())
  })
})
