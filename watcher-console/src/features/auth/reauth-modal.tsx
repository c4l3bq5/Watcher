import { useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { reauth } from '@/api/client'
import { useSession } from '@/app/session'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input-badge'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'

export interface ReauthModalProps {
  open: boolean
  onClose: () => void
  onSuccess: () => void
}

export function ReauthModal({ open, onClose, onSuccess }: ReauthModalProps) {
  const { refresh } = useSession()
  const [password, setPassword] = useState('')
  const [errorMsg, setErrorMsg] = useState<string | null>(null)

  const mutation = useMutation({
    mutationFn: () => reauth(password),
    onSuccess: async () => {
      setErrorMsg(null)
      setPassword('')
      await refresh()
      onClose()
      onSuccess()
    },
    onError: (err: unknown) => {
      setErrorMsg(err instanceof Error ? err.message : 'Contraseña incorrecta')
    },
  })

  if (!open) return null

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/70 p-4">
      <Card className="w-full max-w-md">
        <CardHeader>
          <CardTitle>Reautenticación requerida</CardTitle>
          <CardDescription>
            Ingrese su contraseña para continuar con esta acción sensible.
          </CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          <form
            onSubmit={(e) => {
              e.preventDefault()
              mutation.mutate()
            }}
            className="space-y-4"
          >
            {errorMsg && (
              <p className="rounded-md border border-destructive/50 bg-destructive/10 px-3 py-2 text-sm text-destructive">
                {errorMsg}
              </p>
            )}
            <div className="space-y-2">
              <label htmlFor="reauth-password" className="text-sm font-medium">
                Contraseña
              </label>
              <Input
                id="reauth-password"
                type="password"
                placeholder="Contraseña"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                required
                autoFocus
                autoComplete="current-password"
              />
            </div>
            <div className="flex justify-end gap-2">
              <Button
                type="button"
                variant="outline"
                onClick={() => {
                  setPassword('')
                  setErrorMsg(null)
                  onClose()
                }}
              >
                Cancelar
              </Button>
              <Button type="submit" disabled={mutation.isPending}>
                {mutation.isPending ? 'Verificando…' : 'Verificar'}
              </Button>
            </div>
          </form>
        </CardContent>
      </Card>
    </div>
  )
}
