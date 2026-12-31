import { createContext, useCallback, useContext, useState, type ReactNode } from 'react'
import { isReauthRequired } from '@/lib/errors'
import { ReauthModal } from '@/features/auth/reauth-modal'

interface ReauthContextType {
  requireReauth: (onSuccess: () => void) => void
  handleError: (err: unknown, retry: () => void) => boolean
}

const ReauthContext = createContext<ReauthContextType | null>(null)

export function ReauthProvider({ children }: { children: ReactNode }) {
  const [open, setOpen] = useState(false)
  const [pendingRetry, setPendingRetry] = useState<(() => void) | null>(null)

  const requireReauth = useCallback((onSuccess: () => void) => {
    setPendingRetry(() => onSuccess)
    setOpen(true)
  }, [])

  const handleError = useCallback(
    (err: unknown, retry: () => void) => {
      if (isReauthRequired(err)) {
        requireReauth(retry)
        return true
      }
      return false
    },
    [requireReauth]
  )

  return (
    <ReauthContext.Provider value={{ requireReauth, handleError }}>
      {children}
      <ReauthModal
        open={open}
        onClose={() => {
          setOpen(false)
          setPendingRetry(null)
        }}
        onSuccess={() => {
          const fn = pendingRetry
          setPendingRetry(null)
          fn?.()
        }}
      />
    </ReauthContext.Provider>
  )
}

// eslint-disable-next-line react-refresh/only-export-components
export function useReauth() {
  const ctx = useContext(ReauthContext)
  if (!ctx) throw new Error('useReauth debe usarse dentro de ReauthProvider')
  return ctx
}
