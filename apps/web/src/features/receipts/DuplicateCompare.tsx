import { Link } from 'react-router'
import { useTranslation } from 'react-i18next'
import { useReceipt } from '@/api/receipts'
import type { Receipt } from '@/api/types'
import { Card } from '@/components/Card'
import { useMoneyText } from '@/components/TransactionRow'
import { Button, Skeleton } from '@/components/ui'
import { formatLongDate, formatTime } from '@/lib/format'
import { OriginalCrop } from './OriginalViewer'

/** 언어에 맞춘 가게 이름 */
export function merchantName(r: Receipt, language: string): string | null {
  return (language.startsWith('ja') ? null : r.merchant_ko) || r.merchant_name || null
}

/** 산 날짜와 시각. 시각이 인쇄되지 않았으면 날짜만 쓴다 */
export function issuedText(r: Receipt, language: string): string | null {
  if (!r.issued_on) return null
  const time = r.time_known && r.issued_tz ? formatTime(r.issued_at, r.issued_tz) : ''
  return [formatLongDate(r.issued_on, language), time].filter(Boolean).join(' ')
}

function Side({ receipt, title }: { receipt: Receipt; title: string }) {
  const { t, i18n } = useTranslation()
  const money = useMoneyText()
  return (
    <div className="flex min-w-0 flex-col gap-2">
      <p className="text-sub font-medium text-text-sub">{title}</p>
      <OriginalCrop page={receipt.images[0]} className="h-40" />
      <p className="break-words text-body font-semibold">
        {merchantName(receipt, i18n.language) ?? t('parts.noMerchant')}
      </p>
      <p className="text-sub text-muted">{issuedText(receipt, i18n.language)}</p>
      <p className="text-body font-semibold tabular-nums">
        {receipt.total_minor != null && receipt.currency
          ? money({ minor: receipt.total_minor, currency: receipt.currency })
          : '-'}
      </p>
    </div>
  )
}

/** 같은 영수증으로 보이는 두 장을 나란히 보인다 */
export function DuplicateCompare({
  receipt,
  busy,
  onSame,
}: {
  receipt: Receipt
  busy: boolean
  /** 같은 영수증이므로 이 영수증을 제외한다 */
  onSame: () => void
}) {
  const { t } = useTranslation()
  const old = useReceipt(receipt.duplicate_of ?? undefined)
  if (!receipt.duplicate_of || old.error) return null
  return (
    <Card as="section" aria-label={t('receipt.duplicate.title')} data-testid="duplicate-compare">
      <h2 className="text-title">{t('receipt.duplicate.title')}</h2>
      <p className="mb-4 text-sub text-muted">{t('receipt.duplicate.body')}</p>
      <div className="grid grid-cols-2 gap-4">
        <Side receipt={receipt} title={t('receipt.duplicate.this')} />
        {old.data ? (
          <Side receipt={old.data} title={t('receipt.duplicate.old')} />
        ) : (
          <Skeleton className="h-64" />
        )}
      </div>
      <div className="mt-4 flex flex-wrap items-center gap-2">
        {receipt.review_state === 'rejected' ? null : (
          <Button onClick={onSame} disabled={busy} data-testid="duplicate-same">
            {t('receipt.duplicate.same')}
          </Button>
        )}
        <Link
          to={`/receipts/${receipt.duplicate_of}`}
          className="motion-press inline-flex min-h-12 items-center rounded-button px-4 text-body font-semibold text-brand-text hover:bg-bg-weak"
        >
          {t('receipt.duplicate.openOld')}
        </Link>
      </div>
    </Card>
  )
}
