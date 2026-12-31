import { useEffect, useRef, useState } from 'react'
import { useNavigate, useSearchParams } from 'react-router'
import { useTranslation } from 'react-i18next'
import { useCalendarMutations } from '@/api/trips'
import { Button, ErrorNotice, Spinner } from '@/components/ui'
import { useToast } from '@/components/Toast'
import { errorText } from '@/hooks/useErrorReporter'

/** `/settings/calendar/callback`: Google이 돌려준 code·state를 그대로 서버에 넘겨 연결을 끝낸다 */
export function CalendarCallbackPage() {
  const { t } = useTranslation()
  const [sp] = useSearchParams()
  const nav = useNavigate()
  const { notify } = useToast()
  const { connect } = useCalendarMutations()
  const [error, setError] = useState<string | null>(null)
  const ran = useRef(false)

  useEffect(() => {
    if (ran.current) return
    ran.current = true
    const code = sp.get('code')
    const state = sp.get('state')
    const denied = sp.get('error')
    if (denied || !code || !state) {
      setError(denied ? t('calendar.denied') : t('calendar.invalidCallback'))
      return
    }
    // state 검증은 서버가 한다. 받은 값을 그대로 넘긴다
    connect.mutateAsync({ code, state }).then(
      () => {
        notify(t('calendar.connected'), 'ok')
        nav('/settings', { replace: true })
      },
      (e) => setError(errorText(t, e)),
    )
  }, []) // eslint-disable-line react-hooks/exhaustive-deps

  return (
    <div className="mx-auto max-w-[560px] px-4 py-12" data-testid="calendar-callback">
      {error ? (
        <div className="flex flex-col gap-4">
          <ErrorNotice text={error} />
          <Button
            variant="outline"
            className="self-start"
            onClick={() => nav('/settings', { replace: true })}
          >
            {t('calendar.backToSettings')}
          </Button>
        </div>
      ) : (
        <Spinner label={t('calendar.connecting')} />
      )}
    </div>
  )
}
