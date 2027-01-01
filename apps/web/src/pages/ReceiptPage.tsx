import { useCallback, useState } from 'react'
import { useLocation, useNavigate, useParams } from 'react-router'
import { useTranslation } from 'react-i18next'
import { ApiError } from '@/api/client'
import { useReceipt } from '@/api/receipts'
import { HeaderPortal } from '@/components/HeaderSlots'
import { Icon } from '@/components/Icon'
import { TwoPane } from '@/components/TwoPane'
import { Button, ErrorNotice, Skeleton } from '@/components/ui'
import { OriginalViewer, type LineFocus } from '@/features/receipts/OriginalViewer'
import { ReceiptDrop } from '@/features/receipts/ReceiptDrop'
import { ReceiptEditor } from '@/features/receipts/ReceiptEditor'
import { UploadList } from '@/features/receipts/UploadList'

/** 원본 칸의 높이. 화면을 내려도 원본은 제자리에 있다 */
const PANE =
  'h-[calc(100dvh-var(--bar-h)-var(--safe-top)-var(--float-bottom)-64px)] sm:sticky sm:top-[calc(var(--bar-h)+var(--safe-top))] sm:h-[calc(100dvh-var(--bar-h)-var(--safe-top))]'

function Receipt({ id }: { id: string }) {
  const { t } = useTranslation()
  const nav = useNavigate()
  const { state } = useLocation()
  const { data, error, refetch } = useReceipt(id)
  const [side, setSide] = useState<'left' | 'right'>('left')
  const [focus, setFocus] = useState<LineFocus | null>(null)
  const onFocusLine = useCallback((f: LineFocus) => setFocus(f), [])

  if (error && !data)
    return error instanceof ApiError && error.status === 404 ? (
      <div className="flex flex-col items-start gap-4 py-12">
        <h1 className="text-title-lg">{t('receipt.notFound')}</h1>
        <Button variant="outline" onClick={() => nav('/review', { replace: true })}>
          {t('receipt.goReview')}
        </Button>
      </div>
    ) : (
      <div className="py-12">
        <ErrorNotice
          text={t('common.error')}
          onRetry={() => refetch()}
          retryLabel={t('common.retry')}
        />
      </div>
    )
  if (!data)
    return (
      <div className="flex flex-col gap-6 py-6" aria-busy>
        <Skeleton className="h-9 w-40" />
        <Skeleton className="h-40" />
        <Skeleton className="h-40" />
      </div>
    )

  const fromReview = (state as { from?: string } | null)?.from === 'review'
  return (
    <>
      <div className="flex justify-end pt-2 sm:hidden">
        <Button
          variant="ghost"
          onClick={() => setSide((s) => (s === 'left' ? 'right' : 'left'))}
          data-testid="receipt-side"
        >
          <Icon name={side === 'left' ? 'image' : 'list-checks'} size={20} />
          {t(side === 'left' ? 'receipt.original.show' : 'receipt.original.hide')}
        </Button>
      </div>
      <TwoPane
        narrow={side}
        left={
          <div className="py-4 sm:pr-6 sm:pt-6">
            <ReceiptEditor
              receipt={data}
              onFocusLine={onFocusLine}
              onDone={fromReview ? () => void nav('/review') : undefined}
            />
          </div>
        }
        right={
          <OriginalViewer pages={data.images} focus={focus} onExpired={refetch} className={PANE} />
        }
      />
    </>
  )
}

/** 영수증 확인: 왼쪽에 읽은 내용, 오른쪽에 원본. 파일을 끌어 놓으면 새 영수증도 등록한다 */
export function ReceiptPage() {
  const { t } = useTranslation()
  const { receiptId = '' } = useParams()
  return (
    <ReceiptDrop>
      {(openPicker) => (
        <div data-testid="receipt-page" className="mx-auto max-w-page px-4 lg:px-8">
          <HeaderPortal slot="title">{t('receipt.pageTitle')}</HeaderPortal>
          <div className="empty:hidden [&>*]:mt-4">
            <UploadList onReupload={openPicker} />
          </div>
          <Receipt key={receiptId} id={receiptId} />
        </div>
      )}
    </ReceiptDrop>
  )
}
