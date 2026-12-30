import { useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { reauth } from '@/api/client'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input-badge'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'

export interface ReauthModalProps {
  open: boolean
  onClose: () => void
  onSuccess: () => void
}

export function ReauthModal({ open, onClose, onSuccess }: ReauthModalProps) {
  const [password, setPassword] = useState('')

  const mutation = useMutation({
    mutationFn: () => reauth(password),
    onSuccess: () => {
      onClose()
      onSuccess()
      setPassword('')
    },
    onError: (err: any) => {
      console.error('Reauth error:', err)
    },
  })

  if (!open) return null

  return (
    <Card className="w-full max-w-md mx-auto mt-20">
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
          className="space-y-2"
        >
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
              autoComplete="current-password"
            />
          </div>
          <div className="flex justify-end gap-2">
            <Button
              type="button"
              variant="outline"
              onClick={() => {
                setPassword('')
                onClose()
              }}
            >
              Cancelar
            </Button>
            <Button type="submit" disabled={mutation.isPending} className="w-40">
              {mutation.isPending ? 'Verificando…' : 'Verificar'}
            </Button>
          </div>
        </form>
      </CardContent>
    </Card>
  )
}
