import { useSearchParams } from 'react-router'
import { useTranslation } from 'react-i18next'
import { HeaderPortal } from '@/components/HeaderSlots'
import { ReceiptDrop } from '@/features/receipts/ReceiptDrop'
import { UploadList } from '@/features/receipts/UploadList'
import { ReviewInbox } from '@/features/review/ReviewInbox'

/** 확인함. 기록 버튼으로 영수증을 찍으면 `?scan=<스캔 ID>`로 연다 */
export function ReviewPage() {
  const { t } = useTranslation()
  const [sp, setSp] = useSearchParams()
  const closeScan = () =>
    setSp(
      (cur) => {
        cur.delete('scan')
        return cur
      },
      { replace: true },
    )
  return (
    <ReceiptDrop>
      {(openPicker) => (
        <div
          data-testid="review-page"
          className="mx-auto flex max-w-page flex-col gap-6 px-4 pt-6 lg:px-8"
        >
          <HeaderPortal slot="title">{t('review.title')}</HeaderPortal>
          <UploadList
            scanId={sp.get('scan') ?? undefined}
            onCloseScan={closeScan}
            onReupload={openPicker}
          />
          <ReviewInbox onPick={openPicker} />
        </div>
      )}
    </ReceiptDrop>
  )
}
