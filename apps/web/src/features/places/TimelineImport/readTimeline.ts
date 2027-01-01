import type { TimelineResult } from './parse'
import type { TimelineRequest } from './timeline.worker'

/** 파일을 Worker에서 읽는다. 결과를 받으면 Worker를 끝내 파일의 내용을 메모리에서 지운다 */
export function readTimeline(
  request: TimelineRequest,
  signal?: AbortSignal,
): Promise<TimelineResult> {
  return new Promise((resolve) => {
    const worker = new Worker(new URL('./timeline.worker.ts', import.meta.url), { type: 'module' })
    const finish = (result: TimelineResult) => {
      worker.terminate()
      resolve(result)
    }
    worker.onmessage = (e: MessageEvent<TimelineResult>) => finish(e.data)
    worker.onerror = (e) => {
      // 브라우저가 오류 문구를 콘솔에 남기지 않게 한다
      e.preventDefault()
      finish({ ok: false, code: 'unreadable' })
    }
    signal?.addEventListener('abort', () => finish({ ok: false, code: 'unreadable' }))
    worker.postMessage(request)
  })
}
