import { ApiError } from '@/api/client'

/** 다시 보내기 전에 기다리는 시간. 모두 실패하면 사용자가 「다시 올리기」를 누른다 */
export const RETRY_DELAYS = [1000, 2000, 4000, 8000, 16_000]
/** 큰 파일은 서버가 합치는 동안 완료 요청을 409로 거절한다 */
const BUSY_DELAY = 5000
const BUSY_LIMIT = 6 * 60_000

/** 중단하면 거부된다. 인터넷이 다시 연결되면 바로 끝난다 */
export function pause(ms: number, signal: AbortSignal): Promise<void> {
  return new Promise((resolve, reject) => {
    signal.throwIfAborted()
    const end = () => {
      clearTimeout(timer)
      window.removeEventListener('online', onDone)
      signal.removeEventListener('abort', onAbort)
    }
    const onDone = () => {
      end()
      resolve()
    }
    const onAbort = () => {
      end()
      reject(signal.reason)
    }
    const timer = setTimeout(onDone, ms)
    window.addEventListener('online', onDone)
    signal.addEventListener('abort', onAbort)
  })
}

const temporary = (e: ApiError) =>
  e.code === 'NETWORK' || e.status === 429 || (e.status >= 500 && e.status !== 501)

/** API 요청을 간격을 늘리며 다시 보낸다. `waitBusy`이면 앞선 요청이 끝날 때까지 409도 기다린다 */
export async function retrying<T>(
  request: () => Promise<T>,
  signal: AbortSignal,
  waitBusy = false,
): Promise<T> {
  const started = Date.now()
  for (let failures = 0; ; ) {
    try {
      return await request()
    } catch (e) {
      signal.throwIfAborted()
      if (!(e instanceof ApiError)) throw e
      if (waitBusy && e.status === 409 && Date.now() - started < BUSY_LIMIT)
        await pause(BUSY_DELAY, signal)
      else if (temporary(e) && failures < RETRY_DELAYS.length)
        await pause(RETRY_DELAYS[failures++], signal)
      else throw e
    }
  }
}
