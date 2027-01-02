import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError, type ApiErrorCode } from '@/api/client'
import type { MediaDetail, MediaUploadCreateRequest } from '@/api/types'
import * as uploads from '@/api/uploads'
import * as poster from './poster'
import type { UploadRecord } from './records'
import { FakeXhr, partsOf, targetOf, uploadOf } from './testServer'
import { discardUpload, uploadFile, type UploadJob, type UploadStage } from './upload'

const stored = new Map<string, UploadRecord>()
let sha = 'sha'
vi.mock('./hash', () => ({ hashFile: async () => sha }))
vi.mock('./records', () => ({
  saveRecord: async (r: UploadRecord) => void stored.set(r.id, r),
  removeRecord: async (id: string) => void stored.delete(id),
  findRecord: async (f: UploadRecord) => [...stored.values()].find((r) => r.sha256 === f.sha256),
}))

const fail = (status: number, code: ApiErrorCode) => new ApiError(status, code, '')
const jobOf = (size = 30, mime = 'image/png'): UploadJob => ({
  file: new File(['x'.repeat(size)], 'a', { type: mime, lastModified: 1 }),
  mime,
  tripId: 't1',
})
const record: UploadRecord = {
  id: 'u1',
  media_id: 'm1',
  tripId: 't1',
  name: 'a',
  size: 30,
  lastModified: 1,
  sha256: 'sha',
  createdAt: Date.now(),
}
const stages: UploadStage[] = []
const run = (job: UploadJob, claim = true) =>
  uploadFile(job, {
    onStage: (s) => stages.push(s),
    onProgress: () => {},
    claim: () => claim,
    signal: new AbortController().signal,
  })

const create = vi.spyOn(uploads, 'createUpload')
const get = vi.spyOn(uploads, 'getUpload')
const sign = vi.spyOn(uploads, 'signParts')
const complete = vi.spyOn(uploads, 'completeUpload')
const abort = vi.spyOn(uploads, 'abortUpload')
const makePoster = vi.spyOn(poster, 'makePoster')
const bodies = () => create.mock.calls.map(([body]) => body)

beforeEach(() => {
  // 기다리는 시간을 실제로 기다리지 않고 바로 다음 시각으로 넘긴다
  vi.useFakeTimers().setTimerTickMode('nextTimerAsync')
  FakeXhr.install()
  stored.clear()
  stages.length = 0
  sha = 'sha'
  vi.clearAllMocks()
  create.mockImplementation(async (b) => uploadOf({ id: b.id, media_id: b.media_id, role: b.role }))
  get.mockRejectedValue(fail(404, 'NOT_FOUND'))
  sign.mockImplementation(async (_id, numbers) =>
    numbers.map((number) => ({ number, target: targetOf(`http://r2.test/part/${number}`) })),
  )
  complete.mockResolvedValue({ media: { id: 'm1' } } as MediaDetail)
  abort.mockResolvedValue(undefined as never)
  makePoster.mockResolvedValue({
    blob: new Blob(['p']),
    mime: 'image/webp',
    width: 16,
    height: 9,
  })
})
afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

