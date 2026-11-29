import { createContext, useContext, useEffect, useMemo, useState, type ReactNode } from 'react'
import {
  initAuth,
  login,
  logout as logoutKeycloak,
  subscribeAuth,
  type AuthSnapshot,
  type LoginMethod,
} from '@/api/auth'
import { unregisterPushOnLogout } from '@/features/push/webPush'

type Status = 'loading' | 'anon' | 'authed'

interface AuthValue {
  status: Status
  username?: string
  login: (m: LoginMethod) => Promise<void>
  logout: () => Promise<void>
}

const Ctx = createContext<AuthValue | null>(null)

/** 로그아웃: 이 기기의 알림 등록을 지운 뒤(토큰이 유효할 때) Keycloak 세션을 끝낸다 */
async function logout(): Promise<void> {
  await unregisterPushOnLogout()
  await logoutKeycloak()
}

export function AuthProvider({ children }: { children: ReactNode }) {
  const [snap, setSnap] = useState<AuthSnapshot | null>(null)

  useEffect(() => {
    let alive = true
    initAuth().then((s) => alive && setSnap(s))
    const off = subscribeAuth((s) => alive && setSnap(s))
    return () => {
      alive = false
      off()
    }
  }, [])

  const value = useMemo<AuthValue>(
    () => ({
      status: snap === null ? 'loading' : snap.authenticated ? 'authed' : 'anon',
      username: snap?.username,
      login,
      logout,
    }),
    [snap],
  )
  return <Ctx.Provider value={value}>{children}</Ctx.Provider>
}

export function useAuth(): AuthValue {
  const v = useContext(Ctx)
  if (!v) throw new Error('AuthProvider missing')
  return v
}
