export interface CommandDisplayInput {
  type: string
  payload?: unknown
  appName?: string | null
  packageName?: string | null
}

function asRecord(value: unknown): Record<string, unknown> | null {
  if (!value || typeof value !== 'object' || Array.isArray(value)) return null
  return value as Record<string, unknown>
}

function pickString(obj: Record<string, unknown> | null, keys: string[]): string {
  if (!obj) return ''
  for (const k of keys) {
    const v = obj[k]
    if (typeof v === 'string' && v.trim()) return v.trim()
  }
  return ''
}

export function formatCommandTypeByName(
  type: string,
  opts?: { appName?: string | null; packageName?: string | null; versionName?: string | null }
): string {
  const appTarget = opts?.appName?.trim() || opts?.packageName?.trim() || ''
  const versionName = opts?.versionName?.trim() || ''

  switch (type) {
    case 'install_app':
      return appTarget ? `Instalación de ${appTarget}` : 'Instalación de aplicación'
    case 'uninstall_app':
      return appTarget ? `Desinstalación de ${appTarget}` : 'Desinstalación de aplicación'
    case 'update_watcher':
      return versionName ? `Actualizar MDM (v${versionName})` : 'Actualizar MDM'
    case 'sync_policy':
      return 'Sincronización desde consola'
    case 'force_checkin':
      return 'Forzar check-in'
    case 'locate':
      return 'Localizar dispositivo'
    case 'sync_contacts':
      return 'Sincronizar contactos'
    case 'lock':
      return 'Bloquear pantalla'
    case 'reboot':
      return 'Reiniciar dispositivo'
    case 'collect_diagnostics':
      return 'Recolectar diagnóstico'
    case 'unenroll':
      return 'Desvincular dispositivo'
    default:
      return type.replace(/[_-]+/g, ' ').replace(/\b\w/g, (c) => c.toUpperCase())
  }
}

export function formatCommandLabel(cmd: CommandDisplayInput): string {
  const payload = asRecord(cmd.payload)
  const appName = cmd.appName?.trim() || pickString(payload, ['appName', 'title'])
  const packageName = cmd.packageName?.trim() || pickString(payload, ['packageName', 'package'])
  const versionName = pickString(payload, ['versionName'])

  return formatCommandTypeByName(cmd.type, { appName, packageName, versionName })
}

export function getCommandStatusMeta(status: string): { label: string; className: string } {
  switch (status) {
    case 'pending':
      return {
        label: 'Pendiente',
        className: 'bg-amber-500/10 text-amber-700 border-amber-500/30 dark:text-amber-300',
      }
    case 'delivered':
    case 'sent':
    case 'running':
      return {
        label: 'En curso',
        className: 'bg-sky-500/10 text-sky-700 border-sky-500/30 dark:text-sky-300',
      }
    case 'ok':
      return {
        label: 'Completada',
        className: 'bg-green-500/10 text-green-700 border-green-500/30 dark:text-green-300',
      }
    case 'failed':
      return {
        label: 'Fallida',
        className: 'bg-destructive/10 text-destructive border-destructive/30',
      }
    case 'expired':
    case 'cancelled':
      return {
        label: 'Cancelada',
        className: 'bg-slate-200/70 text-slate-700 border-slate-300 dark:bg-slate-800 dark:text-slate-300 dark:border-slate-700',
      }
    default:
      return {
        label: status,
        className: 'bg-muted text-muted-foreground border-border',
      }
  }
}

export function extractCommandError(result: unknown): string | null {
  const rec = asRecord(result)
  if (!rec) return null
  const reason = pickString(rec, ['reason', 'error', 'message'])
  return reason || null
}
