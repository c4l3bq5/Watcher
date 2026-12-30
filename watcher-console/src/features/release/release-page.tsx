import { useMemo } from 'react'
import { useQuery } from '@tanstack/react-query'
import { CheckCircle2, PackageCheck, Rocket, Smartphone } from 'lucide-react'
import { getWatcherLatest, listDevices, listGroups } from '@/api/client'
import { formatLaPaz } from '@/lib/time'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { EmptyState } from '@/components/EmptyState'

export function ReleasePage() {
  const { data: latest, isLoading: loadingLatest } = useQuery({
    queryKey: ['watcher-latest'],
    queryFn: getWatcherLatest,
  })

  const { data: devices = [] } = useQuery({
    queryKey: ['devices'],
    queryFn: () => listDevices(),
  })

  const { data: groups = [] } = useQuery({
    queryKey: ['groups'],
    queryFn: listGroups,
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
    if (!latest?.versionName) return 0
    return devices.filter((d) => d.watcherVersion === latest.versionName).length
  }, [devices, latest])

  return (
    <div className="space-y-6">
      <div>
        <h1 className="text-2xl font-bold flex items-center gap-2">
          <Rocket className="w-6 h-6 text-primary" />
          Release y despliegues
        </h1>
        <p className="text-muted-foreground text-sm">
          Estado de la última versión publicada del agente WatcherMDM y adopción en la flota.
        </p>
      </div>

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
            ) : latest ? (
              <div className="space-y-1 text-sm">
                <p className="text-xl font-bold">{latest.versionName || '—'}</p>
                <p className="text-xs text-muted-foreground">
                  versionCode: {latest.versionCode ?? '—'} · minSdk: {latest.minSdk ?? '—'}
                </p>
                {latest.sha256 && (
                  <p className="text-xs font-mono text-muted-foreground truncate">
                    SHA-256: {latest.sha256}
                  </p>
                )}
                {latest.publishedAt && (
                  <p className="text-xs text-muted-foreground">
                    Publicada: {formatLaPaz(latest.publishedAt)}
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
            <p className="text-xl font-bold">{groups.length}</p>
            <p className="text-xs text-muted-foreground mt-1">
              {devices.filter((d) => d.onlineNow).length} equipos en línea ahora
            </p>
          </CardContent>
        </Card>
      </div>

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
    </div>
  )
}
