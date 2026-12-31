import { useTranslation } from 'react-i18next'
import type { MediaItem } from '@/api/types'
import { Icon } from '@/components/Icon'
import { formatDateTime } from '@/lib/format'

/** 카드에 붙은 바우처 원본 */
export function VoucherList({ vouchers, tz }: { vouchers: MediaItem[]; tz: string }) {
  const { t } = useTranslation()
  if (vouchers.length === 0) return null
  return (
    <ul className="flex flex-col gap-1" data-testid="voucher-list">
      {vouchers.map((v) => (
        <li key={v.id}>
          <a
            href={v.original_url ?? v.thumb_lg_url}
            target="_blank"
            rel="noreferrer"
            className="motion-press flex min-h-12 items-center gap-2 rounded-input border border-line px-3 text-sub text-brand-text hover:bg-bg-weak"
          >
            <Icon name="file-text" size={20} />
            <span className="flex-1">{t('voucher.original')}</span>
            <span className="text-caption tabular-nums text-muted">
              {formatDateTime(v.created_at, tz)}
            </span>
            <Icon name="external-link" size={16} />
          </a>
        </li>
      ))}
    </ul>
  )
}
