import type { MediaUpload, UploadTarget } from '@/api/types'
import { getUpload, SIGN_BATCH, signParts } from '@/api/uploads'
import { UploadError } from './errors'
import { pause, RETRY_DELAYS, retrying } from './retry'

/** 파일 하나에서 동시에 보내는 조각 수 */
const PARTS_AT_ONCE = 3
/** 새로 서명한 주소까지 잇달아 403이면 주소의 기한 문제가 아니다 */
const MAX_FORBIDDEN = 3

/** 저장소에 보내던 업로드가 없다. 같은 번호로 다시 시작해야 한다 */
export class LostUploadError extends Error {}

/** `status`가 0이면 응답을 받지 못했다 */
class PutError extends Error {
  readonly status: number

  constructor(status: number) {
    super(`storage ${status}`)
    this.status = status
  }
}

/** `fetch`는 보낸 양을 알려 주지 않아 XHR을 쓴다. 주소가 인증을 대신하므로 토큰을 붙이지 않는다 */
function put(
  target: UploadTarget,
  body: Blob,
  onSent: (bytes: number) => void,
  signal: AbortSignal,
): Promise<string> {
  return new Promise((resolve, reject) => {
    signal.throwIfAborted()
    const xhr = new XMLHttpRequest()
    const onAbort = () => {
      xhr.abort()
      reject(signal.reason)
    }
    signal.addEventListener('abort', onAbort)
    xhr.onloadend = () => signal.removeEventListener('abort', onAbort)
    xhr.open(target.method, target.url)
    // 길이는 브라우저가 정하며, 코드로 넣으면 콘솔에 오류가 남는다
    for (const [k, v] of Object.entries(target.headers))
      if (k.toLowerCase() !== 'content-length') xhr.setRequestHeader(k, v)
    xhr.upload.onprogress = (e) => onSent(Math.min(e.loaded, body.size))
    xhr.onload = () =>
      xhr.status >= 200 && xhr.status < 300
        ? resolve(xhr.getResponseHeader('ETag') ?? '')
        : reject(new PutError(xhr.status))
    xhr.onerror = () => reject(new PutError(0))
    xhr.send(body)
  })
}

/** 성공할 때까지 다시 보낸다. 기한이 지난 주소는 `targetOf(지난 주소)`로 바꾼다 */
async function putRetrying(
  targetOf: (used?: UploadTarget) => Promise<UploadTarget>,
  body: Blob,
  onSent: (bytes: number) => void,
  signal: AbortSignal,
): Promise<string> {
  let target = await targetOf()
  let failures = 0
  let forbidden = 0
  for (;;) {
    try {
      return await put(target, body, onSent, signal)
    } catch (e) {
      signal.throwIfAborted()
      onSent(0)
      if (!(e instanceof PutError)) throw e
      if (e.status === 404) throw new LostUploadError()
      if (e.status === 403) {
        if (++forbidden > MAX_FORBIDDEN) throw new UploadError('storage')
      } else {
        if (e.status !== 0 && e.status !== 408 && e.status !== 429 && e.status < 500)
          throw new UploadError('storage')
        // 고른 뒤에 파일이 바뀌거나 지워져도 브라우저는 연결 오류로 알린다
        if (e.status === 0)
          await body
            .slice(0, 1)
            .arrayBuffer()
            .catch(() => {
              throw new UploadError('unreadable')
            })
        if (failures >= RETRY_DELAYS.length)
          throw new UploadError(e.status === 0 ? 'network' : 'storage')
        await pause(RETRY_DELAYS[failures++], signal)
      }
      // 저장소가 CORS 헤더 없이 403을 보내면 연결 오류로 보이므로 그때에도 주소를 다시 받는다
      if (e.status === 403 || e.status === 0) target = await targetOf(target)
    }
  }
}

/** 8MiB 이하 파일을 주소 하나로 보낸다 */
export async function putWhole(
  upload: MediaUpload,
  body: Blob,
  onSent: (bytes: number) => void,
  signal: AbortSignal,
): Promise<void> {
  const targetOf = async (used?: UploadTarget) => {
    const { target } = used ? await retrying(() => getUpload(upload.id, signal), signal) : upload
    if (!target) throw new LostUploadError()
    return target
  }
  await putRetrying(targetOf, body, onSent, signal)
}

/** 저장소에 없는 조각만 보내고 조각별 ETag를 돌려준다. 읽지 못한 ETag는 빈 글자이다 */
export async function putParts(
  upload: MediaUpload,
  file: Blob,
  onSent: (bytes: number) => void,
  outer: AbortSignal,
): Promise<Map<number, string>> {
  const size = upload.part_size!
  const etags = new Map(upload.uploaded_parts.map((p) => [p.number, p.etag]))
  const waiting = Array.from({ length: upload.part_count }, (_, i) => i + 1).filter(
    (n) => !etags.has(n),
  )
  const stop = new AbortController()
  const signal = AbortSignal.any([outer, stop.signal])

  let stored = upload.uploaded_parts.reduce((sum, p) => sum + p.byte_size, 0)
  /** 보내는 중인 조각이 보낸 양 */
  const sending = new Map<number, number>()
  const report = () => onSent([...sending.values()].reduce((sum, n) => sum + n, stored))
  report()

  let targets = new Map<number, UploadTarget>()
  let signing: Promise<void> | null = null
  /** 지금 필요한 조각부터 20개까지 서명받는다 */
  const sign = async (first: number) => {
    const numbers = new Set([first, ...sending.keys(), ...waiting])
    const unsigned = [...numbers].filter((n) => !targets.has(n)).slice(0, SIGN_BATCH)
    const parts = await retrying(() => signParts(upload.id, unsigned, signal), signal)
    for (const p of parts) targets.set(p.number, p.target)
  }
  const targetOf = async (n: number, used?: UploadTarget) => {
    // 함께 서명한 주소는 함께 만료된다. 다른 조각이 이미 새로 받았으면 그 주소를 쓴다
    if (used && targets.get(n) === used) targets = new Map()
    while (!targets.has(n)) {
      signing ??= sign(n).finally(() => (signing = null))
      await signing
    }
    return targets.get(n)!
  }

  const lane = async () => {
    for (let n = waiting.shift(); n !== undefined; n = waiting.shift()) {
      const number = n
      const body = file.slice((number - 1) * size, number * size)
      const onPart = (bytes: number) => {
        sending.set(number, bytes)
        report()
      }
      onPart(0)
      const etag = await putRetrying((used) => targetOf(number, used), body, onPart, signal)
      etags.set(number, etag)
      sending.delete(number)
      stored += body.size
      report()
    }
  }
  try {
    await Promise.all(Array.from({ length: PARTS_AT_ONCE }, lane))
  } catch (e) {
    // 조각 하나를 포기하면 나머지도 멈춘다
    stop.abort()
    throw e
  }
  return etags
}
