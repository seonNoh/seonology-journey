import { vi } from 'vitest'
import type { MediaUpload } from '@/api/types'

/** 시험용 저장소. `reply`가 조각마다 응답할 상태를 정하고, 'hold'이면 `finish`를 부를 때까지 기다린다 */
export class FakeXhr {
  static sent: FakeXhr[] = []
  static reply: (xhr: FakeXhr) => number | 'hold' = () => 200
  static etag: string | null = '"e"'

  upload: { onprogress?: (e: { loaded: number }) => void } = {}
  headers: Record<string, string> = {}
  onload?: () => void
  onerror?: () => void
  onloadend?: () => void
  status = 0
  url = ''
  body!: Blob
  aborted = false
  open(_method: string, url: string) {
    this.url = url
  }
  setRequestHeader(k: string, v: string) {
    this.headers[k] = v
  }
  getResponseHeader() {
    return FakeXhr.etag
  }
  abort() {
    this.aborted = true
    this.onloadend?.()
  }
  send(body: Blob) {
    this.body = body
    FakeXhr.sent.push(this)
    const status = FakeXhr.reply(this)
    if (status !== 'hold') queueMicrotask(() => this.finish(status))
  }
  finish(status = 200) {
    if (this.aborted) return
    this.status = status
    if (status === 0) this.onerror?.()
    else this.onload?.()
    this.onloadend?.()
  }
  /** 주소 끝의 조각 번호 */
  get part() {
    return Number(/part\/(\d+)/.exec(this.url)?.[1])
  }

  static install() {
    FakeXhr.sent = []
    FakeXhr.reply = () => 200
    FakeXhr.etag = '"e"'
    vi.stubGlobal('XMLHttpRequest', FakeXhr)
  }
}

export const targetOf = (url: string, headers: Record<string, string> = {}) => ({
  url,
  method: 'PUT' as const,
  headers,
  expires_at: '2027-01-02T00:00:00Z',
})

export const uploadOf = (patch: Partial<MediaUpload> = {}): MediaUpload => ({
  id: 'u1',
  media_id: 'm1',
  role: 'original',
  status: 'open',
  part_size: null,
  part_count: 1,
  uploaded_parts: [],
  target: targetOf('http://r2.test/whole', { 'Content-Type': 'image/png' }),
  existing_media_id: null,
  expires_at: '2027-01-05T00:00:00Z',
  ...patch,
})

/** 10바이트 조각 `count`개로 보내는 업로드 */
export const partsOf = (count: number, uploaded: number[] = []): MediaUpload =>
  uploadOf({
    part_size: 10,
    part_count: count,
    target: null,
    uploaded_parts: uploaded.map((number) => ({ number, etag: `"s${number}"`, byte_size: 10 })),
  })
