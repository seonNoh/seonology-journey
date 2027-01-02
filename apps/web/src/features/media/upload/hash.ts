import { UploadError } from './errors'
import type { HashMessage } from './hash.worker'

/** 화면이 멈추지 않도록 Worker에서 SHA-256을 계산한다. 중단하면 Worker를 끝낸다 */
export function hashFile(
  file: File,
  onProgress: (read: number) => void,
  signal: AbortSignal,
): Promise<string> {
  return new Promise((resolve, reject) => {
    signal.throwIfAborted()
    const worker = new Worker(new URL('./hash.worker.ts', import.meta.url), { type: 'module' })
    const end = () => {
      worker.terminate()
      signal.removeEventListener('abort', onAbort)
    }
    const fail = (e: unknown) => {
      end()
      reject(e)
    }
    const onAbort = () => fail(signal.reason)
    signal.addEventListener('abort', onAbort)
    worker.onerror = () => fail(new UploadError('unreadable'))
    worker.onmessage = ({ data }: MessageEvent<HashMessage>) => {
      if ('read' in data) return onProgress(data.read)
      if ('failed' in data) return fail(new UploadError('unreadable'))
      end()
      resolve(data.sha256)
    }
    worker.postMessage(file)
  })
}
