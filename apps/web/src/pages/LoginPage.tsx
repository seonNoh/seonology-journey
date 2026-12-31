import { useEffect, useRef, useState } from 'react'
import { useNavigate } from 'react-router'
import { useTranslation } from 'react-i18next'
import { useAuth } from '@/app/AuthContext'
import { Button } from '@/components/ui'
import { takeReturnPath, type LoginMethod } from '@/api/auth'

/** 설계서 8.3 로그인: 한 칸, `인증서로 로그인`(주)과 `비밀번호로 로그인`(외곽선) */
export function LoginPage() {
  const { t } = useTranslation()
  const auth = useAuth()
  const nav = useNavigate()
  const left = useRef(false)
  const [busy, setBusy] = useState<LoginMethod | null>(null)

  useEffect(() => {
    document.title = 'Journey'
  }, [])

  // 이미 로그인했으면 가려던 주소로 보낸다. 적어 둔 주소는 한 번만 꺼낼 수 있다
  const authed = auth.status === 'authed'
  useEffect(() => {
    if (!authed || left.current) return
    left.current = true
    nav(takeReturnPath() ?? '/', { replace: true })
  }, [authed, nav])
  if (authed) return null

  const go = (m: LoginMethod) => {
    setBusy(m)
    void auth.login(m).catch(() => setBusy(null))
  }

  return (
    <main className="mx-auto flex min-h-dvh w-full max-w-[440px] flex-col justify-between px-4 pt-[calc(48px+env(safe-area-inset-top))] pb-[calc(16px+env(safe-area-inset-bottom))] lg:justify-center lg:gap-12 lg:py-12">
      <div className="flex flex-col items-center text-center">
        <h1 className="text-title-lg" data-testid="login-title">
          Journey
        </h1>
      </div>
      <div className="flex flex-col gap-3">
        <Button
          variant="primary"
          size="lg"
          block
          onClick={() => go('x509')}
          disabled={busy !== null}
          data-testid="login-cert"
        >
          {t('login.cert')}
        </Button>
        <Button
          variant="outline"
          size="lg"
          block
          onClick={() => go('password')}
          disabled={busy !== null}
          data-testid="login-password"
        >
          {t('login.password')}
        </Button>
      </div>
    </main>
  )
}
