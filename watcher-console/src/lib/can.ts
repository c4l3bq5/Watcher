import type { AdminSession, Permission } from '@/api/schemas'

/**
 * Evalúa si una sesión tiene un permiso en un grupo dado.
 * Super admin => true siempre.
 * groupId '' => comprueba alcance global o cualquier grupo.
 */
export function can(session: AdminSession | null, permission: Permission, groupId = ''): boolean {
  if (!session) return false
  if (session.user.isSuperAdmin) return true

  return session.grants.some((g) => {
    if (g.permission !== permission) return false
    if (g.groupId === '' || groupId === '' || g.groupId === groupId) return true
    return false
  })
}

/**
 * Devuelve true si el usuario tiene alcance global para el permiso,
 * o la lista de grupos restringidos si no es global.
 */
export function allowedGroupIds(
  session: AdminSession | null,
  permission: Permission
): { global: boolean; groups: string[] } {
  if (!session) return { global: false, groups: [] }
  if (session.user.isSuperAdmin) return { global: true, groups: [] }

  const seen = new Set<string>()
  const groups: string[] = []

  for (const g of session.grants) {
    if (g.permission !== permission) continue
    if (g.groupId === '') return { global: true, groups: [] }
    if (!seen.has(g.groupId)) {
      seen.add(g.groupId)
      groups.push(g.groupId)
    }
  }

  return { global: false, groups }
}

export function isReauthActive(session: AdminSession | null): boolean {
  return session?.reauthActive ?? false
}

export function reauthWindowMs(): number {
  return 5 * 60 * 1000 // 5 min, sincronizado con ReauthWindow del backend
}
