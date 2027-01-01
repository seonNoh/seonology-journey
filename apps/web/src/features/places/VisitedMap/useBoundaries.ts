import { useEffect, useState } from 'react'
import { useQueries, useQueryClient, type UseQueryResult } from '@tanstack/react-query'
import { toRegions, type Region, type Topology } from './topo'

const boundary = (file: string) => ({
  queryKey: ['area-boundaries', file] as const,
  queryFn: async (): Promise<Region[]> => {
    const res = await fetch(`/areas/${file}.topojson`)
    if (!res.ok) throw new Error(`/areas/${file}.topojson ${res.status}`)
    return toRegions((await res.json()) as Topology)
  },
  staleTime: Infinity,
  structuralSharing: false,
})

const combine = (results: UseQueryResult<Region[]>[]) => ({
  layers: results.map((r) => r.data),
  loaded: results.filter((r) => r.data).length,
  failed: results.filter((r) => r.isError).length,
})

/**
 * 경계 파일을 적힌 순서대로 하나씩 받는다. 받은 파일은 다시 받지 않는다.
 * 구독(useQueries)은 꺼 두고 직접 받으므로 동기화가 모든 조회를 다시 읽게 해도 경계 파일은 그대로 둔다.
 */
export function useBoundaries(files: readonly string[]) {
  const qc = useQueryClient()
  const [attempt, setAttempt] = useState(0)
  const key = files.join()

  useEffect(() => {
    let stopped = false
    const run = async () => {
      for (const file of key ? key.split(',') : []) {
        if (stopped) return
        // 한 파일이 실패해도 나머지는 받는다. 실패는 조회 상태에 남는다
        await qc.fetchQuery({ ...boundary(file), retry: 2 }).catch(() => {})
      }
    }
    void run()
    return () => {
      stopped = true
    }
  }, [qc, key, attempt])

  const state = useQueries({
    queries: files.map((file) => ({ ...boundary(file), enabled: false })),
    combine,
  })
  return { ...state, retry: () => setAttempt((n) => n + 1) }
}
