import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  ArrowUpCircle,
  CheckCircle2,
  DownloadCloud,
  PackageCheck,
  Rocket,
  Smartphone,
} from 'lucide-react'
import {
  getReleasesStatus,
  getWatcherLatest,
  listDevices,
  promoteGroupRelease,
  updateGroupAgent,
} from '@/api/client'
import type { GroupReleaseStatus } from '@/api/schemas'
import { useSession } from '@/app/session'
import { useReauth } from '@/app/reauth-context'
import { can } from '@/lib/can'
import { formatLaPaz } from '@/lib/time'
import { ConfirmDialog } from '@/components/ConfirmDialog'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { EmptyState } from '@/components/EmptyState'

export function ReleasePage() {
  const qc = useQueryClient()
  const { session } = useSession()
  const { handleError } = useReauth()

  const [feedback, setFeedback] = useState<string | null>(null)
  const [confirmAction, setConfirmAction] = useState<{
    mode: 'update' | 'promote'
    group: GroupReleaseStatus
  } | null>(null)

  const { data: latest, isLoading: loadingLatest } = useQuery({
    queryKey: ['watcher-latest'],
    queryFn: getWatcherLatest,
  })

  const { data: devices = [] } = useQuery({
    queryKey: ['devices'],
    queryFn: () => listDevices(),
  })

  const { data: releaseStatus } = useQuery({
    queryKey: ['releases-status'],
    queryFn: getReleasesStatus,
  })

  const groupRows = releaseStatus?.groups || []
  const effectiveLatest = releaseStatus?.latest || latest

  const updateGroupMutation = useMutation({
    mutationFn: (groupId: string) => updateGroupAgent(groupId),
    onSuccess: (res) => {
      setFeedback(
        `Actualización a v${res.versionName} (${res.versionCode}): ${res.queued} encolados, ${res.skipped} omitidos de ${res.totalDevices} equipos.`
      )
      qc.invalidateQueries({ queryKey: ['releases-status'] })
      qc.invalidateQueries({ queryKey: ['devices'] })
    },
    onError: (err, groupId) => {
      if (!handleError(err, () => updateGroupMutation.mutate(groupId))) {
        setFeedback(`Error actualizando grupo: ${(err as Error).message}`)
      }
    },
  })

  const promoteMutation = useMutation({
    mutationFn: (groupId: string) => promoteGroupRelease(groupId),
    onSuccess: (res) => {
      setFeedback(
        `Versión v${res.versionName} (${res.versionCode}) promovida como objetivo del grupo (${res.queued} actualizaciones encoladas).`
      )
      qc.invalidateQueries({ queryKey: ['releases-status'] })
      qc.invalidateQueries({ queryKey: ['devices'] })
    },
    onError: (err, groupId) => {
      if (!handleError(err, () => promoteMutation.mutate(groupId))) {
        setFeedback(`Error promoviendo release: ${(err as Error).message}`)
      }
    },
  })

  const versionBreakdown = useMemo(() => {
    const counts = new Map<string, number>()
    for (const d of devices) {
      const v = d.watcherVersion || 'Sin reportar'
      counts.set(v, (counts.get(v) || 0) + 1)
    }
    return [...counts.entries()].sort((a, b) => b[1] - a[1])
  }, [devices])

  const upToDateCount = useMemo(() => {
    if (!effectiveLatest?.versionCode && !effectiveLatest?.versionName) return 0
    return devices.filter(
      (d) =>
        (effectiveLatest?.versionCode && (d.watcherVersionCode ?? 0) >= effectiveLatest.versionCode) ||
        (effectiveLatest?.versionName && d.watcherVersion === effectiveLatest.versionName)
    ).length
  }, [devices, effectiveLatest])

  return (
    <div className="space-y-6">
      <div>
        <h1 className="text-2xl font-bold flex items-center gap-2">
          <Rocket className="w-6 h-6 text-primary" />
          Release y despliegues
        </h1>
        <p className="text-muted-foreground text-sm">
          Estado deseado por grupo/canal, promoción manual y adopción de WatcherMDM en la flota.
        </p>
      </div>

      {feedback && (
        <div className="rounded-lg border border-primary/30 bg-primary/10 px-4 py-2 text-sm flex items-center justify-between">
          <span className="inline-flex items-center gap-2">
            <CheckCircle2 className="w-4 h-4 text-primary" />
            {feedback}
          </span>
          <button onClick={() => setFeedback(null)} className="text-xs text-muted-foreground">
            Cerrar
          </button>
        </div>
      )}

      <div className="grid grid-cols-1 md:grid-cols-3 gap-4">
        <Card>
          <CardHeader className="pb-2">
            <CardTitle className="text-sm flex items-center gap-2">
              <PackageCheck className="w-4 h-4 text-primary" />
              Última versión (watcher-latest.json)
            </CardTitle>
          </CardHeader>
          <CardContent>
            {loadingLatest ? (
              <p className="text-sm text-muted-foreground">Consultando…</p>
            ) : effectiveLatest ? (
              <div className="space-y-1 text-sm">
                <p className="text-xl font-bold">{effectiveLatest.versionName || '—'}</p>
                <p className="text-xs text-muted-foreground">
                  versionCode: {effectiveLatest.versionCode ?? '—'} · minSdk: {effectiveLatest.minSdk ?? '—'}
                </p>
                {effectiveLatest.sha256 && (
                  <p className="text-xs font-mono text-muted-foreground truncate">
                    SHA-256: {effectiveLatest.sha256}
                  </p>
                )}
                {effectiveLatest.publishedAt && (
                  <p className="text-xs text-muted-foreground">
                    Publicada: {formatLaPaz(effectiveLatest.publishedAt)}
                  </p>
                )}
              </div>
            ) : (
              <p className="text-sm text-muted-foreground">Sin release publicada aún.</p>
            )}
          </CardContent>
        </Card>

        <Card>
          <CardHeader className="pb-2">
            <CardTitle className="text-sm flex items-center gap-2">
              <CheckCircle2 className="w-4 h-4 text-primary" />
              Adopción en flota
            </CardTitle>
          </CardHeader>
          <CardContent>
            <p className="text-xl font-bold">
              {upToDateCount} / {devices.length}
            </p>
            <p className="text-xs text-muted-foreground mt-1">
              Equipos en la versión más reciente
            </p>
          </CardContent>
        </Card>

        <Card>
          <CardHeader className="pb-2">
            <CardTitle className="text-sm flex items-center gap-2">
              <Smartphone className="w-4 h-4 text-primary" />
              Grupos activos
            </CardTitle>
          </CardHeader>
          <CardContent>
            <p className="text-xl font-bold">{groupRows.length}</p>
            <p className="text-xs text-muted-foreground mt-1">
              {devices.filter((d) => d.onlineNow).length} equipos en línea ahora
            </p>
          </CardContent>
        </Card>
      </div>

      <Card>
        <CardHeader>
          <CardTitle className="text-base">Estado deseado por grupo y canal</CardTitle>
          <CardDescription>
            El CD actualiza únicamente el canal Piloto; los grupos estables requieren promoción manual.
          </CardDescription>
        </CardHeader>
        <CardContent className="p-0">
          {groupRows.length === 0 ? (
            <div className="p-6">
              <EmptyState title="Sin grupos" description="No hay grupos configurados." />
            </div>
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full text-left text-sm">
                <thead>
                  <tr className="bg-muted/50 text-muted-foreground text-xs">
                    <th className="px-4 py-2 font-medium">Grupo</th>
                    <th className="px-4 py-2 font-medium">Canal</th>
                    <th className="px-4 py-2 font-medium">Objetivo</th>
                    <th className="px-4 py-2 font-medium">Al día</th>
                    <th className="px-4 py-2 font-medium">Pendientes</th>
                    <th className="px-4 py-2 font-medium">Fallidos</th>
                    <th className="px-4 py-2 font-medium">Desactualizados</th>
                    <th className="px-4 py-2 font-medium text-right">Acciones</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-border">
                  {groupRows.map((g) => {
                    const allowed = can(session, 'devices.update_agent', g.groupId)
                    return (
                      <tr key={g.groupId} className="hover:bg-muted/20">
                        <td className="px-4 py-2.5 font-medium">{g.groupName}</td>
                        <td className="px-4 py-2.5 text-xs">
                          <span
                            className={`px-2 py-0.5 rounded-full border ${
                              g.releaseChannel === 'pilot'
                                ? 'bg-amber-500/10 text-amber-700 border-amber-500/30'
                                : 'bg-primary/10 text-primary border-primary/30'
                            }`}
                          >
                            {g.releaseChannel === 'pilot' ? 'Piloto' : 'Estable'}
                          </span>
                        </td>
                        <td className="px-4 py-2.5 text-xs font-mono">
                          {g.targetVersionCode > 0
                            ? `${g.targetVersionName || '—'} (${g.targetVersionCode})`
                            : 'Sin objetivo'}
                        </td>
                        <td className="px-4 py-2.5 text-xs text-green-700 font-medium">{g.upToDateCount}</td>
                        <td className="px-4 py-2.5 text-xs">{g.pendingCount}</td>
                        <td className="px-4 py-2.5 text-xs text-destructive font-medium">{g.failedCount}</td>
                        <td className="px-4 py-2.5 text-xs">{g.outdatedCount}</td>
                        <td className="px-4 py-2.5 text-right">
                          {allowed && (
                            <div className="inline-flex flex-wrap gap-2 justify-end">
                              <Button
                                size="sm"
                                variant="outline"
                                onClick={() => setConfirmAction({ mode: 'update', group: g })}
                                disabled={updateGroupMutation.isPending}
                                className="inline-flex items-center gap-1 text-xs"
                              >
                                <DownloadCloud className="w-3.5 h-3.5" />
                                Actualizar agente ahora
                              </Button>
                              {g.releaseChannel !== 'pilot' && (
                                <Button
                                  size="sm"
                                  onClick={() => setConfirmAction({ mode: 'promote', group: g })}
                                  disabled={promoteMutation.isPending}
                                  className="inline-flex items-center gap-1 text-xs"
                                >
                                  <ArrowUpCircle className="w-3.5 h-3.5" />
                                  Promover a estable
                                </Button>
                              )}
                            </div>
                          )}
                        </td>
                      </tr>
                    )
                  })}
                </tbody>
              </table>
            </div>
          )}
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle className="text-base">Distribución de versiones WatcherMDM</CardTitle>
          <CardDescription>Desglose por versión reportada en los check-ins.</CardDescription>
        </CardHeader>
        <CardContent>
          {versionBreakdown.length === 0 ? (
            <EmptyState title="Sin datos de flota" description="No hay equipos enrolados aún." />
          ) : (
            <div className="space-y-3">
              {versionBreakdown.map(([ver, count]) => {
                const pct = devices.length > 0 ? Math.round((count / devices.length) * 100) : 0
                return (
                  <div key={ver} className="space-y-1">
                    <div className="flex justify-between text-sm">
                      <span className="font-mono">{ver}</span>
                      <span className="text-muted-foreground">
                        {count} equipos ({pct}%)
                      </span>
                    </div>
                    <div className="h-2 rounded-full bg-muted overflow-hidden">
                      <div className="h-full bg-primary rounded-full" style={{ width: `${pct}%` }} />
                    </div>
                  </div>
                )
              })}
            </div>
          )}
        </CardContent>
      </Card>

      {confirmAction && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/70 p-4">
          <ConfirmDialog
            open={!!confirmAction}
            onOpenChange={(open) => {
              if (!open) setConfirmAction(null)
            }}
            title={
              confirmAction.mode === 'promote'
                ? 'Promover versión a grupo estable'
                : 'Actualizar agente en grupo'
            }
            description={
              confirmAction.mode === 'promote'
                ? `Se fijará la versión vigente (${effectiveLatest?.versionName || 'última'}) como versión objetivo de "${confirmAction.group.groupName}" y se notificará a sus equipos.`
                : `Se encolará update_watcher con la última versión publicada para los equipos desactualizados de "${confirmAction.group.groupName}".`
            }
            confirmLabel={confirmAction.mode === 'promote' ? 'Promover versión' : 'Actualizar grupo'}
            onConfirm={() => {
              const targetId = confirmAction.group.groupId
              if (confirmAction.mode === 'promote') {
                promoteMutation.mutate(targetId)
              } else {
                updateGroupMutation.mutate(targetId)
              }
            }}
          />
        </div>
      )}
    </div>
  )
}
