import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { MediaItem } from '@/api/types'
import { UploadQueue } from './queue'
import * as upload from './upload'
import type { UploadHooks, UploadJob, UploadOutcome } from './upload'

interface Call {
  job: UploadJob
  hooks: UploadHooks
  finish: (outcome: UploadOutcome) => void
  fail: (e: unknown) => void
}
let calls: Call[]
let discard: ReturnType<typeof vi.spyOn>
let queue: UploadQueue
const done = { media: { id: 'm' } as MediaItem }
const files = (...names: string[]) => names.map((n) => new File([n], n, { type: 'image/png' }))
const states = () => queue.getItems().map((i) => i.state)
const flush = () => vi.advanceTimersByTimeAsync(0)

beforeEach(() => {
  vi.useFakeTimers()
  calls = []
  queue = new UploadQueue()
  vi.spyOn(upload, 'uploadFile').mockImplementation(
    (job, hooks) =>
      new Promise((finish, fail) => {
        calls.push({ job, hooks, finish, fail })
        hooks.signal.addEventListener('abort', () => fail(hooks.signal.reason))
        hooks.onStage('put')
      }),
  )
  discard = vi.spyOn(upload, 'discardUpload').mockResolvedValue()
})
afterEach(() => {
  vi.useRealTimers()
  vi.restoreAllMocks()
})

describe('올리기 대기열', () => {
  it('묶음이 여러 개여도 한 번에 두 파일만 올리고, 같은 묶음은 한 번만 받는다', async () => {
    const onIdle = vi.fn()
    queue.handlers.onIdle = onIdle
    const batch = { id: 1, tripId: 't', files: files('a', 'b') }
    queue.add(batch)
    queue.add(batch)
    queue.add({ id: 2, tripId: 't', files: files('c') })
    expect(states()).toEqual(['put', 'put', 'queued'])
    calls[0].finish(done)
    await flush()
    expect(states()).toEqual(['done', 'put', 'put'])
    calls[1].finish(done)
    calls[2].finish({ existingId: 'old' })
    await flush()
    expect(onIdle.mock.calls).toEqual([[2]])
    await vi.advanceTimersByTimeAsync(4000)
    expect(queue.getItems()).toEqual([])
  })

  it('멈추면 다음 파일이 시작하고, 이어서 올리면 같은 작업을 다시 쓴다', async () => {
    queue.add({ id: 1, tripId: 't', files: files('a', 'b', 'c') })
    const [a] = queue.getItems()
    queue.pause(a.id)
    expect(calls[0].hooks.signal.aborted).toBe(true)
    await flush()
    expect(states()).toEqual(['paused', 'put', 'put'])
    queue.resume(a.id)
    expect(states()[0]).toBe('queued')
    calls[1].finish(done)
    await flush()
    expect(calls[3].job).toBe(calls[0].job)
    expect(states()[0]).toBe('put')
  })

  it('취소하면 하던 일이 끝난 뒤에 서버의 업로드를 지운다', async () => {
    queue.add({ id: 1, tripId: 't', files: files('a') })
    queue.cancel(queue.getItems()[0].id)
    expect(queue.getItems()).toEqual([])
    expect(discard).not.toHaveBeenCalled()
    await flush()
    expect(discard.mock.calls).toEqual([[calls[0].job]])
  })

  it('합치는 중에는 멈추거나 취소할 수 없다', () => {
    queue.add({ id: 1, tripId: 't', files: files('a') })
    const { id } = queue.getItems()[0]
    calls[0].hooks.onProgress(1)
    calls[0].hooks.onStage('confirm')
    expect(queue.getItems()[0].bytes).toBe(1)
    queue.pause(id)
    queue.cancel(id)
    expect(states()).toEqual(['confirm'])
  })

  it('이 화면에서 올리고 있는 같은 파일은 하나만 보낸다', () => {
    queue.add({ id: 1, tripId: 't', files: files('a', 'a2') })
    calls[0].job.sha256 = 'same'
    expect(calls[0].hooks.claim('same')).toBe(true)
    calls[1].job.sha256 = 'same'
    expect(calls[1].hooks.claim('same')).toBe(false)
  })

  it('최근에 보낸 양으로 남은 시간을 계산한다', async () => {
    const file = files('a')[0]
    Object.defineProperty(file, 'size', { value: 1000 })
    queue.add({ id: 1, tripId: 't', files: [file] })
    const { onProgress } = calls[0].hooks
    onProgress(400)
    expect(queue.getItems()[0].secondsLeft).toBeUndefined()
    await vi.advanceTimersByTimeAsync(2000)
    onProgress(600)
    expect(queue.getItems()[0]).toMatchObject({ bytes: 600, secondsLeft: 4 })
  })
})