describe('파일 하나 올리기', () => {
  it('시작하기 전에 기록을 남기고, 완료하면 지운다', async () => {
    create.mockImplementation(async (b) => {
      expect(stored.get(b.id)).toMatchObject({ media_id: b.media_id, sha256: 'sha', tripId: 't1' })
      return uploadOf()
    })
    expect(await run(jobOf())).toEqual({ media: { id: 'm1' } })
    expect(bodies()[0].id).toMatch(/^[0-9a-f]{8}-[0-9a-f]{4}-7/)
    expect(stages).toEqual(['hash', 'presign', 'put', 'confirm'])
    expect(stored.size).toBe(0)
  })

  it('같은 사진이 이미 있으면 보내지 않는다', async () => {
    create.mockResolvedValue(uploadOf({ status: 'done', existing_media_id: 'old', target: null }))
    expect(await run(jobOf())).toEqual({ existingId: 'old' })
    expect(await run(jobOf(), false)).toEqual({ existingId: null })
    expect(FakeXhr.sent).toHaveLength(0)
    expect(stored.size).toBe(0)
  })

  it('다시 계산한 SHA-256이 같으면 남은 조각만 보내고 모든 조각의 ETag로 완료한다', async () => {
    stored.set('u1', record)
    get.mockResolvedValue(partsOf(3, [1, 2]))
    await run(jobOf())
    expect(create).not.toHaveBeenCalled()
    expect(FakeXhr.sent.map((x) => x.part)).toEqual([3])
    expect(complete.mock.calls[0].slice(0, 2)).toEqual([
      'u1',
      [
        { number: 1, etag: '"s1"' },
        { number: 2, etag: '"s2"' },
        { number: 3, etag: '"e"' },
      ],
    ])
  })

  it('SHA-256이 다르면 새 번호로 시작하고 앞의 기록은 남긴다', async () => {
    stored.set('u1', record)
    sha = 'other'
    await run(jobOf())
    expect(get).not.toHaveBeenCalled()
    expect(bodies()[0].id).not.toBe('u1')
    expect([...stored.keys()]).toEqual(['u1'])
  })

  it('서버가 바꾼 사진 번호를 기록하고 포스터에도 쓴다', async () => {
    create.mockImplementation(async (b) =>
      uploadOf({ id: b.id, media_id: 'failed-one', role: b.role }),
    )
    await run(jobOf(30, 'video/mp4'))
    expect(bodies().map((b) => b.role)).toEqual(['original', 'poster'])
    expect(bodies()[1]).toMatchObject({ media_id: 'failed-one', width_px: 16, height_px: 9 })
    // 포스터를 먼저 보내고, 완료는 원본을 먼저 한다
    expect(FakeXhr.sent.map((x) => x.body.size)).toEqual([1, 30])
    expect(complete.mock.calls.map(([id]) => id)).toEqual(bodies().map((b) => b.id))
  })

  it.each([
    ['만들지 못하면', () => makePoster.mockRejectedValue(new poster.PosterError('x'))],
    [
      '서버가 거절하면',
      () =>
        create.mockImplementation(async (b: MediaUploadCreateRequest) => {
          if (b.role === 'poster') throw fail(409, 'CONFLICT')
          return uploadOf()
        }),
    ],
  ])('포스터를 %s 없이 올린다', async (_name, given) => {
    given()
    expect(await run(jobOf(30, 'video/mp4'))).toEqual({ media: { id: 'm1' } })
    expect(complete).toHaveBeenCalledTimes(1)
  })

  it('새로고침하기 전의 포스터는 취소하고 다시 보낸다', async () => {
    stored.set('u1', { ...record, posterId: 'p1' })
    get.mockResolvedValue(partsOf(3, [1]))
    await run(jobOf(30, 'video/mp4'))
    expect(abort.mock.calls).toEqual([['p1']])
    expect(bodies().map((b) => b.role)).toEqual(['poster'])
  })

  it('읽지 못한 ETag는 보내지 않는다', async () => {
    FakeXhr.etag = null
    create.mockResolvedValue(partsOf(3))
    await run(jobOf())
    expect(complete.mock.calls[0][1]).toBeUndefined()
  })

  it('쓸 수 없는 번호이면 새 번호로 한 번 더 시작한다', async () => {
    create.mockRejectedValueOnce(fail(409, 'CONFLICT'))
    await run(jobOf())
    expect(new Set(bodies().map((b) => b.id)).size).toBe(2)
    expect(new Set(bodies().map((b) => b.media_id)).size).toBe(2)
  })

  it('저장소에서 사라진 업로드는 같은 번호로 다시 연다', async () => {
    stored.set('u1', record)
    get.mockResolvedValue(partsOf(3, [1]))
    create.mockResolvedValue(partsOf(3))
    sign.mockRejectedValueOnce(fail(404, 'NOT_FOUND'))
    await run(jobOf())
    expect(bodies().map((b) => b.id)).toEqual(['u1'])
    expect(FakeXhr.sent.map((x) => x.part)).toEqual([1, 2, 3])
  })

  it('서버가 합치는 중이면 조각을 다시 보내지 않고 끝날 때까지 기다린다', async () => {
    stored.set('u1', record)
    get.mockResolvedValue({ ...partsOf(3), status: 'completing' })
    complete.mockRejectedValueOnce(fail(409, 'CONFLICT'))
    expect(await run(jobOf())).toEqual({ media: { id: 'm1' } })
    expect(FakeXhr.sent).toHaveLength(0)
    expect(complete).toHaveBeenCalledTimes(2)
  })

  it('내용이 형식과 달라 서버가 끝낸 업로드는 다시 보내지 않는다', async () => {
    complete.mockRejectedValue(fail(400, 'VALIDATION_FAILED'))
    get.mockResolvedValue(uploadOf({ status: 'aborted' }))
    await expect(run(jobOf())).rejects.toMatchObject({ reason: 'type', final: true })
    expect(create).toHaveBeenCalledTimes(1)
    expect(stored.size).toBe(0)
  })

  it('취소하면 기록과 서버의 업로드를 지우고, 시작하지 않은 파일은 요청하지 않는다', async () => {
    stored.set('u1', record)
    await discardUpload({ ...jobOf(), record: { ...record, posterId: 'p1' } })
    expect(abort.mock.calls).toEqual([['u1'], ['p1']])
    expect(stored.size).toBe(0)
    await discardUpload(jobOf())
    expect(abort).toHaveBeenCalledTimes(2)
  })
})
