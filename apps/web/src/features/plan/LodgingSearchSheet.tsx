import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api, unwrap } from '@/api/client'
import { useCardMutations } from '@/api/hooks'
import type { CountryCode, LodgingCandidate, Trip, TripDay } from '@/api/types'
import { Button, Field, Input, Pill, Select } from '@/components/ui'
import { Sheet } from '@/components/Sheet'
import { useToast } from '@/components/Toast'
import { errorText, useErrorReporter } from '@/hooks/useErrorReporter'
import { defaultAlarmMinutes } from '@/lib/cardMeta'
import { loadAlarmDefaults } from '@/features/settings/alarmDefaults'
import { lodgingCardFromCandidate } from './searchCards'

interface Props {
  open: boolean
  onClose: () => void
  trip: Trip
  days: TripDay[]
  defaultDayId: string
}

/** 숙소 검색(`/integrations/lodging:search`)과 숙소 카드 추가 */
export function LodgingSearchSheet({ open, onClose, trip, days, defaultDayId }: Props) {
  const { t } = useTranslation()
  const { notify } = useToast()
  const report = useErrorReporter()
  const { create } = useCardMutations(trip.id)
  const [country, setCountry] = useState<CountryCode>(
    trip.countries.includes('KR') && !trip.countries.includes('JP') ? 'KR' : 'JP',
  )
  const [q, setQ] = useState('')
  const [dayId, setDayId] = useState(defaultDayId || days[0]?.id || '')
  const [nights, setNights] = useState('1')
  const [items, setItems] = useState<LodgingCandidate[] | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const run = async () => {
    if (!q.trim()) return
    setBusy(true)
    setError(null)
    try {
      const page = await unwrap(
        api.GET('/api/v1/integrations/lodging:search', {
          params: { query: { q: q.trim(), country, limit: 10 } },
        }),
      )
      setItems(page.items)
    } catch (e) {
      setItems(null)
      setError(errorText(t, e))
    } finally {
      setBusy(false)
    }
  }

  const add = async (c: LodgingCandidate) => {
    if (!dayId) {
      setError(t('card.error.day'))
      return
    }
    try {
      await create.mutateAsync(
        lodgingCardFromCandidate(c, {
          dayId,
          tz: trip.timezone,
          nights: Math.max(1, Number(nights) || 1),
          alarmMinutes: loadAlarmDefaults().lodging ?? defaultAlarmMinutes('lodging'),
        }),
      )
      notify(t('lodging.added'), 'ok')
      onClose()
    } catch (e) {
      report(e, 'card')
    }
  }

  return (
    <Sheet open={open} onClose={onClose} title={t('lodging.title')} wide>
      <div className="flex flex-col gap-4" data-testid="lodging-sheet">
        <div className="flex gap-2" role="group" aria-label={t('transit.country')}>
          {(['JP', 'KR'] as const).map((c) => (
            <Pill key={c} active={country === c} onClick={() => setCountry(c)}>
              {t(`country.${c}`)}
            </Pill>
          ))}
        </div>
        <div className="flex gap-2">
          <Input
            value={q}
            onChange={(e) => setQ(e.target.value)}
            onKeyDown={(e) => e.key === 'Enter' && (e.preventDefault(), void run())}
            placeholder={t('lodging.placeholder')}
            aria-label={t('lodging.title')}
            data-testid="lodging-query"
          />
          <Button variant="primary" onClick={run} disabled={busy} data-testid="lodging-run">
            {t('common.search')}
          </Button>
        </div>
        <div className="grid grid-cols-2 gap-3">
          <Field label={t('transit.addToDay')} htmlFor="lodging-day">
            <Select id="lodging-day" value={dayId} onChange={(e) => setDayId(e.target.value)}>
              {days.map((d) => (
                <option key={d.id} value={d.id}>
                  Day {d.day_number} · {d.travel_date}
                </option>
              ))}
            </Select>
          </Field>
          <Field label={t('card.field.nights')} htmlFor="lodging-nights">
            <Input
              id="lodging-nights"
              type="number"
              min={1}
              className="font-mono"
              value={nights}
              onChange={(e) => setNights(e.target.value)}
            />
          </Field>
        </div>
        {error ? (
          <p
            role="alert"
            className="rounded-md border border-danger px-3 py-2 text-sub text-danger"
          >
            {error}
          </p>
        ) : null}
        {items && items.length === 0 ? (
          <p className="text-sub text-gray-80">{t('common.noResults')}</p>
        ) : null}
        <ul className="flex flex-col gap-3">
          {items?.map((c) => (
            <li
              key={`${c.provider}:${c.id}`}
              className="rounded-card border border-line-soft p-4"
              data-testid="lodging-result"
            >
              <p className="text-body font-medium">{c.name}</p>
              <p className="text-sub text-gray-80">
                {[c.name_local, c.address].filter(Boolean).join(' · ')}
              </p>
              <p className="mb-2 font-mono text-caption text-gray-80">
                {[
                  c.details?.check_in_time && `IN ${c.details.check_in_time}`,
                  c.details?.check_out_time && `OUT ${c.details.check_out_time}`,
                  c.rating && `${t('lodging.rating')} ${c.rating}`,
                ]
                  .filter(Boolean)
                  .join('  ')}
              </p>
              <Button variant="outline" size="sm" onClick={() => add(c)} data-testid="lodging-add">
                {t('lodging.addCard')}
              </Button>
            </li>
          ))}
        </ul>
      </div>
    </Sheet>
  )
}
