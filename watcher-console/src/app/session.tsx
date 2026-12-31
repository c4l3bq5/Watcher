import { createContext, useCallback, useContext, useEffect, useState, type ReactNode } from 'react'
import { me } from '@/api/client'
import type { AdminSession } from '@/api/schemas'

interface SessionContextType {
  session: AdminSession | null
  isLoading: boolean
  refresh: () => Promise<void>
}

const SessionContext = createContext<SessionContextType | null>(null)

async function fetchAdminSession(): Promise<AdminSession | null> {
  try {
    const data = await me()
    return {
      ...data,
      grants:
        data.permissions?.map((p) => ({
          permission: p.permission,
          groupId: p.groupId || '',
        })) || [],
      user: {
        ...data.user,
        authProvider: data.user.authProvider as 'local' | 'ad',
      },
      reauthActive: data.reauthActive ?? false,
    }
  } catch {
    return null
  }
}

export function SessionProvider({ children }: { children: ReactNode }) {
  const [session, setSession] = useState<AdminSession | null>(null)
  const [isLoading, setIsLoading] = useState(true)

  const refresh = useCallback(async () => {
    const next = await fetchAdminSession()
    setSession(next)
    setIsLoading(false)
  }, [])

  useEffect(() => {
    let active = true
    fetchAdminSession().then((next) => {
      if (!active) return
      setSession(next)
      setIsLoading(false)
    })
    return () => {
      active = false
    }
  }, [])

  return (
    <SessionContext.Provider value={{ session, isLoading, refresh }}>
      {children}
    </SessionContext.Provider>
  )
}

// eslint-disable-next-line react-refresh/only-export-components
export function useSession() {
  const ctx = useContext(SessionContext)
  if (!ctx) throw new Error('useSession debe usarse dentro de SessionProvider')
  return ctx
}
