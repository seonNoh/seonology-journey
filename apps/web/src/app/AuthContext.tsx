import { createContext, useContext, useEffect, useMemo, useState, type ReactNode } from 'react'
import {
  initAuth,
  login,
  logout,
  subscribeAuth,
  type AuthSnapshot,
  type LoginMethod,
} from '@/api/auth'

type Status = 'loading' | 'anon' | 'authed'

interface AuthValue {
  status: Status
  username?: string
  login: (m: LoginMethod) => Promise<void>
  logout: () => Promise<void>
}

const Ctx = createContext<AuthValue | null>(null)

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
