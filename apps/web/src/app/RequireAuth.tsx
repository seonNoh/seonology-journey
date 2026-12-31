import { useEffect } from 'react'
import { Outlet, useLocation, useNavigate } from 'react-router'
import { useTranslation } from 'react-i18next'
import { ApiError } from '@/api/client'
import { saveReturnPath, takeReturnPath } from '@/api/auth'
import { useMe } from '@/api/settings'
import { useSync } from '@/api/sync'
import { Spinner } from '@/components/ui'
import { storedDeviceId } from '@/features/push/webPush'
import { ForbiddenPage } from '@/pages/ForbiddenPage'
import { useMirrorHideAmounts } from './amounts'
import { useAuth } from './AuthContext'

/** 가려던 주소를 적어 두고 로그인 화면으로 보낸다 */
function ToLogin() {
  const { pathname, search, hash } = useLocation()
  const nav = useNavigate()
  useEffect(() => {
    // 로그인을 취소하면 Keycloak이 `/`로 돌려보낸다. 이때 먼저 적어 둔 주소를 덮어쓰지 않는다
    if (pathname !== '/' || search) saveReturnPath(pathname + search + hash)
    nav('/login', { replace: true })
  }, [pathname, search, hash, nav])
  return null
}

export function RequireAuth() {
  const { t } = useTranslation()
  const auth = useAuth()
  const loc = useLocation()
  const nav = useNavigate()
  const authed = auth.status === 'authed'
  const me = useMe(authed)
  const forbidden = me.error instanceof ApiError && me.error.status === 403

  // 허용되지 않은 계정은 연결이 계속 거부되므로 동기화하지 않는다
  useSync(authed && !forbidden, { deviceId: storedDeviceId })
  useMirrorHideAmounts(authed && !forbidden)

  // 로그인 직후 원래 가려던 경로로 돌려보낸다(한 번만)
  useEffect(() => {
    if (!authed || loc.pathname !== '/') return
    const back = takeReturnPath()
    if (back && back !== '/') nav(back, { replace: true })
  }, [authed, loc.pathname, nav])

  if (auth.status === 'loading') return <Spinner label={t('common.loading')} />
  if (auth.status === 'anon') return <ToLogin />
  if (forbidden) return <ForbiddenPage />
  return <Outlet />
}
