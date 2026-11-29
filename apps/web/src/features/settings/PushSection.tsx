import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui'
import { useToast } from '@/components/Toast'
import { errorText } from '@/hooks/useErrorReporter'
import {
  disablePush,
  enablePush,
  isPushEnabled,
  notificationPermission,
  PushError,
} from '@/features/push/webPush'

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
      <h2 id="sec-push" className="text-head font-medium lg:text-h2">
        {t('push.title')}
      </h2>
      <p className="text-body text-gray-80">{t('push.body')}</p>
      {unsupported ? (
        <p className="text-sub text-gray-80">{t('push.unsupported')}</p>
      ) : denied ? (
        <p role="alert" className="text-sub text-danger" data-testid="push-denied">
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
        <p role="alert" className="text-sub text-danger" data-testid="push-error">
          {msg}
        </p>
      ) : null}
    </section>
  )
}
