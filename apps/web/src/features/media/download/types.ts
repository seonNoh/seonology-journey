/** 내려받을 사진. `title`은 zip 파일의 이름에 쓴다 */
export type DownloadSource =
  | { kind: 'trip'; tripId: string; title: string }
  | { kind: 'album'; albumId: string; title: string }
  | { kind: 'media'; mediaIds: string[]; title?: string }

export interface SaveProgress {
  files: number
  totalFiles: number
  bytes: number
  /** 고른 사진은 미리 크기를 알 수 없어 null이다 */
  totalBytes: number | null
  /** 원본이 서버에 없어 뺀 수 */
  skipped: number
}

export type SaveResult = Pick<SaveProgress, 'files' | 'bytes' | 'skipped'>

/** `remove`는 Chromium에만 있다 */
export type SaveFileHandle = FileSystemFileHandle & { remove?: () => Promise<void> }

/** TypeScript의 DOM 정의에 없는 Chromium의 저장 창 */
export type SaveFilePicker = (options: {
  suggestedName?: string
  types?: { description?: string; accept: Record<string, string[]> }[]
}) => Promise<SaveFileHandle>

/** 저장 창이 없는 브라우저(Firefox, Safari)에서는 undefined이다 */
export const saveFilePicker = (): SaveFilePicker | undefined =>
  (window as { showSaveFilePicker?: SaveFilePicker }).showSaveFilePicker
