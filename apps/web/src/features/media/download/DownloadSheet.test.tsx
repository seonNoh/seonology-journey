import { StrictMode } from 'react'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/api/client'
import i18n from '@/app/i18n'
import { DownloadSheet, type DownloadSource } from './DownloadSheet'
import { contentOf, fakeFile, fakeServer, photo, unzip } from './testing'

const trip: DownloadSource = { kind: 'trip', tripId: 't1', title: '도쿄' }

const open = (source: DownloadSource = trip) => {
  const onClose = vi.fn()
  const view = render(
    <StrictMode>
      <DownloadSheet open onClose={onClose} source={source} />
    </StrictMode>,
  )
  return { onClose, ...view }
}

const withPicker = (picker: () => Promise<unknown>) => {
  const spy = vi.fn(picker)
  vi.stubGlobal('showSaveFilePicker', spy)
  return spy
}

const serverZip = (items: object[], skipped_count = 0) =>
  vi.spyOn(api, 'POST').mockResolvedValue({
    data: { items, skipped_count },
    response: new Response(null, { status: 201 }),
  } as never)

const zipFile = (expires: number) => ({
  url: 'https://api/zip/1',
  file_name: '도쿄.zip',
  item_count: 2,
  byte_size: 3 * 1024 ** 2,
  expires_at: new Date(Date.now() + expires).toISOString(),
})

beforeEach(async () => {
  await i18n.changeLanguage('ko')
})
afterEach(() => {
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

describe('원본 내려받기', () => {
  it('누른 동작 안에서 저장 창을 열고 결과를 알린다', async () => {
    fakeServer([photo('a'), photo('wait', { original_state: 'pending' })])
    const file = fakeFile()
    const picker = withPicker(async () => file.handle)
    open()
    fireEvent.click(screen.getByTestId('download-save'))
    expect(picker).toHaveBeenCalledWith(expect.objectContaining({ suggestedName: '도쿄.zip' }))
    expect(await screen.findByTestId('download-saved')).toHaveTextContent('원본 1개')
    expect(screen.getByTestId('download-skipped')).toHaveTextContent('1개는 제외')
    expect(Object.values(unzip(file.state.saved!))).toEqual([contentOf('a')])
  })

  it('저장 창을 닫으면 아무 일도 하지 않는다', async () => {
    const { get } = fakeServer([photo('a')])
    withPicker(() => Promise.reject(new DOMException('closed', 'AbortError')))
    open()
    fireEvent.click(screen.getByTestId('download-save'))
    await Promise.resolve()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
    expect(get).not.toHaveBeenCalled()
  })

  it.each(['중단', '화면 닫기'])('%s: 쓰기를 취소한다', async (how) => {
    const server = fakeServer([photo('a')])
    server.fetch.mockImplementation(
      (_url, init) =>
        new Promise((_ok, fail) => {
          init!.signal!.addEventListener('abort', () => fail(init!.signal!.reason))
        }),
    )
    const file = fakeFile()
    withPicker(async () => file.handle)
    const { unmount } = open()
    fireEvent.click(screen.getByTestId('download-save'))
    await waitFor(() => expect(server.fetch).toHaveBeenCalled())
    if (how === '중단') {
      fireEvent.click(screen.getByTestId('download-stop'))
      expect(await screen.findByText(/저장을 중단했습니다/)).toBeInTheDocument()
    } else unmount()
    await waitFor(() => expect(file.remove).toHaveBeenCalledTimes(1))
    expect(file.abort).toHaveBeenCalledTimes(1)
    expect(file.state.saved).toBeNull()
  })

  it('저장하는 동안 닫으면 먼저 묻는다', async () => {
    const server = fakeServer([photo('a')])
    server.fetch.mockImplementation(() => new Promise(() => {}))
    withPicker(async () => fakeFile().handle)
    const { onClose } = open()
    fireEvent.click(screen.getByTestId('download-save'))
    await screen.findByTestId('download-saving')
    fireEvent.click(screen.getByTestId('sheet-backdrop'))
    expect(await screen.findByText('지금까지 받은 원본은 저장되지 않습니다.')).toBeInTheDocument()
    expect(onClose).not.toHaveBeenCalled()
  })

  it('저장 창이 없는 브라우저는 서버 zip의 주소를 보인다', async () => {
    const post = serverZip(
      [zipFile(3600_000), { ...zipFile(3600_000), url: 'https://api/zip/2' }],
      3,
    )
    open()
    expect(screen.queryByTestId('download-save')).not.toBeInTheDocument()
    fireEvent.click(screen.getByTestId('download-server'))
    const links = await screen.findAllByTestId('download-link')
    expect(links.map((a) => a.getAttribute('href'))).toEqual([
      'https://api/zip/1',
      'https://api/zip/2',
    ])
    expect(links[0]).toHaveTextContent('2개 · 3.0MB')
    expect(screen.getByTestId('download-skipped')).toHaveTextContent('3개')
    expect(post.mock.calls[0]![1]).toMatchObject({ body: { trip_id: 't1' } })
  })

  it('만료된 주소는 열지 않고 다시 받게 한다', async () => {
    serverZip([zipFile(-1)])
    open()
    fireEvent.click(screen.getByTestId('download-server'))
    // 이벤트를 막으면 false이다
    expect(fireEvent.click(await screen.findByTestId('download-link'))).toBe(false)
    expect(screen.getByRole('alert')).toHaveTextContent('만료')
    expect(screen.getByTestId('download-server')).toBeEnabled()
  })

  it('한 장이면 서명한 원본 주소를 바로 연다', async () => {
    fakeServer([photo('a')])
    const opened: string[] = []
    vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (
      this: HTMLAnchorElement,
    ) {
      opened.push(this.href)
    })
    open({ kind: 'media', mediaIds: ['a'] })
    fireEvent.click(screen.getByTestId('download-file'))
    await waitFor(() => expect(opened).toEqual(['https://r2/a']))
  })

  it('한 장의 원본이 서버에 없으면 알린다', async () => {
    fakeServer([photo('a', { original_state: 'skipped' })])
    open({ kind: 'media', mediaIds: ['a'] })
    fireEvent.click(screen.getByTestId('download-file'))
    expect(await screen.findByRole('alert')).toHaveTextContent('원본이 없습니다')
  })
})
