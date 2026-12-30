const LA_PAZ_TZ = 'America/La_Paz'

/**
 * Formatea una fecha ISO/UTC en zona horaria America/La_Paz.
 * Devuelve string legible: "dd/MM/yyyy HH:mm" + zona.
 */
export function formatLaPaz(isoString: string | null | undefined): string {
  if (!isoString) return '—'
  try {
    const d = new Date(isoString)
    if (isNaN(d.getTime())) return '—'
    return d.toLocaleString('es-BO', {
      timeZone: LA_PAZ_TZ,
      day: '2-digit',
      month: '2-digit',
      year: 'numeric',
      hour: '2-digit',
      minute: '2-digit',
    })
  } catch {
    return '—'
  }
}

/**
 * Formatea fecha corta (solo día/mes/año) en La Paz.
 */
export function formatLaPazDate(isoString: string | null | undefined): string {
  if (!isoString) return '—'
  try {
    const d = new Date(isoString)
    if (isNaN(d.getTime())) return '—'
    return d.toLocaleDateString('es-BO', {
      timeZone: LA_PAZ_TZ,
      day: '2-digit',
      month: '2-digit',
      year: 'numeric',
    })
  } catch {
    return '—'
  }
}

/**
 * Devuelve true si la fecha está en silencio (sin check-in) más de las horas dadas.
 */
export function isSilentSince(
  lastSeenAt: string | null | undefined,
  hours: number
): boolean {
  if (!lastSeenAt) return false
  try {
    const d = new Date(lastSeenAt)
    if (isNaN(d.getTime())) return false
    const diffMs = Date.now() - d.getTime()
    return diffMs > hours * 60 * 60 * 1000
  } catch {
    return false
  }
}

/**
 * Devuelve una etiqueta visual de estado de silencio.
 */
export function silenceLabel(
  lastSeenAt: string | null | undefined
): { level: 'ok' | 'warn' | 'critical'; text: string } {
  if (!lastSeenAt) {
    return { level: 'critical', text: 'Sin check-in registrado' }
  }
  if (isSilentSince(lastSeenAt, 48)) {
    return { level: 'critical', text: 'Silencio > 48 h' }
  }
  if (isSilentSince(lastSeenAt, 12)) {
    return { level: 'warn', text: 'Silencio > 12 h' }
  }
  return { level: 'ok', text: 'Activo' }
}

/**
 * Convierte una fecha UTC a string ISO manteniendo zona La Paz para mostrar.
 */
export function toLaPazISO(isoString: string | null | undefined): string | null {
  if (!isoString) return null
  try {
    const d = new Date(isoString)
    if (isNaN(d.getTime())) return null
    return d.toLocaleString('es-BO', {
      timeZone: LA_PAZ_TZ,
      year: 'numeric',
      month: '2-digit',
      day: '2-digit',
      hour: '2-digit',
      minute: '2-digit',
      second: '2-digit',
      hour12: false,
    })
  } catch {
    return null
  }
}

export { LA_PAZ_TZ }
