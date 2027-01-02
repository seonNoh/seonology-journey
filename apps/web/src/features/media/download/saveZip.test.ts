import { afterEach, describe, expect, it, vi } from 'vitest'
import { saveZip } from './saveZip'
import { contentOf, fakeFile, fakeServer, photo, unzip } from './testing'
import type { SaveProgress } from './types'

afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

const trip = { kind: 'trip', tripId: 't1', title: '도쿄' } as const
const run = (
  file: ReturnType<typeof fakeFile>,
  source: Parameters<typeof saveZip>[1] = trip,
  signal = new AbortController().signal,
  onProgress: (p: SaveProgress) => void = () => {},
) => saveZip(file.handle, source, signal, onProgress)

describe('브라우저에서 만드는 zip', () => {
  it('모든 쪽의 사진을 촬영 시각 순서로 담고, 같은 이름에 번호를 붙인다', async () => {
    const server = fakeServer([
      photo('c', { taken_at: '2026-12-31T15:04:06Z' }),
      photo('a'),
      photo('b'),
      photo('ticket', { media_type: 'voucher' }),
      photo('wait', { media_type: 'video', original_state: 'pending' }),
      photo('skip', { media_type: 'video', original_state: 'skipped' }),
    ])
    const file = fakeFile()
    const seen: SaveProgress[] = []
    const result = await run(file, trip, undefined, (p) => seen.push(p))
    const files = unzip(file.state.saved!)
    expect(files).toEqual({
      '20270101_000405_IMG.jpg': contentOf('a'),
      '20270101_000405_IMG_2.jpg': contentOf('b'),
      '20270101_000406_IMG.jpg': contentOf('c'),
    })
    for (const name of Object.keys(files)) expect(name).toMatch(/^\d{8}_\d{6}_/)
    expect(result).toEqual({ files: 3, bytes: 27, skipped: 2 })
    expect(seen[0]).toMatchObject({ files: 0, totalFiles: 3, totalBytes: 27, skipped: 2 })
    expect(seen.at(-1)).toMatchObject({ files: 3, bytes: 27 })
    expect(file.abort).not.toHaveBeenCalled()
    expect(file.remove).not.toHaveBeenCalled()
    // 없는 원본은 조회하지도 않는다
    expect(server.fetch.mock.calls.map(([url]) => url)).toEqual([
      'https://r2/a',
      'https://r2/b',
      'https://r2/c',
    ])
  })

  it('원본 주소는 파일마다 받기 직전에 새로 받는다', async () => {
    const server = fakeServer([photo('a'), photo('b')])
    await run(fakeFile())
    const details = server.get.mock.invocationCallOrder.slice(-2)
    const downloads = server.fetch.mock.invocationCallOrder
    expect(details[0]).toBeLessThan(downloads[0]!)
    expect(downloads[0]).toBeLessThan(details[1]!)
    expect(details[1]).toBeLessThan(downloads[1]!)
    expect(server.fetch.mock.calls[0]![1]).toMatchObject({ cache: 'no-store' })
  })

  it('고른 사진에서 원본이 없거나 지워진 것은 빼고 센다', async () => {
    fakeServer([photo('a'), photo('wait', { original_state: 'pending' })])
    const file = fakeFile()
    const result = await run(file, { kind: 'media', mediaIds: ['a', 'a', 'wait', 'gone'] })
    expect(result).toMatchObject({ files: 1, skipped: 2 })
    expect(Object.values(unzip(file.state.saved!))).toEqual([contentOf('a')])
  })

  it('넣을 원본이 없으면 빈 zip을 남기지 않는다', async () => {
    fakeServer([photo('wait', { original_state: 'pending' })])
    const file = fakeFile()
    expect(await run(file)).toMatchObject({ files: 0, skipped: 1 })
    expect(file.abort).toHaveBeenCalledTimes(1)
    expect(file.state.saved).toBeNull()
    expect(file.remove).toHaveBeenCalledTimes(1)
  })

  it('받는 중에 중단하면 쓰기를 취소하고 빈 파일을 지운다', async () => {
    const server = fakeServer([photo('a'), photo('b')])
    const controller = new AbortController()
    server.fetch.mockImplementation(async (url, init) => {
      if (url.endsWith('a')) return new Response(contentOf('a'))
      // 일부만 보내고 멈춘 연결
      return new Response(
        new ReadableStream({
          start(c) {
            c.enqueue(new TextEncoder().encode('con'))
            init!.signal!.addEventListener('abort', () => c.error(init!.signal!.reason))
          },
        }),
      )
    })
    const file = fakeFile()
    const saving = run(file, trip, controller.signal, (p) => {
      if (p.files === 1) setTimeout(() => controller.abort(), 20)
    })
    await expect(saving).rejects.toMatchObject({ name: 'AbortError' })
    expect(file.abort).toHaveBeenCalledTimes(1)
    expect(file.state.saved).toBeNull()
    expect(file.remove).toHaveBeenCalledTimes(1)
  })

  it('받은 크기가 다르면 실패하고, 덮어쓰려던 파일은 지우지 않는다', async () => {
    const server = fakeServer([photo('a')])
    server.fetch.mockImplementation(async () => new Response('cut'))
    const file = fakeFile('원래 내용')
    await expect(run(file)).rejects.toThrow('크기')
    expect(file.abort).toHaveBeenCalledTimes(1)
    expect(file.state.saved).toBeNull()
    expect(file.remove).not.toHaveBeenCalled()
  })

  it('받기 전의 실패는 새 주소로 다시 시도하고, 계속 실패하면 쓰기를 취소한다', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
    const server = fakeServer([photo('a')])
    server.fetch.mockResolvedValueOnce(new Response('expired', { status: 403 }))
    const file = fakeFile()
    const ok = run(file)
    await vi.advanceTimersByTimeAsync(1000)
    expect(await ok).toMatchObject({ files: 1 })
    expect(server.fetch).toHaveBeenCalledTimes(2)

    server.fetch.mockImplementation(async () => new Response('', { status: 500 }))
    const failed = fakeFile()
    const saving = expect(run(failed)).rejects.toThrow('500')
    await vi.advanceTimersByTimeAsync(5000)
    await saving
    expect(server.fetch).toHaveBeenCalledTimes(5)
    expect(failed.abort).toHaveBeenCalledTimes(1)
    expect(failed.remove).toHaveBeenCalledTimes(1)
  })
})
