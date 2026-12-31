import { Badge } from '@/components/ui/input-badge'
import { silenceLabel } from '@/lib/time'

export interface StatusBadgeProps {
  status: 'online' | 'offline' | 'unenrolling' | 'unenrolled' | 'unknown'
  label?: string
}

export function StatusBadge({ status, label }: StatusBadgeProps) {
  const variants: Record<string, { bg: string; text: string; dot: string; defaultLabel: string }> = {
    online: { bg: 'bg-green-500/10 border-green-500/30', text: 'text-green-700 dark:text-green-300', dot: 'bg-green-500', defaultLabel: 'En línea' },
    offline: { bg: 'bg-amber-500/10 border-amber-500/30', text: 'text-amber-700 dark:text-amber-300', dot: 'bg-amber-500', defaultLabel: 'Fuera de línea' },
    unenrolling: { bg: 'bg-slate-200/70 border-amber-400/50 dark:bg-slate-800/80', text: 'text-slate-700 dark:text-slate-200', dot: 'bg-amber-400', defaultLabel: 'Desvinculando…' },
    unenrolled: { bg: 'bg-slate-200/80 border-slate-300 dark:bg-slate-800 dark:border-slate-700', text: 'text-slate-600 dark:text-slate-300', dot: 'bg-slate-500', defaultLabel: 'Desvinculado' },
    unknown: { bg: 'bg-slate-200/60 border-slate-300', text: 'text-slate-700', dot: 'bg-slate-400', defaultLabel: 'Desconocido' },
  }

  const v = variants[status] || variants.unknown
  const text = label || v.defaultLabel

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
