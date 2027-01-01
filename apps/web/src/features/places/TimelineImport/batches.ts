import { VISIT_BATCH } from '@/api/places'
import type { VisitBatchResult, VisitCreateRequest } from '@/api/types'
import { uuid7 } from '@/api/uuid7'
import type { TimelineVisit } from './parse'

/** 한 번에 보낼 묶음. 다시 보내도 같은 요청이 되도록 방문 번호와 키를 처음에 정한다 */
export interface ImportBatch {
  key: string
  visits: VisitCreateRequest[]
}

/** 정의에 있는 값만 골라 적는다. 연도처럼 화면에서만 쓰는 값은 보내지 않는다 */
const toRequest = (v: TimelineVisit): VisitCreateRequest => ({
  id: uuid7(),
  source: 'timeline',
  state: 'confirmed',
  arrived_at: v.arrived_at,
  left_at: v.left_at,
  timezone: v.timezone,
  geom: v.geom,
  google_place_id: v.google_place_id,
  confidence: v.confidence,
  dedup_key: v.dedup_key,
})

export function planBatches(
  visits: readonly TimelineVisit[],
  years: ReadonlySet<number>,
): ImportBatch[] {
  const picked = visits.filter((v) => years.has(v.year))
  return Array.from({ length: Math.ceil(picked.length / VISIT_BATCH) }, (_, i) => ({
    key: uuid7(),
    visits: picked.slice(i * VISIT_BATCH, (i + 1) * VISIT_BATCH).map(toRequest),
  }))
}

export interface ImportProgress extends VisitBatchResult {
  /** 보낸 묶음의 수 */
  done: number
}
export const NO_PROGRESS: ImportProgress = {
  done: 0,
  created: 0,
  duplicates: 0,
  skipped_private: 0,
}

/** `from.done`번째 묶음부터 차례로 보낸다. 실패하면 그때까지의 결과와 오류를 돌려주어 이어서 보낼 수 있게 한다 */
export async function sendBatches(
  batches: readonly ImportBatch[],
  from: ImportProgress,
  send: (visits: VisitCreateRequest[], key: string) => Promise<VisitBatchResult>,
  onProgress: (p: ImportProgress) => void,
  stopped: () => boolean = () => false,
): Promise<{ progress: ImportProgress; error?: unknown }> {
  let progress = from
  while (progress.done < batches.length && !stopped()) {
    const batch = batches[progress.done]
    try {
      const r = await send(batch.visits, batch.key)
      progress = {
        done: progress.done + 1,
        created: progress.created + r.created,
        duplicates: progress.duplicates + r.duplicates,
        skipped_private: progress.skipped_private + r.skipped_private,
      }
      onProgress(progress)
    } catch (error) {
      return { progress, error }
    }
  }
  return { progress }
}

/** 최근 연도부터 */
export function countByYear(visits: readonly TimelineVisit[]): { year: number; count: number }[] {
  const counts = new Map<number, number>()
  for (const v of visits) counts.set(v.year, (counts.get(v.year) ?? 0) + 1)
  return [...counts].map(([year, count]) => ({ year, count })).sort((a, b) => b.year - a.year)
}
