import type { MediaItem } from '@/api/types'
import { UploadError } from './errors'
import { checkFile } from './fileType'
import type { UploadBatch } from './types'
import { discardUpload, uploadFile, type UploadJob, type UploadStage } from './upload'

/** 동시에 올리는 파일 수. 조각은 파일마다 3개씩 보낸다 */
const FILES_AT_ONCE = 2
/** 끝난 파일을 목록에 남겨 두는 시간 */
const DONE_MS = 4000
/** 진행률을 다시 그리는 간격 */
const PROGRESS_MS = 200
/** 남은 시간은 최근에 보낸 양으로 계산한다. 너무 짧은 기록으로는 계산하지 않는다 */
const SPEED_WINDOW_MS = 10_000
const SPEED_MIN_MS = 1000

export type ItemState = 'queued' | UploadStage | 'paused' | 'done' | 'duplicate' | 'error'

export interface UploadItem {
  readonly id: number
  readonly name: string
  readonly size: number
  readonly tripId: string
  readonly state: ItemState
  /** 확인하거나 보낸 양 */
  readonly bytes: number
  /** 남은 시간(초). 아직 계산할 수 없으면 undefined */
  readonly secondsLeft?: number
  /** `error`의 원인 */
  readonly error?: unknown
  /** 다시 올려도 결과가 같으면 false */
  readonly retryable: boolean
}

export interface QueueHandlers {
  onDone: (media: MediaItem) => void
  /** 같은 사진이 이미 있다. 번호가 null이면 이 화면에서 올리고 있는 파일이다 */
  onDuplicate: (mediaId: string | null) => void
  /** 기다리거나 올리는 파일이 없다. `done`은 그동안 올린 파일 수 */
  onIdle: (done: number) => void
}

interface Entry {
  job: UploadJob | null
  controller?: AbortController
  /** 멈춘 뒤에도 하던 일이 끝날 때까지 남는다 */
  running?: Promise<void>
  samples: { at: number; bytes: number }[]
}

const FINISHED: readonly ItemState[] = ['done', 'duplicate', 'error']
const isActive = (state: ItemState) => state !== 'paused' && !FINISHED.includes(state)

/** 멈추거나 취소할 수 있는 단계. 서버가 조각을 합치기 시작하면 되돌릴 수 없다 */
export const canStop = (state: ItemState) => state !== 'confirm' && !FINISHED.includes(state)

/** 올리는 파일의 목록과 순서. 화면은 `subscribe`와 `getItems`로 읽는다 */
export class UploadQueue {
  handlers: QueueHandlers = {
    onDone: () => {},
    onDuplicate: () => {},
    onIdle: () => {},
  }

  private items: readonly UploadItem[] = []
  private readonly entries = new Map<number, Entry>()
  private readonly listeners = new Set<() => void>()
  private seq = 0
  private lastBatch = 0
  private done = 0
  private idle = true
  private drawing = 0

  readonly subscribe = (listener: () => void) => {
    this.listeners.add(listener)
    return () => void this.listeners.delete(listener)
  }
  readonly getItems = () => this.items

  /** 효과가 두 번 실행되어도 같은 묶음을 두 번 올리지 않는다 */
  add({ id, tripId, files }: UploadBatch): void {
    if (id <= this.lastBatch) return
    this.lastBatch = id
    const added = files.map((file) => this.prepare(file, tripId))
    this.set([...this.items, ...added])
    this.pump()
  }

  /** 보내던 조각을 중단한다. 저장소에 올라간 조각은 남는다 */
  pause(id: number): void {
    const item = this.find(id)
    if (!item || !canStop(item.state)) return
    this.update(id, { state: 'paused', secondsLeft: undefined })
    this.entries.get(id)?.controller?.abort()
    this.pump()
  }

  /** 멈추거나 실패한 파일을 이어서 올린다 */
  resume(id: number): void {
    const item = this.find(id)
    if (item?.state !== 'paused' && !(item?.state === 'error' && item.retryable)) return
    this.update(id, { state: 'queued', error: undefined })
    this.pump()
  }

  cancel(id: number): void {
    const item = this.find(id)
    const entry = this.entries.get(id)
    if (!item || !entry || !canStop(item.state)) return
    this.remove(id)
    entry.controller?.abort()
    // 시작하던 요청이 끝난 뒤에 지워야 서버에 남지 않는다
    void (entry.running ?? Promise.resolve()).then(() => entry.job && discardUpload(entry.job))
    this.pump()
  }

  retryFailed(): void {
    for (const { id, state } of this.items) if (state === 'error') this.resume(id)
  }

  /** 실패한 파일을 목록에서만 뺀다. 다시 고르면 이어서 올린다 */
  dismissFailed(): void {
    for (const { id, state } of this.items) if (state === 'error') this.remove(id)
  }

