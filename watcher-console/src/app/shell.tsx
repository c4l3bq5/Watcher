import { useState } from 'react'
import { NavLink, Outlet, useNavigate } from 'react-router-dom'
import {
  Smartphone,
  FolderTree,
  Package,
  Rocket,
  Image as ImageIcon,
  QrCode,
  Contact,
  LogOut,
  Menu,
  X,
  Shield,
} from 'lucide-react'
import { can } from '@/lib/can'
import { logout } from '@/api/client'
import { useSession } from '@/app/session'

const navItems = [
  { path: '/devices', label: 'Equipos', icon: Smartphone, permission: 'devices.read', groupId: '' },
  { path: '/groups', label: 'Grupos y políticas', icon: FolderTree, permission: 'groups.read', groupId: '' },
  { path: '/catalog', label: 'Catálogo de apps', icon: Package, permission: 'catalog.read', groupId: '' },
  { path: '/release', label: 'Release y despliegues', icon: Rocket, permission: 'deployments.create', groupId: '' },
  { path: '/wallpapers', label: 'Fondos de pantalla', icon: ImageIcon, permission: 'content.read', groupId: '' },
  { path: '/enrollment', label: 'Enrolamiento QR', icon: QrCode, permission: 'enrollment.create', groupId: '' },
  { path: '/contacts', label: 'Contactos y enlaces', icon: Contact, permission: 'contacts.read', groupId: '' },
]

export function Shell() {
  const navigate = useNavigate()
  const { session } = useSession()
  const [mobileOpen, setMobileOpen] = useState(false)

  const handleLogout = async () => {
    try {
      await logout()
    } catch {
      // Ignorar errores de red al cerrar sesión
    }
    navigate('/login', { replace: true })
  }

  const navContent = (
    <>
      <div className="flex items-center justify-between h-12 px-4 shrink-0 border-b border-border">
        <div className="flex items-center gap-2">
          <Shield className="w-5 h-5 text-primary" />
          <span className="font-bold text-lg tracking-tight">Watcher</span>
        </div>
        <button
          onClick={() => setMobileOpen(false)}
          className="lg:hidden p-1 text-muted-foreground hover:text-foreground"
          aria-label="Cerrar menú"
        >
          <X className="w-5 h-5" />
        </button>
      </div>
      <nav className="flex-1 overflow-y-auto space-y-1 px-2 py-3">
        {navItems.map((item) => {
          const allowed = can(session, item.permission, item.groupId)
          if (!allowed) return null
          const Icon = item.icon
          return (
            <NavLink
              key={item.path}
              to={item.path}
              onClick={() => setMobileOpen(false)}
              className={({ isActive }: { isActive: boolean }) =>
                `flex items-center gap-3 px-3 py-2 text-sm rounded-md transition-colors ${
                  isActive
                    ? 'bg-primary text-primary-foreground font-medium'
                    : 'text-foreground hover:bg-accent'
                }`
              }
            >
              <Icon className="w-4 h-4 shrink-0" />
              <span>{item.label}</span>
            </NavLink>
          )
        })}
      </nav>
      <div className="p-4 border-t border-border">
        <button
          onClick={handleLogout}
          className="w-full flex items-center gap-3 px-3 py-2 text-sm rounded-md text-destructive hover:bg-destructive/10 transition-colors"
        >
          <LogOut className="w-4 h-4 shrink-0" />
          <span>Cerrar sesión</span>
        </button>
      </div>
    </>
  )

  return (
    <div className="flex h-screen bg-background text-foreground">
      <aside className="hidden lg:flex lg:w-64 flex-col border-r border-border bg-card">
        {navContent}
      </aside>

      {mobileOpen && (
        <div className="fixed inset-0 z-50 lg:hidden flex">
          <div
            className="fixed inset-0 bg-black/60"
            onClick={() => setMobileOpen(false)}
          />
          <aside className="relative z-10 w-64 flex flex-col border-r border-border bg-card h-full">
            {navContent}
          </aside>
        </div>
      )}

      <div className="flex-1 flex flex-col min-w-0">
        <header className="h-12 border-b border-border bg-background flex items-center justify-between px-4 shrink-0">
          <div className="flex items-center gap-2 lg:hidden">
            <button
              onClick={() => setMobileOpen(true)}
              className="p-1 text-muted-foreground hover:text-foreground"
              aria-label="Menú"
            >
              <Menu className="w-5 h-5" />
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
        <main className="flex-1 overflow-y-auto p-4 md:p-6">
          <Outlet />
        </main>
      </div>
    </div>
  )
}
