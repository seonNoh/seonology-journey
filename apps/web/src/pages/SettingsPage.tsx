import { useEffect, type ReactNode } from 'react'
import { useLocation, useSearchParams } from 'react-router'
import { useTranslation } from 'react-i18next'
import { useSettings, useSettingsPatch } from '@/api/settings'
import { useTrip, useTrips } from '@/api/trips'
import { setLocalHideAmounts, useHideAmounts } from '@/app/amounts'
import { useAuth } from '@/app/AuthContext'
import { setLang, type Lang } from '@/app/i18n'
import { setThemePreference, useThemePreference } from '@/app/theme'
import { Card } from '@/components/Card'
import { HeaderPortal } from '@/components/HeaderSlots'
import { Icon } from '@/components/Icon'
import { ListRow } from '@/components/ListRow'
import { useToast } from '@/components/Toast'
import { Button, EmptyState, Field, Pill, Select, Toggle } from '@/components/ui'
import { PrivateZonesSection } from '@/features/places/PrivateZonesSection'
import { CalendarSection } from '@/features/settings/CalendarSection'
import { FailedJobsSection } from '@/features/settings/FailedJobsSection'
import { PushSection } from '@/features/settings/PushSection'
import { TrashSection } from '@/features/settings/TrashSection'
import { useActiveTripId } from '@/hooks/useActiveTrip'
import { useErrorReporter } from '@/hooks/useErrorReporter'
import { formatPeriod } from '@/lib/format'

function Section({ id, title, children }: { id: string; title: string; children: ReactNode }) {
  return (
    <section
      aria-labelledby={id}
      className="flex flex-col gap-3 border-t border-line pt-6 first-of-type:border-t-0 first-of-type:pt-0"
    >
      <h2 id={id} className="text-title">
        {title}
      </h2>
      {children}
    </section>
  )
}

function HideAmounts() {
  const { t } = useTranslation()
  const report = useErrorReporter()
  const hidden = useHideAmounts()
  const settings = useSettings()
  const patch = useSettingsPatch()

  const change = (on: boolean) => {
    if (!settings.data) return setLocalHideAmounts(on)
    patch.mutate(
      { version: settings.data.version, hide_amounts: on },
      { onError: (e) => report(e, 'settings') },
    )
  }

  return (
    <Section id="sec-amounts" title={t('settings.hideAmounts')}>
      <div className="flex items-center justify-between gap-3">
        <p className="text-body text-muted">{t('settings.hideAmountsHint')}</p>
        <Toggle
          checked={patch.isPending ? !!patch.variables.hide_amounts : hidden}
          disabled={patch.isPending || settings.isLoading}
          onChange={change}
          label={t('settings.hideAmounts')}
          id="hide-amounts"
        />
      </div>
      {settings.isError && !settings.data ? (
        <p className="text-sub text-muted" data-testid="hide-amounts-local">
          {t('settings.hideAmountsLocal')}
        </p>
      ) : null}
    </Section>
  )
}

/** 설정(문서 03). 여행별 지출과 준비물은 여행 화면으로 옮기고 여기에는 가는 길만 둔다 */
export function SettingsPage() {
  const { t, i18n } = useTranslation()
  const { notify } = useToast()
  const auth = useAuth()
  const [sp, setSp] = useSearchParams()
  const active = useActiveTripId()
  const trips = useTrips()
  const tripId = sp.get('trip') ?? active
  const trip = useTrip(tripId)
  const lang = (i18n.language === 'ja' ? 'ja' : 'ko') as Lang
  const theme = useThemePreference()
  const { hash } = useLocation()

  // 일정 화면의 실패 작업 안내(#sec-jobs)에서 들어오면 해당 절로 이동한다
  const ready = !!trip.data
  useEffect(() => {
    if (hash) document.getElementById(hash.slice(1))?.scrollIntoView()
  }, [hash, ready])

  return (
    <div
      className="mx-auto flex w-full max-w-[720px] flex-col gap-6 px-4 py-6 lg:px-8"
      data-testid="settings-page"
    >
      <HeaderPortal slot="title">{t('nav.preferences')}</HeaderPortal>
      <h1 className="hidden text-title-lg lg:block">{t('nav.preferences')}</h1>

      <Section id="sec-lang" title={t('settings.language')}>
        <div className="flex gap-2" role="group" aria-labelledby="sec-lang">
          {(['ko', 'ja'] as const).map((l) => (
            <Pill
              key={l}
              lang={l}
              active={lang === l}
              onClick={() => void setLang(l).catch(() => notify(t('common.error'), 'error'))}
              data-testid={`lang-${l}`}
            >
              {t(`settings.languages.${l}`)}
            </Pill>
          ))}
        </div>
      </Section>

      <Section id="sec-theme" title={t('settings.theme')}>
        <div className="flex flex-wrap gap-2" role="group" aria-labelledby="sec-theme">
          {(['system', 'light', 'dark'] as const).map((m) => (
            <Pill
              key={m}
              active={theme === m}
              onClick={() => setThemePreference(m)}
              data-testid={`theme-${m}`}
            >
              {t(`settings.themes.${m}`)}
            </Pill>
          ))}
        </div>
      </Section>

      <HideAmounts />

      <PrivateZonesSection />

      <PushSection />

      <CalendarSection tripId={tripId} />

      {trips.data?.length === 0 ? (
        <EmptyState title={t('settings.noTrip')} />
      ) : (
        <>
          <Section id="sec-trip" title={t('settings.trip')}>
            <Field label={t('settings.trip')} htmlFor="settings-trip">
              <Select
                id="settings-trip"
                data-testid="settings-trip"
                value={tripId ?? ''}
                onChange={(e) => setSp({ trip: e.target.value }, { replace: true })}
              >
                {(trips.data ?? []).map((x) => (
                  <option key={x.id} value={x.id}>
                    {x.title} ({formatPeriod(x.start_date, x.end_date)})
                  </option>
                ))}
              </Select>
            </Field>
            {tripId ? (
              <Card padded={false} className="divide-y divide-line">
                <ListRow
                  to={`/trips/${tripId}/ledger`}
                  icon="wallet"
                  title={t('settings.tripLedger')}
                  trailing={
                    <Icon name="chevron-right" size={20} className="align-middle text-icon-soft" />
                  }
                  testId="settings-ledger"
                />
                <ListRow
                  to={`/trips/${tripId}/checklist`}
                  icon="list-checks"
                  title={t('settings.tripChecklist')}
                  trailing={
                    <Icon name="chevron-right" size={20} className="align-middle text-icon-soft" />
                  }
                  testId="settings-checklist"
                />
              </Card>
            ) : null}
          </Section>
          {tripId && trip.data ? (
            <FailedJobsSection tripId={tripId} tz={trip.data.trip.timezone} />
          ) : null}
        </>
      )}

      <TrashSection />

      <Section id="sec-account" title={t('settings.account')}>
        <p className="text-body">{auth.username}</p>
        <Button
          variant="outline"
          className="self-start"
          onClick={() => void auth.logout()}
          data-testid="logout"
        >
          {t('settings.logout')}
        </Button>
      </Section>
    </div>
  )
}
