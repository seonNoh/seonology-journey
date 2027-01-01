import { useCallback } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useSearchParams } from 'react-router'
import { usePriceHistory } from '@/api/receipts'
import type { PriceHistory, PricePoint } from '@/api/types'
import { HIDDEN_AMOUNT, useHideAmounts } from '@/app/amounts'
import { Icon } from '@/components/Icon'
import { useMoneyText } from '@/components/TransactionRow'
import { Badge, Button, EmptyState, ErrorNotice, Skeleton } from '@/components/ui'
import { errorText } from '@/hooks/useErrorReporter'
import { formatDateDots, formatLongDate } from '@/lib/format'
import { formatLedgerMoney, parseMinorInput } from '@/lib/money'
import { SearchField } from './ListFilters'

/** 서버의 `24 JPY/100ml`을 `100ml당 24엔`으로 쓴다. 형식이 다르면 받은 글자를 그대로 쓴다 */
export function perUnitText(
  raw: string,
  locale: string,
  t: (key: string, values: Record<string, string>) => string,
): string {
  const [, number, currency, unit] = /^([\d.,]+) ([A-Z]{3})\/(\w+)$/.exec(raw) ?? []
  const minor = number ? parseMinorInput(number, currency) : null
  if (minor === null) return raw
  return t(unit === 'ea' ? 'bookSettings.prices.each' : 'bookSettings.prices.per', {
    unit,
    amount: formatLedgerMoney({ minor, currency }, locale),
  })
}

/** 품목별로 산 날과 가격(문서 04 「가격 이력」). 상대의 개인 영수증은 서버가 뺀다 */
export function PricesView() {
  const { t } = useTranslation()
  const [sp, setSp] = useSearchParams()
  const q = sp.get('q') ?? ''
  const onSearch = useCallback(
    (next: string | undefined) => setSp(next ? { q: next } : {}, { replace: true }),
    [setSp],
  )
  const query = usePriceHistory(q)
  const items = query.data?.pages.flatMap((p) => p.items) ?? []
  return (
    <>
      <SearchField
        value={q}
        onSearch={onSearch}
        label={t('bookSettings.prices.search')}
        testId="price-search"
      />
      {!q ? (
        <EmptyState
          title={t('bookSettings.prices.prompt')}
          body={t('bookSettings.prices.promptBody')}
        />
      ) : query.isLoading ? (
        <div className="flex flex-col gap-4" aria-busy>
          <Skeleton className="h-40" />
          <Skeleton className="h-40" />
        </div>
      ) : query.error ? (
        <ErrorNotice
          text={errorText(t, query.error)}
          onRetry={() => void query.refetch()}
          retryLabel={t('common.retry')}
        />
      ) : items.length === 0 ? (
        <EmptyState title={t('common.noResults')} />
      ) : (
        items.map((item, i) => <Item key={`${item.name}-${i}`} item={item} />)
      )}
      {query.hasNextPage ? (
        <Button
          block
          disabled={query.isFetchingNextPage}
          onClick={() => void query.fetchNextPage()}
        >
          {t('book.more')}
        </Button>
      ) : null}
    </>
  )
}

const samePoint = (a: PricePoint, b: PricePoint) =>
  a.receipt_id === b.receipt_id &&
  a.bought_on === b.bought_on &&
  a.unit_price.minor === b.unit_price.minor

function Item({ item }: { item: PriceHistory }) {
  const { t, i18n } = useTranslation()
  const money = useMoneyText()
  const hidden = useHideAmounts()
  const per = (p: PricePoint) =>
    !p.per_unit ? '-' : hidden ? HIDDEN_AMOUNT : perUnitText(p.per_unit, i18n.language, t)
  return (
    <section className="flex flex-col gap-2" data-testid="price-item">
      <h2 className="text-title">{item.name}</h2>
      {item.lowest ? (
        <p className="text-sub tabular-nums text-muted" data-testid="price-lowest">
          {t('bookSettings.prices.lowestOf', {
            amount: money(item.lowest.unit_price),
            date: formatLongDate(item.lowest.bought_on, i18n.language),
          })}
        </p>
      ) : null}
      <div className="overflow-x-auto">
        <table className="w-full border-collapse text-sub tabular-nums">
          <caption className="sr-only">
            {t('bookSettings.prices.tableOf', { name: item.name })}
          </caption>
          <thead>
            <tr className="border-b border-line text-text-sub">
              <th scope="col" className="py-2 text-left font-medium">
                {t('parts.date')}
              </th>
              <th scope="col" className="py-2 pl-3 text-left font-medium">
                {t('book.field.merchant')}
              </th>
              <th scope="col" className="py-2 pl-3 text-right font-medium">
                {t('bookSettings.prices.price')}
              </th>
              <th scope="col" className="py-2 pl-3 text-right font-medium">
                {t('bookSettings.prices.perUnit')}
              </th>
            </tr>
          </thead>
          <tbody>
            {item.points.map((p, i) => {
              const lowest = !!item.lowest && item.points.length > 1 && samePoint(p, item.lowest)
              return (
                <tr
                  key={`${p.receipt_id}-${i}`}
                  className={`border-b border-line ${lowest ? 'bg-brand-weak' : ''}`}
                  data-lowest={lowest}
                >
                  <th scope="row" className="py-1 text-left font-normal">
                    <Link
                      to={`/receipts/${p.receipt_id}`}
                      className="inline-flex min-h-12 items-center whitespace-nowrap text-brand-text"
                    >
                      {formatDateDots(p.bought_on)}
                    </Link>
                  </th>
                  <td className="py-1 pl-3">{p.merchant_name ?? '-'}</td>
                  <td className="py-1 pl-3 text-right">
                    {/* 좁은 화면에서는 표시를 금액 위에 둔다 */}
                    <span className="inline-flex flex-col items-end gap-1 whitespace-nowrap sm:flex-row sm:items-center sm:gap-2">
                      {lowest ? (
                        <Badge tone="primary">
                          <Icon name="check" size={16} className="mr-1" />
                          {t('bookSettings.prices.lowest')}
                        </Badge>
                      ) : null}
                      <span className={lowest ? 'font-semibold' : ''}>{money(p.unit_price)}</span>
                    </span>
                  </td>
                  <td className="whitespace-nowrap py-1 pl-3 text-right">{per(p)}</td>
                </tr>
              )
            })}
          </tbody>
        </table>
      </div>
    </section>
  )
}
