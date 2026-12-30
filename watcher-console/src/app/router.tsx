import {
  BrowserRouter,
  Route,
  Routes,
  Navigate,
} from 'react-router-dom'
import { SessionProvider, useSession } from '@/app/session'
import { Shell } from '@/app/shell'
import { Login } from '@/features/auth/login'
import { DevicesList } from '@/features/devices/devices-list'
import { DeviceDetail } from '@/features/devices/device-detail'
import type { ReactNode } from 'react'

function Placeholder({ title }: { title: string }) {
  return (
    <div className="p-8">
      <h1 className="text-xl font-semibold">{title}</h1>
      <p className="text-muted-foreground mt-2">
        Próxima rebanada — en desarrollo.
      </p>
    </div>
  )
}

function AuthRoute({ children }: { children: ReactNode }) {
  const { session, isLoading } = useSession()
  if (isLoading) return null
  if (!session) return <Navigate to="/login" replace />
  return <>{children}</>
}

function ReauthGuard({ children }: { children: ReactNode }) {
  const { session } = useSession()
  if (!session) return <Navigate to="/login" replace />
  if (!session.reauthActive) {
    return <Navigate to="/reauth" replace />
  }
  return <>{children}</>
}

export function Router() {
  return (
    <SessionProvider>
      <BrowserRouter>
        <Routes>
          <Route path="/login" element={<Login />} />
          <Route path="/reauth" element={<Placeholder title="Reautenticación requerida" />} />
          <Route element={<AuthRoute><Shell /></AuthRoute>}>
            <Route index element={<Navigate to="/devices" replace />} />
            <Route path="devices" element={<DevicesList />} />
            <Route path="devices/:id" element={<DeviceDetail />} />
            <Route path="groups" element={<ReauthGuard><Placeholder title="Grupos y políticas" /></ReauthGuard>} />
            <Route path="catalog" element={<ReauthGuard><Placeholder title="Catálogo de aplicaciones" /></ReauthGuard>} />
            <Route path="release" element={<ReauthGuard><Placeholder title="Despliegues y release" /></ReauthGuard>} />
            <Route path="wallpapers" element={<ReauthGuard><Placeholder title="Fondos de pantalla" /></ReauthGuard>} />
            <Route path="enrollment" element={<ReauthGuard><Placeholder title="Enrolamiento QR" /></ReauthGuard>} />
            <Route path="contacts" element={<ReauthGuard><Placeholder title="Contactos y enlaces" /></ReauthGuard>} />
            <Route path="audit" element={<ReauthGuard><Placeholder title="Auditoría" /></ReauthGuard>} />
            <Route path="users" element={<ReauthGuard><Placeholder title="Usuarios y roles" /></ReauthGuard>} />
          </Route>
          <Route path="*" element={<Navigate to="/devices" replace />} />
        </Routes>
      </BrowserRouter>
    </SessionProvider>
  )
}
