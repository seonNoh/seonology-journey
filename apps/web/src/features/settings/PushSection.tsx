import { useEffect, useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useSettings, useSettingsPatch } from '@/api/settings'
import type { UserSettings, UserSettingsPatch } from '@/api/types'
import { Button, ErrorNotice, Field, Input, Skeleton, Toggle } from '@/components/ui'
import { useToast } from '@/components/Toast'
import { errorText, useErrorReporter } from '@/hooks/useErrorReporter'
import {
  disablePush,
  enablePush,
  isPushEnabled,
  notificationPermission,
  PushError,
} from '@/features/push/webPush'

/** 서버가 보내는 알림의 종류(`application/push.go`의 `kind`). 값이 없는 종류는 켜진 것으로 본다 */
const NOTIFY_KINDS = ['departure', 'nearby'] as const

function QuietHours({
  settings,
  busy,
  save,
}: {
  settings: UserSettings
  busy: boolean
  save: (patch: Omit<UserSettingsPatch, 'version'>) => void
}) {
  const { t } = useTranslation()
  const id = useId()
  const on = !!settings.quiet_from && !!settings.quiet_to
  const [from, setFrom] = useState(settings.quiet_from ?? '')
  const [to, setTo] = useState(settings.quiet_to ?? '')
  const [err, setErr] = useState(false)

  const submit = () => {
    const bad = !from || !to || from === to
    setErr(bad)
    if (!bad) save({ quiet_from: from, quiet_to: to })
  }

  return (
    <div className="flex flex-col gap-3" data-testid="quiet-hours">
      <div className="flex items-center justify-between gap-3">
        <span className="text-body">{t('settings.notificationsQuiet')}</span>
        <Toggle
          checked={on}
          disabled={busy}
          onChange={(v) =>
            save(
              v ? { quiet_from: '22:00', quiet_to: '07:00' } : { quiet_from: null, quiet_to: null },
            )
          }
          label={t('settings.notificationsQuiet')}
          id="quiet-toggle"
        />
      </div>
      {on ? (
        <form
          className="flex flex-wrap items-end gap-3"
          onSubmit={(e) => {
            e.preventDefault()
            submit()
          }}
        >
          <Field label={t('settings.notificationsQuietFrom')} htmlFor={`${id}-from`}>
            <Input
              id={`${id}-from`}
              type="time"
              value={from}
              onChange={(e) => setFrom(e.target.value)}
              data-testid="quiet-from"
            />
          </Field>
          <Field label={t('settings.notificationsQuietTo')} htmlFor={`${id}-to`}>
            <Input
              id={`${id}-to`}
              type="time"
              value={to}
              onChange={(e) => setTo(e.target.value)}
              data-testid="quiet-to"
            />
          </Field>
          <Button variant="outline" type="submit" disabled={busy} data-testid="quiet-save">
            {t('common.save')}
          </Button>
        </form>
      ) : null}
      {err ? (
        <p role="alert" className="text-sub text-error">
          {t('settings.notificationsQuietError')}
        </p>
      ) : null}
    </div>
  )
}

/** 계정에 저장하는 알림 종류와 조용한 시간 */
function NotifyPreferences() {
  const { t } = useTranslation()
  const { notify } = useToast()
  const report = useErrorReporter()
  const q = useSettings()
  const patch = useSettingsPatch()
  const settings = q.data

  if (q.isLoading) return <Skeleton className="h-24" />
  if (!settings)
    return (
      <ErrorNotice
        text={t('common.error')}
        onRetry={() => void q.refetch()}
        retryLabel={t('common.retry')}
      />
    )

  const save = (body: Omit<UserSettingsPatch, 'version'>) =>
    patch.mutate(
      { ...body, version: settings.version },
      {
        onSuccess: () => notify(t('settings.saved'), 'ok'),
        onError: (e) => report(e, 'settings'),
      },
    )

  return (
    <div className="flex flex-col gap-3" data-testid="notify-preferences">
      <h3 className="text-body font-semibold">{t('settings.notifications')}</h3>
      <p className="text-sub text-muted">{t('settings.notificationsHint')}</p>
      {NOTIFY_KINDS.map((k) => (
        <div key={k} className="flex items-center justify-between gap-3">
          <span className="text-body">{t(`settings.notificationsKind.${k}`)}</span>
          <Toggle
            checked={settings.notify[k] !== false}
            disabled={patch.isPending}
            // notify는 통째로 바뀌므로 다른 종류의 값을 함께 보낸다
            onChange={(v) => save({ notify: { ...settings.notify, [k]: v } })}
            label={t(`settings.notificationsKind.${k}`)}
            id={`notify-${k}`}
          />
        </div>
      ))}
      {/* 다른 기기에서 바꾼 시각을 받으면 입력 칸도 새 값으로 시작한다 */}
      <QuietHours
        key={`${settings.quiet_from}-${settings.quiet_to}`}
        settings={settings}
        busy={patch.isPending}
        save={save}
      />
    </div>
  )
}

/** 이 기기의 Web Push 알림. 권한 요청은 버튼을 눌렀을 때만 한다 */
export function PushSection() {
  const { t } = useTranslation()
  const { notify } = useToast()
  const [enabled, setEnabled] = useState(false)
  const [busy, setBusy] = useState(false)
  const [msg, setMsg] = useState<string | null>(null)
  const [perm, setPerm] = useState(notificationPermission())

  useEffect(() => {
    let alive = true
    void isPushEnabled().then((v) => alive && setEnabled(v))
    return () => {
      alive = false
    }
  }, [])

  const failText = (e: unknown) =>
    e instanceof PushError ? t(`push.${e.reason}`) : errorText(t, e)

  const turnOn = async () => {
    setBusy(true)
    setMsg(null)
    try {
      await enablePush()
      setEnabled(true)
      notify(t('push.turnedOn'), 'ok')
    } catch (e) {
      setMsg(failText(e))
    } finally {
      setPerm(notificationPermission())
      setBusy(false)
    }
  }

  const turnOff = async () => {
    setBusy(true)
    setMsg(null)
    try {
      await disablePush()
      setEnabled(false)
      notify(t('push.turnedOff'), 'ok')
    } catch (e) {
      setMsg(failText(e))
    } finally {
      setBusy(false)
    }
  }

  const unsupported = perm === 'unsupported'
  const denied = perm === 'denied' && !enabled

  return (
    <section
      aria-labelledby="sec-push"
      className="flex flex-col gap-3 border-t border-line pt-6"
      data-testid="push-section"
    >
      <h2 id="sec-push" className="text-title">
        {t('push.title')}
      </h2>
      <p className="text-body text-muted">{t('push.body')}</p>
      {unsupported ? (
        <p className="text-sub text-muted">{t('push.unsupported')}</p>
      ) : denied ? (
        <p role="alert" className="text-sub text-error" data-testid="push-denied">
          {t('push.denied')}
        </p>
      ) : enabled ? (
        <div className="flex flex-wrap items-center gap-3">
          <span className="text-body" data-testid="push-enabled">
            {t('push.enabled')}
          </span>
          <Button variant="outline" onClick={turnOff} disabled={busy} data-testid="push-disable">
            {t('push.disable')}
          </Button>
        </div>
      ) : (
        <Button
          variant="outline"
          className="self-start"
          onClick={turnOn}
          disabled={busy}
          data-testid="push-enable"
        >
          {t('push.enable')}
        </Button>
      )}
      {msg ? (
        <p role="alert" className="text-sub text-error" data-testid="push-error">
          {msg}
        </p>
      ) : null}
      <NotifyPreferences />
    </section>
  )
}
