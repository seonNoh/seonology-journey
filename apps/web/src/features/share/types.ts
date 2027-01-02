/** 공유할 여행이나 앨범. `title`은 링크 제목의 처음 값이다 */
export type ShareTarget =
  | { kind: 'trip'; tripId: string; title: string }
  | { kind: 'album'; albumId: string; title: string }

export interface ShareSheetProps {
  open: boolean
  onClose: () => void
  target: ShareTarget
}
