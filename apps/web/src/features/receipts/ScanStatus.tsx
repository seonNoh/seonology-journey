import { useEffect, type ReactNode } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { Link } from 'react-router'
import { useTranslation } from 'react-i18next'
import { qk, qkAll } from '@/api/keys'
import { useReceipt, useReceiptScan, useReceiptScanMutations } from '@/api/receipts'
import { Card } from '@/components/Card'
import { Icon, type IconName } from '@/components/Icon'
import { useMoneyText } from '@/components/TransactionRow'
import { Button, ErrorNotice } from '@/components/ui'
import { errorText, useErrorReporter } from '@/hooks/useErrorReporter'

/** 서버가 `receipt_scans.failure_code`에 적는 값 */
const FAILURES = [
  'MODEL_UNAVAILABLE',
  'IMAGE_UNREADABLE',
  'FILE_MISSING',
  'RESPONSE_TRUNCATED',
  'RESPONSE_REFUSED',
  'RESPONSE_FORMAT',
  'NOT_RECEIPT',
  'BOOKING_FAILED',
] as const

/** 인식 실패의 이유. 모르는 코드는 공통 문구로 알리고 코드를 그대로 보이지 않는다 */
export function useFailureText() {
  const { t } = useTranslation()
  return (code: string | null | undefined) =>
    t(`receipt.failure.${FAILURES.find((f) => f === code) ?? 'OTHER'}`)
}

export const actionLink =
  'motion-press inline-flex min-h-12 items-center justify-center gap-2 rounded-button bg-bg-weak px-4 text-body font-semibold text-text hover:bg-bg-soft'

/** 등록한 영수증 한 건의 상태 줄 */
export function StatusCard({
  icon,
  title,
  body,
  children,
  onClose,
}: {
  icon: IconName
  title: string
  body?: string
  children?: ReactNode
  onClose?: () => void
}) {
  const { t } = useTranslation()
  return (
    <Card as="li" data-testid="receipt-status" className="flex flex-col gap-3">
      <div className="flex items-start gap-3">
        <span className="flex h-10 w-10 shrink-0 items-center justify-center rounded-input bg-bg-weak">
          <Icon name={icon} size={20} />
        </span>
        <div className="min-w-0 flex-1" role="status">
          <p className="text-body font-semibold">{title}</p>
          {body ? <p className="break-words text-sub text-muted">{body}</p> : null}
        </div>
        {onClose ? (
          <button
            type="button"
            onClick={onClose}
            aria-label={t('receipt.status.close')}
            className="motion-press -mr-2 -mt-2 flex h-12 w-12 shrink-0 items-center justify-center rounded-pill hover:bg-bg-weak"
          >
            <Icon name="x" size={20} />
          </button>
        ) : null}
      </div>
      {children}
    </Card>
  )
}

function ReadReceipt({ id }: { id: string }) {
  const { t } = useTranslation()
  const money = useMoneyText()
  const { data } = useReceipt(id)
  const amount =
    data?.total_minor != null && data.currency
      ? money({ minor: data.total_minor, currency: data.currency })
      : null
  return (
    <Link to={`/receipts/${id}`} className={actionLink} data-testid="receipt-open">
      <span className="min-w-0 truncate">
        {[data?.merchant_name ?? t('receipt.open'), amount].filter(Boolean).join(' · ')}
      </span>
      <Icon name="chevron-right" size={20} />
    </Link>
  )
}

/** 인식 상태. 올린 파일의 이름은 이 브라우저에서 올린 때에만 안다 */
export function ScanStatus({
  scanId,
  names = [],
  onClose,
  onReupload,
}: {
  scanId: string
  names?: readonly string[]
  onClose?: () => void
  onReupload?: () => void
}) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const scan = useReceiptScan(scanId)
  const { retry } = useReceiptScanMutations()
  const report = useErrorReporter()
  const failure = useFailureText()
  const state = scan.data?.state

  // 신호를 놓쳐도 끝난 결과가 확인함에 바로 나오게 한다
  useEffect(() => {
    if (state !== 'done' && state !== 'failed') return
    for (const queryKey of [qk.receipts, qkAll.review, qkAll.ledgerSummary])
      void qc.invalidateQueries({ queryKey })
  }, [state, qc])

  if (scan.error)
    return (
      <li>
        <ErrorNotice
          text={errorText(t, scan.error)}
          onRetry={() => scan.refetch()}
          retryLabel={t('common.retry')}
        />
      </li>
    )
  const file = names.join(', ')
  if (!scan.data) return <StatusCard icon="clock" title={t('common.loading')} body={file} />

  if (scan.data.state === 'failed')
    return (
      <StatusCard
        icon="triangle-alert"
        title={t('receipt.scan.failed')}
        body={[file, failure(scan.data.failure_code)].filter(Boolean).join(' · ')}
        onClose={onClose}
      >
        <div className="flex flex-wrap gap-2">
          <Button
            variant="primary"
            disabled={retry.isPending}
            data-testid="scan-retry"
            onClick={() => retry.mutate(scanId, { onError: (e) => report(e, 'receipt') })}
          >
            <Icon name="refresh-cw" size={20} />
            {t('receipt.retry')}
          </Button>
          {onReupload ? <Button onClick={onReupload}>{t('receipt.reupload')}</Button> : null}
          <Link to="/ledger/new" className={actionLink} data-testid="scan-manual">
            {t('receipt.manual')}
          </Link>
        </div>
      </StatusCard>
    )

  if (scan.data.state === 'done') {
    const { receipt_ids: ids, doc_type } = scan.data
    const text =
      ids.length > 0
        ? t('receipt.scan.done', { count: ids.length })
        : doc_type === 'booking'
          ? t('receipt.scan.booking')
          : t('receipt.scan.nothing')
    return (
      <StatusCard
        icon={ids.length > 0 ? 'circle-check' : 'info'}
        title={text}
        body={file}
        onClose={onClose}
      >
        {ids.length > 0 ? (
          <div className="flex flex-wrap gap-2">
            {ids.map((id) => (
              <ReadReceipt key={id} id={id} />
            ))}
          </div>
        ) : null}
      </StatusCard>
    )
  }
  return <StatusCard icon="clock" title={t(`receipt.scan.${scan.data.state}`)} body={file} />
}
