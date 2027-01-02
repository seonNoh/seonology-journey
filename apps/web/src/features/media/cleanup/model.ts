import type { CleanupGroup, MediaItem } from '@/api/types'

/** 서버가 대표를 고르는 묶음. 나머지는 한 장씩 확인할 사진이다 */
export const isPaired = (g: CleanupGroup) => g.kind === 'burst' || g.kind === 'duplicate'

/** 즐겨찾기와 사용자가 고른 대표는 지울 수 없다 */
export const isLocked = (m: MediaItem) => m.is_favorite || !!m.primary_locked

/**
 * 휴지통으로 옮길 사진. 사용자가 고른 값(`picked`)이 없으면, 대표가 있는 묶음은 대표만 남기고
 * 흔들린 사진과 큰 동영상은 아무것도 고르지 않는다.
 */
export function trashOf(
  group: CleanupGroup,
  items: readonly MediaItem[],
  picked: ReadonlyMap<string, boolean>,
): MediaItem[] {
  return items.filter(
    (m) =>
      !isLocked(m) && (picked.get(m.id) ?? (isPaired(group) && !group.keep_ids.includes(m.id))),
  )
}

/** 줄어드는 용량. 원본이 서버에 없는 사진은 지워도 줄지 않으므로 서버의 `byte_size`처럼 뺀다 */
export const bytesOf = (items: readonly MediaItem[]) =>
  items.reduce((a, m) => a + ((m.original_state ?? 'stored') === 'stored' ? m.byte_size : 0), 0)

/** `1.2GB`, `340MB`, `12KB`. 저장 공간은 1000 단위로 적는다 */
export function formatBytes(bytes: number): string {
  const [value, unit] =
    bytes >= 1e9 ? [bytes / 1e9, 'GB'] : bytes >= 1e6 ? [bytes / 1e6, 'MB'] : [bytes / 1e3, 'KB']
  const digits = value < 10 && unit !== 'KB' ? 1 : 0
  return `${value.toFixed(digits)}${unit}`
}
