import { vi } from 'vitest'
import { api } from '@/api/client'
import type { MediaItem } from '@/api/types'
import type { SaveFileHandle } from './types'

/** 내려받기 시험이 함께 쓰는 가짜 서버와 저장 파일 */

export const photo = (id: string, over: Partial<MediaItem> = {}): MediaItem =>
  ({
    id,
    media_type: 'photo',
    mime_type: 'image/jpeg',
    byte_size: id.length + 8,
    taken_at: '2026-12-31T15:04:05Z',
    taken_tz: 'Asia/Tokyo',
    created_at: '2027-01-02T00:00:00Z',
    original_name: 'IMG.jpg',
    original_state: 'stored',
    ...over,
  }) as MediaItem

/** 사진의 원본. 크기는 `byte_size`와 같다 */
export const contentOf = (id: string) => `content-${id}`

const reply = (data: unknown, status = 200) =>
  ({ data, error: data, response: new Response(null, { status }) }) as never

/** 목록은 두 장씩 나눠 주고, 상세는 `https://r2/{번호}`를 원본 주소로 준다 */
export function fakeServer(items: MediaItem[]) {
  const get = vi.spyOn(api, 'GET').mockImplementation(((path: string, init: never) => {
    const { params } = init as {
      params: { path?: { mediaId: string }; query?: { cursor?: string } }
    }
    if (path === '/api/v1/media') {
      const from = Number(params.query?.cursor ?? 0)
      const next = from + 2 < items.length ? String(from + 2) : null
      return Promise.resolve(reply({ items: items.slice(from, from + 2), nextCursor: next }))
    }
    const media = items.find((m) => m.id === params.path?.mediaId)
    if (!media) return Promise.resolve(reply({ error: { code: 'NOT_FOUND' } }, 404))
    return Promise.resolve(
      reply({
        media,
        original_state: media.original_state,
        original_name: media.original_name,
        original_url: media.original_state === 'stored' ? `https://r2/${media.id}` : null,
      }),
    )
  }) as never)
  const fetch = vi.fn(
    async (url: string, _init?: RequestInit) => new Response(contentOf(url.slice(11))),
  )
  vi.stubGlobal('fetch', fetch)
  return { get, fetch }
}

/** 저장 창이 돌려주는 파일. 닫아야 내용이 남는 Chromium의 동작을 따른다 */
export function fakeFile(before = '') {
  const chunks: Uint8Array[] = []
  const state = { saved: null as Uint8Array | null, size: before.length }
  const abort = vi.fn()
  const remove = vi.fn(async () => {})
  const createWritable = vi.fn(
    async () =>
      new WritableStream<Uint8Array>({
        write: (chunk) => void chunks.push(chunk.slice()),
        close: () => {
          state.saved = new Uint8Array(chunks.flatMap((c) => [...c]))
          state.size = state.saved.length
        },
        abort,
      }),
  )
  const handle = {
    createWritable,
    remove,
    getFile: async () => ({ size: state.size }),
  } as unknown as SaveFileHandle
  return { handle, state, abort, remove, createWritable }
}

/** 압축하지 않은 zip의 중앙 목록을 읽는다 */
export function unzip(zip: Uint8Array): Record<string, string> {
  const view = new DataView(zip.buffer, zip.byteOffset, zip.byteLength)
  const text = (from: number, length: number) =>
    new TextDecoder().decode(zip.slice(from, from + length))
  const end = zip.length - 22
  const files: Record<string, string> = {}
  let at = view.getUint32(end + 16, true)
  for (let i = view.getUint16(end + 10, true); i > 0; i--) {
    const nameLength = view.getUint16(at + 28, true)
    const local = view.getUint32(at + 42, true)
    const start = local + 30 + view.getUint16(local + 26, true) + view.getUint16(local + 28, true)
    files[text(at + 46, nameLength)] = text(start, view.getUint32(at + 20, true))
    at += 46 + nameLength + view.getUint16(at + 30, true) + view.getUint16(at + 32, true)
  }
  return files
}
