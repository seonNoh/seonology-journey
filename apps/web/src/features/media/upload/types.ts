import type { Trip } from '@/api/types'

/** 첫 화면(`UploadProvider`)과 나중에 받는 `UploadManager`가 함께 쓰는 형식 */
export type UploadSource = 'camera' | 'picker'

/** 한 번에 고른 파일 묶음 */
export interface UploadBatch {
  id: number
  tripId: string
  files: File[]
}

export interface UploadManagerProps {
  /** 아직 맡지 않은 묶음 */
  batches: UploadBatch[]
  /** 묶음을 맡으면 부른다. 부른 묶음은 `batches`에서 빠진다 */
  onTaken: (batchId: number) => void
  trips: Trip[]
  /** 올릴 여행을 고르는 중이면 고른 뒤 열 입력 칸 */
  choosing: UploadSource | null
  /** 시트에 골라 둘 여행 */
  tripId: string
  onTripChange: (tripId: string) => void
  /** 파일 선택 창을 연다. 브라우저가 막지 않도록 누른 동작 안에서 바로 부른다 */
  onPick: (source: UploadSource) => void
  onCloseChooser: () => void
}
