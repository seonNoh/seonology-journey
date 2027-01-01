import type { VisitedArea } from '@/api/types'

/** 일본 경계 파일의 번호. 지역 코드의 앞 두 자리와 같다 */
export const PREFECTURES = Array.from({ length: 47 }, (_, i) => String(i + 1).padStart(2, '0'))
export const ALL = 'all'

export type Level = 1 | 2 | 3
/** 방문 횟수의 단계: 1회, 2~4회, 5회 이상 */
export const levelOf = (visits: number): Level => (visits >= 5 ? 3 : visits >= 2 ? 2 : 1)
/** `brand`의 불투명도 */
export const LEVEL_OPACITY: Record<Level, number> = { 1: 0.25, 2: 0.55, 3: 1 }

/** 방문이 있는 도도부현을 횟수가 많은 순서로 돌려준다. 횟수가 같으면 번호가 작은 쪽이 먼저이다 */
export function visitsByPrefecture(
  areas: readonly Pick<VisitedArea, 'code' | 'visit_count'>[],
): Map<string, number> {
  const sums = new Map<string, number>()
  for (const a of areas) {
    const pref = a.code.slice(0, 2)
    sums.set(pref, (sums.get(pref) ?? 0) + a.visit_count)
  }
  return new Map([...sums].sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0])))
}

/** 전국을 받는 순서: 방문한 도도부현, 나머지 */
export const nationwideOrder = (visited: readonly string[]): string[] => [
  ...visited,
  ...PREFECTURES.filter((p) => !visited.includes(p)),
]
