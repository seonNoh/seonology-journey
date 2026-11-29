import { useEffect } from 'react'
import { Navigate, Outlet, useLocation, useNavigate } from 'react-router'
import { useTranslation } from 'react-i18next'
import { ApiError } from '@/api/client'
import { takeReturnPath } from '@/api/auth'
import { useMe } from '@/api/hooks'
import { Spinner } from '@/components/ui'
import { ForbiddenPage } from '@/pages/ForbiddenPage'
import { useAuth } from './AuthContext'

export function RequireAuth() {
  const { t } = useTranslation()
  const auth = useAuth()
  const loc = useLocation()
  const nav = useNavigate()
  const me = useMe(auth.status === 'authed')

  // 로그인 직후 원래 가려던 경로로 돌려보낸다(한 번만)
  useEffect(() => {
    if (auth.status !== 'authed' || loc.pathname !== '/') return
    const back = takeReturnPath()
    if (back && back !== '/') nav(back, { replace: true })
  }, [auth.status, loc.pathname, nav])

  if (auth.status === 'loading') return <Spinner label={t('common.loading')} />
  if (auth.status === 'anon') return <Navigate to="/login" replace />
  if (me.error instanceof ApiError && me.error.status === 403) return <ForbiddenPage />
  return <Outlet />
}
