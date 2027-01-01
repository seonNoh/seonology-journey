import { QueryClientProvider, type QueryClient } from '@tanstack/react-query'
import {
  act,
  createEvent,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/api/client'
import i18n from '@/app/i18n'
import { createQueryClient } from '@/app/queryClient'
import { ToastProvider } from '@/components/Toast'
import { groupFiles, pickFiles, toUploadable, UnreadableImageError } from './files'
import { COMMON_REPLIES, receiptOf } from './fixtures'
import { ReceiptDrop } from './ReceiptDrop'
import { UploadList } from './UploadList'
import { resetUploads } from './uploads'

const photo = (name: string, type = 'image/jpeg') => new File([`bytes-${name}`], name, { type })

/** 보낸 순서와 진행률을 시험이 정하는 XHR */
class FakeXhr {
  static sent: FakeXhr[] = []
  static status = 200
  static auto = true
  upload: { onprogress?: (e: { loaded: number }) => void } = {}
  headers: Record<string, string> = {}
  onload?: () => void
  onerror?: () => void
  status = 0
  url = ''
  body?: Blob
  open(_method: string, url: string) {
    this.url = url
  }
  setRequestHeader(k: string, v: string) {
    this.headers[k] = v
  }
  send(body: Blob) {
    this.body = body
    FakeXhr.sent.push(this)
    if (FakeXhr.auto) queueMicrotask(() => this.finish())
  }
  finish() {
    this.status = FakeXhr.status
    this.onload?.()
  }
}

let qc: QueryClient
let state: string
let duplicates: string[]
let post: ReturnType<typeof vi.spyOn>
let remove: ReturnType<typeof vi.spyOn>
const reply = (data: unknown, status = 200) => ({ data, response: new Response(null, { status }) })
const scanOf = (id: string) => ({
  id,
  state,
  receipt_ids: state === 'done' ? ['r1'] : [],
  failure_code: state === 'failed' ? 'MODEL_UNAVAILABLE' : null,
  doc_type: 'receipt',
  version: 1,
})

interface CreateBody {
  id: string
  visibility: string
  captured_at?: string
  files: { page: number; mime_type: string; byte_size: number; sha256_hex: string }[]
}
const created = (): CreateBody[] =>
  post.mock.calls
    .filter((c: unknown[]) => c[0] === '/api/v1/receipt-scans')
    .map((c: unknown[]) => (c[1] as { body: CreateBody }).body)
const submitted = () =>
  post.mock.calls.filter((c: unknown[]) => String(c[0]).endsWith('/submit')).length

beforeEach(async () => {
  await i18n.changeLanguage('ko')
  resetUploads()
  qc = createQueryClient()
  state = 'reading'
  duplicates = []
  FakeXhr.sent = []
  FakeXhr.status = 200
  FakeXhr.auto = true
  vi.stubGlobal('XMLHttpRequest', FakeXhr)
  vi.spyOn(api, 'GET').mockImplementation((async (
    path: string,
    o: { params: { path: { id: string } } },
  ) =>
    reply(
      path === '/api/v1/receipt-scans/{id}'
        ? scanOf(o.params.path.id)
        : path === '/api/v1/receipts/{id}'
          ? receiptOf({ id: o.params.path.id })
          : (COMMON_REPLIES[path] ?? { items: [], nextCursor: null }),
    )) as never)
  post = vi.spyOn(api, 'POST').mockImplementation((async (
    path: string,
    o: { body: CreateBody; params: { path: { id: string } } },
  ) => {
    if (path !== '/api/v1/receipt-scans') return reply(scanOf(o.params.path.id), 202)
    return reply(
      {
        scan: { ...scanOf(o.body.id), state: 'uploading' },
        uploads: o.body.files.map((f) => ({
          page: f.page,
          target: {
            url: `https://up.example/${f.page}`,
            method: 'PUT',
            headers: { 'Content-Type': f.mime_type },
          },
        })),
        duplicate_receipt_ids: duplicates,
      },
      201,
    )
  }) as never) as never
  remove = vi.spyOn(api, 'DELETE').mockResolvedValue(reply(undefined, 204) as never) as never
})

afterEach(() => {
  qc.clear()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

const show = () =>
  render(
    <QueryClientProvider client={qc}>
      <ToastProvider>
        <MemoryRouter>
          <ReceiptDrop>
            {(open) => (
              <>
                <button onClick={open}>고르기</button>
                <UploadList onReupload={open} />
              </>
            )}
          </ReceiptDrop>
        </MemoryRouter>
      </ToastProvider>
    </QueryClientProvider>,
  )

function drop(files: File[]) {
  const target = screen.getByTestId('receipt-drop')
  const data = { dataTransfer: { types: ['Files'], files } }
  fireEvent.dragEnter(target, data)
  expect(screen.getByTestId('receipt-drop-overlay')).toBeInTheDocument()
  const over = createEvent.dragOver(target, data)
  fireEvent(target, over)
  // 막지 않으면 브라우저가 놓은 파일을 연다
  expect(over.defaultPrevented).toBe(true)
  fireEvent.drop(target, data)
  expect(screen.queryByTestId('receipt-drop-overlay')).toBeNull()
}

describe('파일 끌어 놓기 등록', () => {
  it('등록, 쪽별 PUT, 인식 시작을 차례로 하고 읽은 영수증을 연다', async () => {
    const user = userEvent.setup()
    show()
    drop([photo('a.jpg'), photo('b.png', 'image/png')])
    expect(within(screen.getByTestId('receipt-picked')).getAllByRole('listitem')).toHaveLength(2)
    await user.click(screen.getByTestId('receipt-together'))
    await user.click(screen.getByTestId('receipt-private'))
    await user.click(screen.getByTestId('receipt-upload'))

    await waitFor(() => expect(submitted()).toBe(1))
    const [body] = created()
    expect(body.visibility).toBe('private')
    expect(body.files.map((f) => [f.page, f.mime_type])).toEqual([
      [1, 'image/jpeg'],
      [2, 'image/png'],
    ])
    expect(body.files[0].sha256_hex).toMatch(/^[0-9a-f]{64}$/)
    expect(FakeXhr.sent.map((x) => [x.url, x.headers])).toEqual([
      ['https://up.example/1', { 'Content-Type': 'image/jpeg' }],
      ['https://up.example/2', { 'Content-Type': 'image/png' }],
    ])
    expect(await screen.findByText('읽는 중')).toBeInTheDocument()
    state = 'done'
    await act(() => qc.invalidateQueries({ queryKey: ['receipt-scan'] }))
    expect(await screen.findByTestId('receipt-open')).toHaveAttribute('href', '/receipts/r1')
  })

  it('따로 올리면 장마다, PDF는 파일마다 영수증 하나로 등록한다', async () => {
    const user = userEvent.setup()
    show()
    drop([photo('a.jpg'), photo('b.jpg'), photo('c.pdf', 'application/pdf')])
    await user.click(screen.getByTestId('receipt-upload'))
    await waitFor(() => expect(submitted()).toBe(3))
    expect(created().map((b) => b.files.map((f) => f.mime_type))).toEqual([
      ['image/jpeg'],
      ['image/jpeg'],
      ['application/pdf'],
    ])
    expect(created()[2]).not.toHaveProperty('captured_at')
  })

  it('보낸 양을 진행률로 보인다', async () => {
    const user = userEvent.setup()
    FakeXhr.auto = false
    show()
    drop([photo('a.jpg')])
    await user.click(screen.getByTestId('receipt-upload'))
    await waitFor(() => expect(FakeXhr.sent).toHaveLength(1))
    const [xhr] = FakeXhr.sent
    act(() => xhr.upload.onprogress?.({ loaded: Math.ceil(xhr.body!.size / 2) }))
    expect(Number(screen.getByRole('progressbar').getAttribute('aria-valuenow'))).toBeGreaterThan(
      40,
    )
    expect(submitted()).toBe(0)
    act(() => xhr.finish())
    await waitFor(() => expect(submitted()).toBe(1))
  })

  it('이미 등록한 파일은 올리기 전에 묻고, 취소하면 등록을 지운다', async () => {
    const user = userEvent.setup()
    duplicates = ['old-1']
    show()
    drop([photo('a.jpg')])
    await user.click(screen.getByTestId('receipt-upload'))
    const box = await screen.findByTestId('upload-duplicate')
    expect(within(box).getByRole('link')).toHaveAttribute('href', '/receipts/old-1')
    expect(FakeXhr.sent).toHaveLength(0)
    await user.click(screen.getByTestId('upload-cancel'))
    await waitFor(() => expect(remove).toHaveBeenCalledTimes(1))
    expect(screen.queryByTestId('receipt-uploads')).toBeNull()

    drop([photo('a.jpg')])
    await user.click(screen.getByTestId('receipt-upload'))
    await user.click(await screen.findByTestId('upload-anyway'))
    await waitFor(() => expect(submitted()).toBe(1))
  })

  it('전송에 실패하면 이유와 다시 보내기를 보인다', async () => {
    const user = userEvent.setup()
    FakeXhr.status = 403
    show()
    drop([photo('a.jpg')])
    await user.click(screen.getByTestId('receipt-upload'))
    const again = await screen.findByTestId('upload-retry')
    FakeXhr.status = 200
    await user.click(again)
    await waitFor(() => expect(submitted()).toBe(1))
    // 기한이 지난 주소를 다시 쓰지 않고 새로 등록한다
    expect(created()).toHaveLength(2)
    expect(remove).toHaveBeenCalledTimes(1)
  })

  it('읽지 못하면 다시 읽기와 직접 입력을 보인다', async () => {
    const user = userEvent.setup()
    state = 'failed'
    show()
    drop([photo('a.jpg')])
    await user.click(screen.getByTestId('receipt-upload'))
    expect(await screen.findByTestId('scan-manual')).toHaveAttribute('href', '/ledger/new')
    expect(screen.queryByText(/MODEL_UNAVAILABLE/)).toBeNull()
    await user.click(screen.getByTestId('scan-retry'))
    await waitFor(() =>
      expect(post.mock.calls.some((c: unknown[]) => String(c[0]).endsWith('/retry'))).toBe(true),
    )
  })

  it('사진이 10장을 넘거나 받을 수 없는 형식이면 올리지 않고 알린다', () => {
    show()
    drop(Array.from({ length: 11 }, (_, i) => photo(`${i}.jpg`)))
    expect(screen.getByRole('alert')).toHaveTextContent('10장')
    drop([photo('a.txt', 'text/plain')])
    expect(screen.getAllByRole('alert')[1]).toHaveTextContent('a.txt')
    expect(screen.queryByTestId('receipt-upload')).toBeNull()
  })
})

describe('파일 고르기', () => {
  it('HEIC과 AVIF를 받고, 형식이 비면 확장자로 정한다', () => {
    const p = pickFiles([
      photo('a.heic', ''),
      photo('b.avif', 'image/avif'),
      photo('c.gif', 'image/gif'),
    ])
    expect(p.images.map((f) => f.name)).toEqual(['a.heic', 'b.avif'])
    expect(p.rejected).toEqual(['c.gif'])
    expect(groupFiles(p, true)).toHaveLength(1)
    expect(groupFiles(p, false)).toHaveLength(2)
  })

  it('브라우저가 열지 못하는 사진은 오류로 알리고, 서버가 받는 형식은 그대로 보낸다', async () => {
    vi.stubGlobal('createImageBitmap', vi.fn().mockRejectedValue(new Error('unsupported')))
    await expect(toUploadable(photo('a.heic', 'image/heic'))).rejects.toThrow(UnreadableImageError)
    const jpeg = photo('a.jpg')
    expect(await toUploadable(jpeg)).toBe(jpeg)
  })
})
