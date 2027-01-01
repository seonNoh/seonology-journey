import { useEffect, useRef } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import type { SyncClient, SyncOptions } from './syncClient'

/** 동기화 코드를 받지 못했을 때 다시 받는 간격 */
const MIN_RETRY_MS = 1_000
const MAX_RETRY_MS = 30_000

/**
 * 로그인한 동안 앱 전체에서 한 번만 부른다.
 * 연결하는 코드(`syncClient.ts`)는 첫 화면의 크기를 줄이기 위해 로그인한 뒤에 따로 받는다.
 */
export function useSync(enabled: boolean, options: Pick<SyncOptions, 'deviceId'> = {}): void {
  const qc = useQueryClient()
  const latest = useRef(options)
  useEffect(() => {
    latest.current = options
  })
  useEffect(() => {
    if (!enabled) return
    let stopped = false
    let client: SyncClient | undefined
    let timer: ReturnType<typeof setTimeout> | undefined
    let failures = 0
    const load = () =>
      void import('./syncClient').then(
        ({ createSyncClient }) => {
          // 받는 동안 로그아웃했으면 시작하지 않는다
          if (stopped) return
          client = createSyncClient(qc, {
            deviceId: () => latest.current.deviceId?.(),
            late: failures > 0,
          })
          client.start()
        },
        () => {
          if (!stopped)
            timer = setTimeout(load, Math.min(MIN_RETRY_MS * 2 ** failures++, MAX_RETRY_MS))
        },
      )
    load()
    return () => {
      stopped = true
      clearTimeout(timer)
      client?.stop()
    }
  }, [enabled, qc])
}