  private prepare(file: File, tripId: string): UploadItem {
    const id = ++this.seq
    const base = { id, name: file.name, size: file.size, tripId, bytes: 0 }
    try {
      this.entries.set(id, { job: { file, tripId, mime: checkFile(file) }, samples: [] })
      return { ...base, state: 'queued', retryable: true }
    } catch (error) {
      this.entries.set(id, { job: null, samples: [] })
      return { ...base, state: 'error', error, retryable: false }
    }
  }

  private find(id: number) {
    return this.items.find((i) => i.id === id)
  }

  private set(items: readonly UploadItem[]): void {
    this.items = items
    this.draw()
  }

  private update(id: number, patch: Partial<UploadItem>): void {
    this.set(this.items.map((i) => (i.id === id ? { ...i, ...patch } : i)))
  }

  private remove(id: number): void {
    this.entries.delete(id)
    this.set(this.items.filter((i) => i.id !== id))
  }

  private draw(): void {
    window.clearTimeout(this.drawing)
    this.drawing = 0
    this.listeners.forEach((l) => l())
  }

  /** 빈자리만큼 다음 파일을 시작한다. 멈춘 파일도 하던 일이 끝나야 자리를 내준다 */
  private pump(): void {
    let busy = [...this.entries.values()].filter((e) => e.running).length
    for (const item of this.items) {
      if (busy >= FILES_AT_ONCE) break
      const entry = this.entries.get(item.id)
      if (item.state !== 'queued' || !entry?.job || entry.running) continue
      busy++
      entry.running = this.run(item.id, entry, entry.job).finally(() => {
        entry.running = undefined
        this.pump()
      })
    }
    const idle = !this.items.some((i) => isActive(i.state))
    if (idle && !this.idle) {
      this.handlers.onIdle(this.done)
      this.done = 0
    }
    this.idle = idle
  }

  private async run(id: number, entry: Entry, job: UploadJob): Promise<void> {
    const controller = new AbortController()
    const { signal } = controller
    entry.controller = controller
    try {
      const outcome = await uploadFile(job, {
        signal,
        onStage: (state) => {
          if (signal.aborted) return
          entry.samples = []
          // 준비하는 동안에는 이미 보낸 양을 그대로 보인다
          const reset = state === 'hash' ? { bytes: 0 } : {}
          this.update(id, { state, secondsLeft: undefined, ...reset })
        },
        onProgress: (bytes) => {
          if (!signal.aborted) this.progress(id, entry, bytes)
        },
        claim: (sha256) => this.claim(id, job.tripId, sha256),
      })
      if (signal.aborted && !('media' in outcome)) return
      const duplicate = !('media' in outcome)
      this.update(id, { state: duplicate ? 'duplicate' : 'done', bytes: job.file.size })
      if (duplicate) this.handlers.onDuplicate(outcome.existingId)
      else {
        this.done++
        this.handlers.onDone(outcome.media)
      }
      window.setTimeout(() => this.remove(id), DONE_MS)
    } catch (error) {
      // 멈추거나 취소한 파일의 상태는 이미 바꾸었다
      if (signal.aborted) return
      const retryable = !(error instanceof UploadError && error.final)
      this.update(id, { state: 'error', error, retryable, secondsLeft: undefined })
    }
  }

  private claim(id: number, tripId: string, sha256: string): boolean {
    return !this.items.some(
      (i) =>
        i.id !== id &&
        i.tripId === tripId &&
        !FINISHED.includes(i.state) &&
        this.entries.get(i.id)?.job?.sha256 === sha256,
    )
  }

  private progress(id: number, entry: Entry, bytes: number): void {
    const item = this.find(id)
    if (!item) return
    const now = Date.now()
    const { samples } = entry
    // 조각을 다시 보내면 보낸 양이 줄어든다. 그때는 속도를 처음부터 잰다
    if (samples.length > 0 && bytes < samples[samples.length - 1].bytes) samples.length = 0
    samples.push({ at: now, bytes })
    while (now - samples[0].at > SPEED_WINDOW_MS) samples.shift()
    const elapsed = now - samples[0].at
    const sent = bytes - samples[0].bytes
    const secondsLeft =
      elapsed >= SPEED_MIN_MS && sent > 0
        ? Math.ceil((((item.size - bytes) / sent) * elapsed) / 1000)
        : item.secondsLeft
    this.items = this.items.map((i) => (i.id === id ? { ...i, bytes, secondsLeft } : i))
    // 전송 중에는 초당 수십 번 불리므로 모아서 그린다
    this.drawing ||= window.setTimeout(() => this.draw(), PROGRESS_MS)
  }
}
