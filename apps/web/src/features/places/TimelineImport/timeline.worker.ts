import { parseTimeline, type TimelineResult, type Zone } from './parse'

export interface TimelineRequest {
  file: Blob
  sub: string
  zones: Zone[]
}

/** 파일을 읽다가 생긴 오류의 문구에는 파일의 내용이 들어 있을 수 있어 밖으로 내보내지 않는다 */
self.onmessage = async ({ data }: MessageEvent<TimelineRequest>) => {
  let result: TimelineResult
  try {
    result = await parseTimeline(await data.file.text(), data)
  } catch {
    result = { ok: false, code: 'unreadable' }
  }
  self.postMessage(result)
}
