import { downloadZip } from 'client-zip'
import { api, ApiError, PAGE_LIMIT, unwrap } from '@/api/client'
import { fetchMediaDetail } from '@/api/media'
import type { MediaItem, OriginalState } from '@/api/types'
import { downloadName, uniqueNames } from './filename'
import type { DownloadSource, SaveFileHandle, SaveProgress, SaveResult } from './types'

/** 브라우저에서 zip을 만들어 디스크에 바로 쓴다. `client-zip`이 들어 있으므로 누른 뒤에 받는다 */

/** 파일을 받기 시작하기 전의 실패를 다시 시도하는 횟수. 받는 중에 끊긴 파일은 이미 zip에 쓰고 있어 되돌릴 수 없다 */
const ATTEMPTS = 3
const PROGRESS_MS = 150

const isAbsent = (state: OriginalState | undefined) => state === 'pending' || state === 'skipped'

const takenAt = (m: MediaItem) => Date.parse(m.taken_at ?? m.created_at)

interface Targets {
  ids: string[]
  skipped: number
  /** 고른 사진은 하나씩 조회하기 전에는 크기를 모른다 */
  totalBytes: number | null
}

/** 여행과 앨범의 사진을 촬영 시각 순서로 모은다. 예약 바우처는 서버 zip에도 넣지 않는다 */
async function collect(source: DownloadSource, signal: AbortSignal): Promise<Targets> {
  if (source.kind === 'media')
    return { ids: [...new Set(source.mediaIds)], skipped: 0, totalBytes: null }
  const filter = source.kind === 'trip' ? { tripId: source.tripId } : { albumId: source.albumId }
  const found = new Map<string, MediaItem>()
  let cursor: string | undefined
  do {
    const page = await unwrap(
      api.GET('/api/v1/media', {
        params: { query: { ...filter, cursor, limit: PAGE_LIMIT } },
        signal,
      }),
    )
    for (const m of page.items) if (m.media_type !== 'voucher') found.set(m.id, m)
    cursor = page.nextCursor ?? undefined
  } while (cursor)
  const stored = [...found.values()]
    .filter((m) => !isAbsent(m.original_state))
    .sort((a, b) => takenAt(a) - takenAt(b))
  return {
    ids: stored.map((m) => m.id),
    skipped: found.size - stored.length,
    totalBytes: stored.reduce((sum, m) => sum + m.byte_size, 0),
  }
}

const wait = (ms: number, signal: AbortSignal) =>
  new Promise<void>((resolve, reject) => {
    const stop = () => {
      clearTimeout(timer)
      reject(signal.reason)
    }
    const timer = setTimeout(() => {
      signal.removeEventListener('abort', stop)
      resolve()
    }, ms)
    signal.addEventListener('abort', stop, { once: true })
  })

/** 원본의 주소를 새로 받아 바로 연다. 원본이 없거나 그사이 지운 사진은 null이다 */
async function openOriginal(id: string, signal: AbortSignal) {
  for (let attempt = 1; ; attempt++) {
    try {
      const detail = await fetchMediaDetail(id, signal)
      if (isAbsent(detail.original_state) || detail.deleted_at) return null
      if (!detail.original_url) throw new Error('original_url이 없습니다')
      // 화면에서 <img>로 읽은 같은 주소가 캐시에 있으면 CORS 헤더가 없어 실패한다
      const response = await fetch(detail.original_url, { signal, cache: 'no-store' })
      if (!response.ok || !response.body) throw new Error(`원본 HTTP ${response.status}`)
      const original_name = detail.original_name ?? detail.media.original_name
      return { media: { ...detail.media, original_name }, body: response.body }
    } catch (e) {
      signal.throwIfAborted()
      if (e instanceof ApiError && e.status === 404) return null
      const rejected =
        e instanceof ApiError && e.status >= 400 && e.status < 500 && e.status !== 429
      if (rejected || attempt === ATTEMPTS) throw e
      await wait(1000 * attempt, signal)
    }
  }
}

/** 실패하거나 중단하면 쓰던 내용을 버린다. 저장 창이 만든 빈 파일도 지운다 */
async function discard(handle: SaveFileHandle, writable: FileSystemWritableFileStream | null) {
  try {
    await writable?.abort()
  } catch {
    /* 이미 닫히거나 실패한 쓰기이다 */
  }
  try {
    // 내용이 있으면 사용자가 덮어쓰려던 원래 파일이므로 그대로 둔다
    if ((await handle.getFile()).size === 0) await handle.remove?.()
  } catch {
    /* 지울 수 없는 브라우저에서는 빈 파일이 남는다 */
  }
}

/**
 * 원본을 하나씩 받으면서 zip으로 묶어 `handle`에 쓴다. 메모리에는 지금 보내는 조각만 있다.
 * 넣을 원본이 없으면 파일을 만들지 않고 `files`가 0이다. 중단하면 `signal.reason`을 던진다.
 */
export async function saveZip(
  handle: SaveFileHandle,
  source: DownloadSource,
  signal: AbortSignal,
  onProgress: (p: SaveProgress) => void,
): Promise<SaveResult> {
  let writable: FileSystemWritableFileStream | null = null
  try {
    writable = await handle.createWritable()
    const { ids, skipped, totalBytes } = await collect(source, signal)
    const now: SaveProgress = { files: 0, totalFiles: ids.length, bytes: 0, totalBytes, skipped }
    let reported = 0
    const report = (force: boolean) => {
      if (!force && Date.now() - reported < PROGRESS_MS) return
      reported = Date.now()
      onProgress({ ...now })
    }
    report(true)

    async function* read(body: ReadableStream<Uint8Array>, expected: number) {
      const reader = body.getReader()
      let size = 0
      try {
        for (;;) {
          const { done, value } = await reader.read()
          if (done) break
          size += value.byteLength
          now.bytes += value.byteLength
          report(false)
          yield value
        }
      } finally {
        reader.cancel().catch(() => {})
      }
      if (size !== expected) throw new Error(`원본의 크기가 다릅니다: ${size} / ${expected}`)
      now.files++
      report(true)
    }

    async function* entries() {
      const unique = uniqueNames()
      for (const id of ids) {
        const original = await openOriginal(id, signal)
        if (!original) {
          now.skipped++
          now.totalFiles--
          report(true)
          continue
        }
        const { media, body } = original
        yield {
          input: read(body, media.byte_size),
          name: unique(downloadName(media)),
          lastModified: new Date(media.taken_at ?? media.created_at),
          size: media.byte_size,
        }
      }
      // 빈 zip을 남기지 않는다
      if (now.files === 0) throw new NothingToSave()
    }

    try {
      await downloadZip(entries()).body!.pipeTo(writable, { signal, preventAbort: true })
    } catch (e) {
      signal.throwIfAborted()
      if (!(e instanceof NothingToSave)) throw e
      await discard(handle, writable)
    }
    return { files: now.files, bytes: now.bytes, skipped: now.skipped }
  } catch (e) {
    await discard(handle, writable)
    throw e
  }
}

class NothingToSave extends Error {}
