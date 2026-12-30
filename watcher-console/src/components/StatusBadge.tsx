import { Badge } from '@/components/ui/input-badge'
import { silenceLabel } from '@/lib/time'

export interface StatusBadgeProps {
  status: 'online' | 'offline' | 'unknown'
  label?: string
}

export function StatusBadge({ status, label }: StatusBadgeProps) {
  const variants: Record<string, { bg: string; text: string; dot: string }> = {
    online: { bg: 'bg-green/10', text: 'text-green-700', dot: 'bg-green-500' },
    offline: { bg: 'bg-amber/10', text: 'text-amber-700', dot: 'bg-amber-500' },
    unknown: { bg: 'bg-slate/10', text: 'text-slate-700', dot: 'bg-slate-400' },
  }

  const v = variants[status] || variants.unknown
  const text = label || (status === 'online' ? 'En línea' : status === 'offline' ? 'Fuera de línea' : 'Desconocido')

  return (
    <Badge className={`${v.bg} ${v.text}`}>
      <span className={`mr-1.5 inline-block w-1.5 h-1.5 rounded-full ${v.dot}`}></span>
      {text}
    </Badge>
  )
}

export interface PolicySyncBadgeProps {
  inSync: boolean
}

export function PolicySyncBadge({ inSync }: PolicySyncBadgeProps) {
  return (
    <Badge
      className={inSync
        ? 'bg-green/10 text-green-700 border-green/20'
        : 'bg-amber/10 text-amber-700 border-amber/20'}
    >
      {inSync ? 'Política sincronizada' : 'Política desactualizada'}
    </Badge>
  )
}

export interface SilenceBadgeProps {
  lastSeenAt: string | null | undefined
}

export function SilenceBadge({ lastSeenAt }: SilenceBadgeProps) {
  const { level, text } = silenceLabel(lastSeenAt)

  const variants: Record<string, string> = {
    ok: 'bg-green/10 text-green-700 border-green/20',
    warn: 'bg-amber/10 text-amber-700 border-amber/20',
    critical: 'bg-destructive/10 text-destructive border-destructive/20',
  }

  return <Badge className={variants[level]}>{text}</Badge>
}
