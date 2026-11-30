import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api, unwrap } from '@/api/client'
import { useCardMutations } from '@/api/hooks'
import type { CountryCode, Station, Trip, TripDay, TransitRoute } from '@/api/types'
import { Badge, Button, Field, Input, Pill, Select } from '@/components/ui'
import { Sheet } from '@/components/Sheet'
import { useToast } from '@/components/Toast'
import { errorText, useErrorReporter } from '@/hooks/useErrorReporter'
import { defaultAlarmMinutes } from '@/lib/cardMeta'
import { formatMoney, formatTime, zonedLocalToIso } from '@/lib/format'
import { loadAlarmDefaults } from '@/features/settings/alarmDefaults'
import { GoogleTransitLink } from './GoogleTransitLink'
import { StationField } from './StationField'
import { transitCardFromRoute } from './searchCards'

interface Props {
  open: boolean
  onClose: () => void
  trip: Trip
  days: TripDay[]
  defaultDayId: string
}

/** 교통 경로 검색과 `교통 카드로 추가`(설계서 6.2) */
export function TransitSearchSheet({ open, onClose, trip, days, defaultDayId }: Props) {
  const { t, i18n } = useTranslation()
  const { notify } = useToast()
  const report = useErrorReporter()
  const { create } = useCardMutations(trip.id)
  const [country, setCountry] = useState<CountryCode>(
    trip.countries.includes('KR') && !trip.countries.includes('JP') ? 'KR' : 'JP',
  )
  const [origin, setOrigin] = useState<Station | null>(null)
  const [dest, setDest] = useState<Station | null>(null)
  const [departure, setDeparture] = useState('')
  const [dayId, setDayId] = useState(defaultDayId || days[0]?.id || '')
  const [routes, setRoutes] = useState<TransitRoute[] | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const tz = trip.timezone
  // 일본 대중교통 경로는 Google 경로 API가 돌려주지 않아 서버 검색 대신 Google 지도로 연다.
  const japan = country === 'JP'

  const selectCountry = (c: CountryCode) => {
    if (c === country) return
    setCountry(c)
    setOrigin(null)
    setDest(null)
    setRoutes(null)
    setError(null)
  }

  const search = async () => {
    if (!origin?.geom || !dest?.geom) {
      setError(t('transit.needStations'))
      return
    }
    setBusy(true)
    setError(null)
    try {
      const page = await unwrap(
        api.POST('/api/v1/integrations/transit:search', {
          params: { query: { limit: 10 } },
          body: {
            country_code: country,
            origin: origin.geom,
            destination: dest.geom,
            departure_at: departure ? (zonedLocalToIso(departure, tz) ?? undefined) : undefined,
          },
        }),
      )
      setRoutes(page.items)
    } catch (e) {
      setRoutes(null)
      setError(errorText(t, e))
    } finally {
      setBusy(false)
    }
  }

  const add = async (route: TransitRoute) => {
    if (!origin || !dest) return
    if (!dayId) {
      setError(t('card.error.day'))
      return
    }
    const mode = route.segments[0]?.mode
    try {
      await create.mutateAsync(
        transitCardFromRoute(route, {
          origin,
          destination: dest,
          dayId,
          tz,
          country,
          alarmMinutes: loadAlarmDefaults().transit ?? defaultAlarmMinutes('transit', mode),
          calendarSync: false,
        }),
      )
      notify(t('transit.added'), 'ok')
      onClose()
    } catch (e) {
      report(e, 'card')
    }
  }

  return (
    <Sheet open={open} onClose={onClose} title={t('transit.title')} wide>
      <div className="flex flex-col gap-4" data-testid="transit-sheet">
        <div className="flex gap-2" role="group" aria-label={t('transit.country')}>
          {(['JP', 'KR'] as const).map((c) => (
            <Pill
              key={c}
              active={country === c}
              onClick={() => selectCountry(c)}
              data-testid={`transit-country-${c}`}
            >
              {t(`country.${c}`)}
            </Pill>
          ))}
        </div>
        <div className="grid gap-3 sm:grid-cols-2">
          <StationField
            id="transit-origin"
            label={t('transit.origin')}
            country={country}
            value={origin}
            onChange={setOrigin}
          />
          <StationField
            id="transit-dest"
            label={t('transit.destination')}
            country={country}
            value={dest}
            onChange={setDest}
          />
        </div>
        {japan ? (
          <div className="flex flex-col items-start gap-2" data-testid="transit-japan">
            <p className="text-sub text-gray-80">{t('transit.japanGoogleMaps')}</p>
            {origin && dest ? (
              <GoogleTransitLink origin={origin} destination={dest} testId="transit-google-maps" />
            ) : (
              <p className="text-sub text-gray-80">{t('transit.needStations')}</p>
            )}
          </div>
        ) : null}
        <div className={`grid gap-3 sm:grid-cols-2 ${japan ? 'hidden' : ''}`}>
          <Field label={t('transit.departure')} htmlFor="transit-departure">
            <Input
              id="transit-departure"
              type="datetime-local"
              className="font-mono"
              value={departure}
              onChange={(e) => setDeparture(e.target.value)}
            />
          </Field>
          <Field label={t('transit.addToDay')} htmlFor="transit-day">
            <Select id="transit-day" value={dayId} onChange={(e) => setDayId(e.target.value)}>
              {days.map((d) => (
                <option key={d.id} value={d.id}>
                  Day {d.day_number} · {d.travel_date}
                </option>
              ))}
            </Select>
          </Field>
        </div>
        {japan ? null : (
          <Button
            variant="primary"
            size="lg"
            onClick={search}
            disabled={busy}
            data-testid="transit-run"
          >
            {busy ? t('common.searching') : t('transit.searchRoute')}
          </Button>
        )}
        {error ? (
          <p
            role="alert"
            className="rounded-md border border-danger px-3 py-2 text-sub text-danger"
            data-testid="transit-error"
          >
            {error}
          </p>
        ) : null}
        {routes && routes.length === 0 ? (
          <p className="text-sub text-gray-80">{t('common.noResults')}</p>
        ) : null}
        <ul className="flex flex-col gap-3">
          {routes?.map((r, i) => (
            <li
              key={i}
              className="rounded-card border border-line-soft p-4"
              data-testid="route-result"
            >
              <div className="mb-2 flex flex-wrap items-center gap-2">
                <Badge tone="primary">{r.provider}</Badge>
                <span className="font-mono text-body font-medium">
                  {formatTime(r.start_at, tz)} → {formatTime(r.end_at, tz)}
                </span>
                {r.duration_min != null ? (
                  <span className="text-sub text-gray-80">
                    {t('transit.minutes', { count: r.duration_min })}
                  </span>
                ) : null}
                <span className="text-sub text-gray-80">
                  {t('transit.transfers', { count: r.transfer_count ?? 0 })}
                </span>
                {r.ic_card_fare != null ? (
                  <span className="font-mono text-sub">
                    {formatMoney(r.ic_card_fare, r.currency ?? 'JPY', i18n.language)}
                  </span>
                ) : null}
              </div>
              <ol className="mb-3 flex flex-col gap-1 text-sub text-gray-80">
                {r.segments.map((s, j) => (
                  <li key={j}>
                    <span className="font-medium text-gray-100">
                      {t(`card.enum.mode.${s.mode}`)}
                    </span>
                    {s.line_name ? ` ${s.line_name}` : ''} {s.dep_station?.name ?? ''}
                    {s.dep_platform ? (
                      <span className="font-mono"> ({s.dep_platform})</span>
                    ) : null}{' '}
                    → {s.arr_station?.name ?? ''}
                  </li>
                ))}
              </ol>
              <Button variant="outline" size="sm" onClick={() => add(r)} data-testid="route-add">
                {t('transit.addCard')}
              </Button>
            </li>
          ))}
        </ul>
      </div>
    </Sheet>
  )
}
