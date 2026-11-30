import { useEffect } from 'react'
import { useLocation, useSearchParams } from 'react-router'
import { useTranslation } from 'react-i18next'
import { useTrip, useTrips } from '@/api/hooks'
import { useAuth } from '@/app/AuthContext'
import { setLang, type Lang } from '@/app/i18n'
import { setThemePreference, useThemePreference } from '@/app/theme'
import { Button, EmptyState, Field, Pill, Select } from '@/components/ui'
import { HeaderPortal } from '@/components/HeaderSlots'
import { useActiveTripId } from '@/hooks/useActiveTrip'
import { CalendarSection } from '@/features/settings/CalendarSection'
import { ChecklistSection } from '@/features/settings/ChecklistSection'
import { ExpenseSection } from '@/features/settings/ExpenseSection'
import { FailedJobsSection } from '@/features/settings/FailedJobsSection'
import { PushSection } from '@/features/settings/PushSection'
import { formatPeriod } from '@/lib/format'

/** 연동·설정(설계서 8.3): 알림, Google 캘린더, 지출 요약, 체크리스트, 실패한 작업. 데스크톱·모바일 같은 항목 */
export function SettingsPage() {
  const { t, i18n } = useTranslation()
  const auth = useAuth()
  const [sp, setSp] = useSearchParams()
  const active = useActiveTripId()
  const trips = useTrips()
  const tripId = sp.get('trip') ?? active
  const trip = useTrip(tripId)
  const lang = (i18n.language === 'ja' ? 'ja' : 'ko') as Lang
  const theme = useThemePreference()
  const { hash } = useLocation()

  // 플랜 화면의 실패 작업 안내에서 들어오면 해당 절로 이동한다
  useEffect(() => {
    if (hash) document.getElementById(hash.slice(1))?.scrollIntoView()
  }, [hash, trip.data])

  return (
    <div
      className="mx-auto flex w-full max-w-[720px] flex-col gap-6 px-4 py-6 lg:px-8 lg:py-12"
      data-testid="settings-page"
    >
      <HeaderPortal slot="title">{t('nav.settings')}</HeaderPortal>
      <h1 className="hidden text-h3 lg:block">{t('settings.title')}</h1>

      <section aria-labelledby="sec-lang" className="flex flex-col gap-3">
        <h2 id="sec-lang" className="text-head font-medium lg:text-h2">
          {t('settings.language')}
        </h2>
        <div className="flex gap-1" role="group" aria-label={t('settings.language')}>
          {(['ko', 'ja'] as const).map((l) => (
            <Pill
              key={l}
              active={lang === l}
              onClick={() => setLang(l)}
              data-testid={`lang-${l}`}
              aria-pressed={lang === l}
            >
              {t(`settings.languages.${l}`)}
            </Pill>
          ))}
        </div>
      </section>

      <section aria-labelledby="sec-theme" className="flex flex-col gap-3">
        <h2 id="sec-theme" className="text-head font-medium lg:text-h2">
          {t('settings.theme')}
        </h2>
        <div className="flex flex-wrap gap-1" role="group" aria-label={t('settings.theme')}>
          {(['system', 'light', 'dark'] as const).map((m) => (
            <Pill
              key={m}
              active={theme === m}
              onClick={() => setThemePreference(m)}
              data-testid={`theme-${m}`}
              aria-pressed={theme === m}
            >
              {t(`settings.themes.${m}`)}
            </Pill>
          ))}
        </div>
      </section>

      <PushSection />

      <CalendarSection tripId={tripId} />

      {(trips.data ?? []).length === 0 ? (
        <EmptyState title={t('settings.noTrip')} />
      ) : (
        <>
          <section
            aria-labelledby="sec-trip"
            className="flex flex-col gap-3 border-t border-line pt-6"
          >
            <h2 id="sec-trip" className="text-head font-medium lg:text-h2">
              {t('settings.trip')}
            </h2>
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
          </section>
          {tripId && trip.data ? (
            <>
              <ExpenseSection tripId={tripId} tz={trip.data.trip.timezone} />
              <ChecklistSection tripId={tripId} />
              <FailedJobsSection tripId={tripId} tz={trip.data.trip.timezone} />
            </>
          ) : null}
        </>
      )}

      <section
        aria-labelledby="sec-account"
        className="flex flex-col gap-3 border-t border-line pt-6"
      >
        <h2 id="sec-account" className="text-head font-medium lg:text-h2">
          {t('settings.account')}
        </h2>
        <p className="font-mono text-body">{auth.username}</p>
        <Button
          variant="outline"
          className="self-start"
          onClick={() => void auth.logout()}
          data-testid="logout"
        >
          {t('settings.logout')}
        </Button>
      </section>
    </div>
  )
}
