import { NavLink, Outlet, useNavigate } from 'react-router-dom'
import { can } from '@/lib/can'
import { logout } from '@/api/client'
import { useSession } from '@/app/session'

const navItems = [
  { path: '/devices', label: 'Equipos', icon: '📱', permission: 'devices.read', groupId: '' },
  { path: '/groups', label: 'Grupos y política', icon: '👥', permission: 'groups.read', groupId: '' },
  { path: '/catalog', label: 'Catálogo APK', icon: '📦', permission: 'catalog.read', groupId: '' },
  { path: '/release', label: 'Release y despliegues', icon: '🚀', permission: 'deployments.create', groupId: '' },
  { path: '/wallpapers', label: 'Fondos de pantalla', icon: '🖼️', permission: 'content.read', groupId: '' },
  { path: '/enrollment', label: 'Enrolamiento QR', icon: '🔐', permission: 'enrollment.create', groupId: '' },
  { path: '/contacts', label: 'Contactos y enlaces', icon: '📇', permission: 'contacts.read', groupId: '' },
  { path: '/audit', label: 'Auditoría', icon: '📋', permission: 'audit.read', groupId: '' },
  { path: '/users', label: 'Usuarios y roles', icon: '👤', permission: 'users.read', groupId: '' },
]

export function Shell() {
  const navigate = useNavigate()
  const { session } = useSession()

  const handleLogout = async () => {
    try {
      await logout()
    } catch {
      // Ignorar errores de red al cerrar sesión
    }
    navigate('/login', { replace: true })
  }

  return (
    <div className="flex h-screen bg-background text-foreground">
      <aside className="hidden lg:flex lg:w-64 flex-col border-r border-border bg-card">
        <div className="flex items-center justify-between h-12 px-4 shrink-0">
          <span className="font-bold text-lg tracking-tight">Watcher</span>
        </div>
        <nav className="flex-1 overflow-y-auto space-y-1 px-2">
          {navItems.map((item) => {
            const allowed = can(session, item.permission, item.groupId)
            if (!allowed) return null
            return (
              <NavLink
                key={item.path}
                to={item.path}
                className={({ isActive: _isActive }: { isActive: boolean }) =>
                  `flex items-center gap-3 px-3 py-2 text-sm rounded-md transition-colors ${
                    _isActive
                      ? 'bg-primary text-primary-foreground'
                      : 'text-foreground hover:bg-accent'
                  }`
                }
              >
                <span>{item.icon}</span>
                <span>{item.label}</span>
              </NavLink>
            )
          })}
        </nav>
        <div className="p-4 border-t border-border">
          <button
            onClick={handleLogout}
            className="w-full flex items-center gap-3 px-3 py-2 text-sm rounded-md text-destructive hover:bg-destructive/10"
          >
            🚪 Cerrar sesión
          </button>
        </div>
      </aside>

      <div className="flex-1 flex flex-col min-w-0">
        <header className="h-12 border-b border-border bg-background flex items-center justify-between px-4 shrink-0">
          <div className="flex items-center gap-2 lg:hidden">
            <button className="p-1 text-muted-foreground hover:text-foreground" aria-label="Menú">
              ☰
            </button>
          </div>
          <span className="text-lg font-semibold hidden sm:block">
            Watcher MDM Consola
          </span>
          <div className="flex items-center gap-3">
            <span className="hidden sm:block text-sm text-muted-foreground">
              {session?.user?.displayName || session?.user?.username || 'Usuario'}
            </span>
            {session?.user?.isSuperAdmin && (
              <span className="text-xs bg-amber/10 text-amber-700 rounded-full px-2 py-0.5 border border-amber/20">
                Super admin
              </span>
            )}
          </div>
        </header>
        <main className="flex-1 overflow-y-auto p-4">
          <Outlet />
        </main>
      </div>
    </div>
  )
}
