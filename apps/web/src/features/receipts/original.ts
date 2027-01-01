import type { ReceiptPageImage } from '@/api/types'

/** 응답 정의에는 형식이 없다. 서버가 `mime_type`을 더하면 그 값을 먼저 쓴다 */
export type OriginalPage = Pick<ReceiptPageImage, 'page' | 'url'> & { mime_type?: string | null }

/** PDF인지. 형식을 모르면 주소의 확장자로 정하고, 그것도 없으면 사진으로 본다 */
export function isPdfPage(page: OriginalPage): boolean {
  if (page.mime_type) return page.mime_type === 'application/pdf'
  try {
    return new URL(page.url, window.location.origin).pathname.toLowerCase().endsWith('.pdf')
  } catch {
    return false
  }
}

/** 원본에서 품목 줄이 있을 위치(0~1). 인식 결과에 좌표가 없어 줄 번호의 비율로 어림한다 */
export function lineRatio(line: number, count: number): number {
  return count > 0 ? Math.min(1, Math.max(0, line / count)) : 0
}

/** 그 위치가 보이는 칸의 가운데에 오는 스크롤 값. 처음과 끝을 넘지 않는다 */
export function scrollTopFor(ratio: number, contentHeight: number, viewHeight: number): number {
  const max = Math.max(0, contentHeight - viewHeight)
  return Math.min(max, Math.max(0, Math.round(ratio * contentHeight - viewHeight / 2)))
}
