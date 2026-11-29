import { api, PAGE_LIMIT, unwrap } from '@/api/client'
import type { VoucherDraft } from '@/api/types'

/** 설계서 6.4: 이미지·PDF를 올리면 카드 초안을 받는다(원본은 media_items에 voucher로 보관됨) */
export function parseVoucher(tripId: string, file: File): Promise<VoucherDraft> {
  return unwrap(
    api.POST('/api/v1/trips/{tripId}/vouchers:parse', {
      params: { path: { tripId } },
      body: { file: file as unknown as string },
      bodySerializer: () => {
        const fd = new FormData()
        fd.append('file', file)
        return fd
      },
    }),
  )
}

/** 카드를 저장한 뒤 바우처 원본을 그 카드에 연결한다. 버전이 필요하므로 목록에서 읽어 온다 */
export async function linkVoucher(tripId: string, mediaId: string, cardId: string): Promise<void> {
  const page = await unwrap(
    api.GET('/api/v1/media', {
      params: { query: { tripId, mediaType: 'voucher', limit: PAGE_LIMIT } },
    }),
  )
  const m = page.items.find((x) => x.id === mediaId)
  if (!m || m.card_id === cardId) return
  await unwrap(
    api.PATCH('/api/v1/media/{mediaId}', {
      params: { path: { mediaId } },
      body: { version: m.version, card_id: cardId },
    }),
  )
}
