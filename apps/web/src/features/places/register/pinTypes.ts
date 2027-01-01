import type { Coordinates } from '@/api/types'

export interface PinMapProps {
  /** 처음 보일 가운데 */
  start: Coordinates
  /** 값이 바뀌면 그곳으로 옮긴다(현재 위치) */
  target: Coordinates | null
  /** 사용자가 지도를 움직인 뒤의 가운데 */
  onMove: (at: Coordinates) => void
  ariaLabel: string
}
