import { useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useTrips } from '@/api/trips'
import { Chip } from '@/components/Chip'
import { Input } from '@/components/ui'
import { formatLongDate, formatPeriod } from '@/lib/format'
import { CategorySelect, TripSelect } from './fields'
import { Stepper } from './LedgerFrame'
import { VIEWS } from './model'
import type { LedgerNames } from './names'
import { LIST_TYPES, type LedgerParams } from './useLedgerParams'

const SEARCH_DELAY_MS = 300

/** 치는 동안에는 요청하지 않고, 멈추면 주소에 넣는다 */
export function SearchField({
  value,
  onSearch,
  label,
  testId,
}: {
  value: string
  onSearch: (q: string | undefined) => void
  label: string
  testId: string
}) {
  const [text, setText] = useState(value)
  const [seen, setSeen] = useState(value)
  // 뒤로 가기처럼 밖에서 바뀐 때에만 입력을 바꾼다
  if (seen !== value) {
    setSeen(value)
    if (value !== text.trim()) setText(value)
  }
  useEffect(() => {
    const next = text.trim()
    if (next === value) return
    const timer = window.setTimeout(() => onSearch(next || undefined), SEARCH_DELAY_MS)
    return () => window.clearTimeout(timer)
  }, [text, value, onSearch])
  return (
    <Input
      type="search"
      aria-label={label}
      placeholder={label}
      value={text}
      onChange={(e) => setText(e.target.value)}
      data-testid={testId}
    />
  )
}

export function periodText(p: LedgerParams, locale: string): string {
  const [year, month] = p.month.split('-')
  const ja = locale.startsWith('ja')
  if (p.view === 'day') return formatLongDate(p.on, locale)
  if (p.view === 'week') return formatPeriod(p.period.from, p.period.to)
  if (p.view === 'year') return ja ? `${year}年` : `${year}년`
  return ja ? `${year}年${Number(month)}月` : `${year}년 ${Number(month)}월`
}

/** 기간 전환, 검색, 종류, 낸 사람, 분류, 여행 */
export function ListFilters({ params: p, names }: { params: LedgerParams; names: LedgerNames }) {
  const { t, i18n } = useTranslation()
  const trips = useTrips()
  const { set } = p
  const onSearch = useCallback((q: string | undefined) => set({ q }), [set])
  const people = [names.mySub, names.partnerSub].filter((s): s is string => !!s)
  return (
    <div className="flex flex-col gap-3" data-testid="ledger-filters">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div
          role="group"
          aria-label={t('book.period')}
          className="flex rounded-pill bg-bg-weak p-1"
        >
          {VIEWS.map((v) => (
            <button
              key={v}
              type="button"
              aria-pressed={p.view === v}
              onClick={() => p.setView(v)}
              data-testid={`view-${v}`}
              className={`hit-48 motion-press min-h-9 min-w-12 rounded-pill px-3 text-sub font-semibold ${
                p.view === v ? 'bg-bg text-text elevation-card' : 'text-text-sub'
              }`}
            >
              {t(`book.view.${v}`)}
            </button>
          ))}
        </div>
        <Stepper
          label={t('book.period')}
          text={periodText(p, i18n.language)}
          onMove={p.move}
          testId="period"
        />
      </div>
      <SearchField
        value={p.q ?? ''}
        onSearch={onSearch}
        label={t('book.search')}
        testId="ledger-search"
      />
      <div role="group" aria-label={t('book.field.type')} className="scroll-x flex gap-2">
        <Chip selected={!p.type} onClick={() => set({ type: undefined })}>
          {t('book.all')}
        </Chip>
        {LIST_TYPES.map((x) => (
          <Chip
            key={x}
            selected={p.type === x}
            onClick={() => set({ type: p.type === x ? undefined : x })}
            data-testid={`type-${x}`}
          >
            {t(`book.type.${x}`)}
          </Chip>
        ))}
      </div>
      {people.length > 0 ? (
        <div role="group" aria-label={t('book.payer')} className="scroll-x flex gap-2">
          <Chip selected={!p.payer} onClick={() => set({ payer: undefined })}>
            {t('book.anyPayer')}
          </Chip>
          {[...people, 'shared'].map((sub) => (
            <Chip
              key={sub}
              selected={p.payer === sub}
              onClick={() => set({ payer: p.payer === sub ? undefined : sub })}
              data-testid={`payer-${sub === names.mySub ? 'me' : sub === 'shared' ? 'shared' : 'partner'}`}
            >
              {sub === 'shared' ? t('book.sharedAccount') : names.personName(sub)}
            </Chip>
          ))}
        </div>
      ) : null}
      <div className="grid grid-cols-2 gap-3">
        <CategorySelect
          id="filter-category"
          data-testid="filter-category"
          label={t('book.field.category')}
          names={names}
          empty={t('book.all')}
          value={p.category ?? ''}
          onChange={(v) => set({ category: v })}
        />
        <TripSelect
          id="filter-trip"
          data-testid="filter-trip"
          label={t('book.field.trip')}
          trips={trips.data ?? []}
          empty={t('book.all')}
          value={p.trip ?? ''}
          onChange={(v) => set({ trip: v })}
        />
      </div>
    </div>
  )
}
