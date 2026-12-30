import { createContext, useContext, useEffect, useState, type ReactNode } from 'react'
import { me } from '@/api/client'
import type { AdminSession } from '@/api/schemas'

interface SessionContextType {
  session: AdminSession | null
  isLoading: boolean
  refresh: () => Promise<void>
}

const SessionContext = createContext<SessionContextType | null>(null)

export function SessionProvider({ children }: { children: ReactNode }) {
  const [session, setSession] = useState<AdminSession | null>(null)
  const [isLoading, setIsLoading] = useState(true)

  const loadSession = async () => {
    try {
      const data = await me()
      setSession({
        ...data,
        grants: data.permissions?.map((p) => ({
          permission: p.permission,
          groupId: p.groupId || '',
        })) || [],
        user: {
          ...data.user,
          authProvider: data.user.authProvider as 'local' | 'ad',
        },
        reauthActive: data.reauthActive ?? false,
      })
    } catch {
      setSession(null)
    } finally {
      setIsLoading(false)
    }
  }

  useEffect(() => {
    loadSession()
  }, [])

  return (
    <SessionContext.Provider value={{ session, isLoading, refresh: loadSession }}>
      {children}
    </SessionContext.Provider>
  )
}

export function useSession() {
  const ctx = useContext(SessionContext)
  if (!ctx) throw new Error('useSession debe usarse dentro de SessionProvider')
  return ctx
}
