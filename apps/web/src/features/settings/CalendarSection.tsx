import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useMe } from '@/api/settings'
import { useCalendarMutations, useGoogleCalendars } from '@/api/trips'
import type { CardCategory } from '@/api/types'
import { Button, Field, Input, Select, Toggle } from '@/components/ui'
import { useToast } from '@/components/Toast'
import { errorText, useErrorReporter } from '@/hooks/useErrorReporter'
import { parseAlarms } from '@/features/plan/cardForm'
import { defaultAlarmMinutes } from '@/lib/cardMeta'
import { loadAlarmDefaults, saveAlarmDefaults } from './alarmDefaults'

const ALARM_CATEGORIES: CardCategory[] = ['transit', 'lodging', 'schedule', 'dining']

function AlarmDefaults() {
  const { t } = useTranslation()
  const { notify } = useToast()
  const [vals, setVals] = useState<Record<string, string>>(() => {
    const saved = loadAlarmDefaults()
    return Object.fromEntries(
      ALARM_CATEGORIES.map((c) => [c, (saved[c] ?? defaultAlarmMinutes(c)).join(', ')]),
    )
  })
  const [err, setErr] = useState(false)
  const save = () => {
    const out: Partial<Record<CardCategory, number[]>> = {}
    for (const c of ALARM_CATEGORIES) {
      const p = parseAlarms(vals[c])
      if (p === null) return setErr(true)
      out[c] = p
    }
    setErr(false)
    saveAlarmDefaults(out)
    notify(t('settings.saved'), 'ok')
  }
  return (
    <div className="flex flex-col gap-3" data-testid="alarm-defaults">
      <h3 className="text-body font-medium">{t('calendar.alarmDefaults')}</h3>
      <p className="text-sub text-muted">{t('calendar.alarmHint')}</p>
      <div className="grid grid-cols-2 gap-3">
        {ALARM_CATEGORIES.map((c) => (
          <Field key={c} label={t(`category.full.${c}`)} htmlFor={`alarm-${c}`}>
            <Input
              id={`alarm-${c}`}
              className="tabular-nums"
              value={vals[c]}
              onChange={(e) => setVals({ ...vals, [c]: e.target.value })}
            />
          </Field>
        ))}
      </div>
      {err ? (
        <p role="alert" className="text-sub text-error">
          {t('card.error.alarm')}
        </p>
      ) : null}
      <Button variant="outline" className="self-start" onClick={save} data-testid="alarm-save">
        {t('common.save')}
      </Button>
    </div>
  )
}

export function CalendarSection({ tripId }: { tripId: string | undefined }) {
  const { t } = useTranslation()
  const { notify } = useToast()
  const report = useErrorReporter()
  const me = useMe()
  const conn = me.data?.calendar_connection ?? null
  const calendars = useGoogleCalendars(!!conn)
  const { authorize, patch, disconnect, syncTrip } = useCalendarMutations()
  const [msg, setMsg] = useState<string | null>(null)
  const [confirmOff, setConfirmOff] = useState(false)

  useEffect(() => setMsg(null), [conn?.target_calendar_id])

  /** 인증 주소와 state는 서버가 만든다. 받은 주소로 그대로 이동한다 */
  const connectNow = () => {
    setMsg(null)
    authorize.mutate(undefined, {
      onSuccess: (r) => window.location.assign(r.authorizationUrl),
      onError: (e) => setMsg(errorText(t, e)),
    })
  }

  return (
    <section
      aria-labelledby="sec-calendar"
      className="flex flex-col gap-4 border-t border-line pt-6"
      data-testid="calendar-section"
    >
      <h2 id="sec-calendar" className="text-title">
        {t('calendar.title')}
      </h2>
      {msg ? (
        <p role="alert" className="text-sub text-error">
          {msg}
        </p>
      ) : null}
      {!conn ? (
        <div className="flex flex-col items-start gap-2">
          <p className="text-body text-muted">{t('calendar.notConnected')}</p>
          <Button
            variant="primary"
            onClick={connectNow}
            disabled={authorize.isPending || authorize.isSuccess}
            data-testid="calendar-connect"
          >
            {authorize.isPending || authorize.isSuccess
              ? t('calendar.authorizing')
              : t('calendar.connect')}
          </Button>
        </div>
      ) : (
        <div className="flex flex-col gap-4">
          <p className="text-body">
            {t('calendar.account')}{' '}
            <span className="tabular-nums font-medium">{conn.google_email}</span>
          </p>
          <Field label={t('calendar.target')} htmlFor="calendar-target">
            <Select
              id="calendar-target"
              data-testid="calendar-target"
              value={conn.target_calendar_id}
              onChange={(e) =>
                patch.mutate(
                  { targetCalendarId: e.target.value },
                  { onError: (err) => setMsg(errorText(t, err)) },
                )
              }
            >
              {(calendars.data ?? []).map((c) => (
                <option key={c.id} value={c.id}>
                  {c.summary}
                  {c.primary ? ` (${t('calendar.primary')})` : ''}
                </option>
              ))}
              {!(calendars.data ?? []).some((c) => c.id === conn.target_calendar_id) ? (
                <option value={conn.target_calendar_id}>{conn.target_calendar_id}</option>
              ) : null}
            </Select>
            <p className="mt-2 text-caption text-muted" data-testid="calendar-retarget-note">
              {t('calendar.retargetNote')}
            </p>
          </Field>
          <div className="flex items-center justify-between">
            <span className="text-body">{t('calendar.sync')}</span>
            <Toggle
              checked={conn.sync_enabled}
              onChange={(v) =>
                patch.mutate({ syncEnabled: v }, { onError: (err) => setMsg(errorText(t, err)) })
              }
              label={t('calendar.sync')}
              id="calendar-sync"
            />
          </div>
          <div className="flex flex-wrap gap-2">
            <Button
              variant="outline"
              disabled={!tripId || syncTrip.isPending}
              onClick={() =>
                tripId &&
                syncTrip.mutate(tripId, {
                  onSuccess: () => notify(t('calendar.syncAccepted'), 'ok'),
                  onError: (e) => report(e, 'trip'),
                })
              }
              data-testid="calendar-sync-now"
            >
              {t('calendar.syncNow')}
            </Button>
            {confirmOff ? (
              <>
                <Button
                  variant="danger"
                  disabled={disconnect.isPending}
                  onClick={() =>
                    disconnect.mutate(undefined, {
                      onSuccess: () => {
                        setConfirmOff(false)
                        notify(t('calendar.disconnected'), 'ok')
                      },
                      onError: (e) => report(e, 'trip'),
                    })
                  }
                  data-testid="calendar-disconnect-confirm"
                >
                  {t('calendar.disconnectConfirm')}
                </Button>
                <Button variant="outline" onClick={() => setConfirmOff(false)}>
                  {t('common.cancel')}
                </Button>
              </>
            ) : (
              <Button
                variant="danger"
                onClick={() => setConfirmOff(true)}
                data-testid="calendar-disconnect"
              >
                {t('calendar.disconnect')}
              </Button>
            )}
          </div>
          {confirmOff ? (
            <p role="alert" className="text-sub text-error" data-testid="calendar-disconnect-note">
              {t('calendar.disconnectNote')}
            </p>
          ) : null}
        </div>
      )}
      <AlarmDefaults />
    </section>
  )
}
