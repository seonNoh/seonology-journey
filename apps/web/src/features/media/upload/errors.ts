/** 올리기 실패. `reason`은 `uploadQueue.reason`의 문구 키이다 */
export type UploadFailure =
  | 'network'
  | 'storage'
  | 'type'
  | 'photoSize'
  | 'videoSize'
  | 'empty'
  | 'unreadable'

/** 같은 파일을 다시 보내도 결과가 같은 실패 */
const FINAL: readonly UploadFailure[] = ['type', 'photoSize', 'videoSize', 'empty']

export class UploadError extends Error {
  readonly reason: UploadFailure

  constructor(reason: UploadFailure) {
    super(reason)
    this.name = 'UploadError'
    this.reason = reason
  }

  get final(): boolean {
    return FINAL.includes(this.reason)
  }
}
