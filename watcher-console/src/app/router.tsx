import {
  BrowserRouter,
  Route,
  Routes,
  Navigate,
} from 'react-router-dom'
import { SessionProvider, useSession } from '@/app/session'
import { ReauthProvider } from '@/app/reauth-context'
import { Shell } from '@/app/shell'
import { Login } from '@/features/auth/login'
import { DevicesList } from '@/features/devices/devices-list'
import { DeviceDetail } from '@/features/devices/device-detail'
import { GroupsPage } from '@/features/groups/groups-page'
import { CatalogPage } from '@/features/catalog/catalog-page'
import { ReleasePage } from '@/features/release/release-page'
import { WallpapersPage } from '@/features/wallpapers/wallpapers-page'
import { EnrollmentPage } from '@/features/enrollment/enrollment-page'
import { ContactsPage } from '@/features/contacts/contacts-page'
import type { ReactNode } from 'react'

function AuthRoute({ children }: { children: ReactNode }) {
  const { session, isLoading } = useSession()
  if (isLoading) return null
  if (!session) return <Navigate to="/login" replace />
  return <>{children}</>
}

export function Router() {
  return (
    <SessionProvider>
      <ReauthProvider>
        <BrowserRouter>
          <Routes>
            <Route path="/login" element={<Login />} />
            <Route element={<AuthRoute><Shell /></AuthRoute>}>
              <Route index element={<Navigate to="/devices" replace />} />
              <Route path="devices" element={<DevicesList />} />
              <Route path="devices/:id" element={<DeviceDetail />} />
              <Route path="groups" element={<GroupsPage />} />
              <Route path="catalog" element={<CatalogPage />} />
              <Route path="release" element={<ReleasePage />} />
              <Route path="wallpapers" element={<WallpapersPage />} />
              <Route path="enrollment" element={<EnrollmentPage />} />
              <Route path="contacts" element={<ContactsPage />} />
            </Route>
            <Route path="*" element={<Navigate to="/devices" replace />} />
          </Routes>
        </BrowserRouter>
      </ReauthProvider>
    </SessionProvider>
  )
}
