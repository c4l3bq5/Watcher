import { useParams } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { getDeviceDetail } from '@/api/client'
import {
  formatLaPaz,
  silenceLabel,
} from '@/lib/time'
import { StatusBadge, PolicySyncBadge } from '@/components/StatusBadge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { EmptyState } from '@/components/EmptyState'

const POLL_INTERVAL_MS = 10_000

export function DeviceDetail() {
  const { id } = useParams<{ id: string }>()

  const { data: device, isLoading, error, refetch } = useQuery({
    queryKey: ['device', id],
    queryFn: () => getDeviceDetail(id!),
    enabled: !!id,
    refetchInterval: POLL_INTERVAL_MS,
  })

  if (isLoading) {
    return (
      <div className="flex items-center justify-center h-64">
        <p className="text-muted-foreground animate-pulse">Cargando detalle del equipo…</p>
      </div>
    )
  }

  if (error || !device) {
    return (
      <div className="p-8 text-center">
        <p className="text-destructive">
          Error cargando el equipo: {(error as Error)?.message || 'No encontrado'}
        </p>
        <Button onClick={() => refetch()} className="mt-4">Reintentar</Button>
      </div>
    )
  }

  const silence = silenceLabel(device.lastSeenAt)

  return (
    <div className="space-y-6">
      {/* Encabezado */}
      <div className="flex flex-col lg:flex-row lg:items-start lg:justify-between gap-4">
        <div>
          <h1 className="text-2xl font-bold">{device.displayName || '(sin nombre)'}</h1>
          <p className="text-muted-foreground">
            {device.hardwareId ? `Hardware ID: ${device.hardwareId}` : '—'}
          </p>
        </div>
        <div className="flex gap-2">
          <Button asChild>
            <a href="/devices">← Volver a equipos</a>
          </Button>
        </div>
      </div>

      {/* Tarjetas resumen */}
      <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-4 gap-4">
        <Card className="p-4">
          <CardHeader>
            <CardTitle className="text-sm">Estado</CardTitle>
            <CardDescription className="text-xs">
              Último check-in
            </CardDescription>
          </CardHeader>
          <CardContent>
            <StatusBadge status={device.onlineNow ? 'online' : 'offline'} />
            <p className="text-sm text-muted-foreground mt-1">
              {device.lastSeenAt ? formatLaPaz(device.lastSeenAt) : '—'}
            </p>
            <p className="text-xs font-medium mt-2">
              {silence.text}
            </p>
          </CardContent>
        </Card>

        <Card className="p-4">
          <CardHeader>
            <CardTitle className="text-sm">Grupo</CardTitle>
          </CardHeader>
          <CardContent>
            <p className="text-sm font-medium">{device.groupName}</p>
          </CardContent>
        </Card>

        <Card className="p-4">
          <CardHeader>
            <CardTitle className="text-sm">Versión WatcherMDM</CardTitle>
          </CardHeader>
          <CardContent>
            <p className="text-sm font-medium">
              {device.watcherVersion || '—'}
            </p>
          </CardContent>
        </Card>

        <Card className="p-4">
          <CardHeader>
            <CardTitle className="text-sm">Política</CardTitle>
          </CardHeader>
          <CardContent>
            <PolicySyncBadge inSync={device.policyInSync} />
          </CardContent>
        </Card>
      </div>

      {/* Pestañas */}
      <div className="flex gap-4 border-b border-border pb-2">
        <button className="border-b-2 border-primary text-primary pb-2 text-sm font-medium">Resumen</button>
        <button className="text-muted-foreground hover:text-foreground py-2 text-sm font-medium">Apps instaladas</button>
        <button className="text-muted-foreground hover:text-foreground py-2 text-sm font-medium">Órdenes / Historial</button>
      </div>

      {/* Contenido de pestaña activa (Resumen) */}
      <div className="grid grid-cols-1 lg:grid-cols-3 gap-6">
        <div className="lg:col-span-2">
          <Card>
            <CardHeader>
              <CardTitle>Información del equipo</CardTitle>
            </CardHeader>
            <CardContent className="space-y-3">
              <div className="grid grid-cols-2 gap-4 text-sm">
                <div>
                  <p className="text-muted-foreground text-xs">Nombre</p>
                  <p className="font-medium">{device.displayName || '—'}</p>
                </div>
                <div>
                  <p className="text-muted-foreground text-xs">Hardware ID</p>
                  <p className="font-medium">{device.hardwareId || '—'}</p>
                </div>
                <div>
                  <p className="text-muted-foreground text-xs">Fabricante</p>
                  <p className="font-medium">{device.manufacturer || '—'}</p>
                </div>
                <div>
                  <p className="text-muted-foreground text-xs">Modelo</p>
                  <p className="font-medium">{device.model || '—'}</p>
                </div>
                <div>
                  <p className="text-muted-foreground text-xs">SDK</p>
                  <p className="font-medium">{device.sdk?.toString() || '—'}</p>
                </div>
                <div>
                  <p className="text-muted-foreground text-xs">Modo</p>
                  <p className="font-medium">{device.mode}</p>
                </div>
                <div>
                  <p className="text-muted-foreground text-xs">Device Owner</p>
                  <p className="font-medium">
                    {device.isDeviceOwner ? 'Sí' : 'No'}
                  </p>
                </div>
                <div>
                  <p className="text-muted-foreground text-xs">Batería</p>
                  <p className="font-medium">
                    {device.batteryLevel !== null && device.batteryLevel !== undefined
                      ? device.batteryLevel + '%'
                      : '—'}
                  </p>
                </div>
              </div>
              <div className="border-t border-border pt-3 mt-2">
                <p className="text-muted-foreground text-xs">ABIs</p>
                <p className="font-medium">
                  {device.abis.length > 0 ? device.abis.join(', ') : '—'}
                </p>
              </div>
              <div className="border-t border-border pt-3 mt-2">
                <p className="text-muted-foreground text-xs">Hash de política aplicada</p>
                <p className="font-medium text-xs truncate max-w-full">
                  {device.appliedPolicyHash || '—'}
                </p>
              </div>
              <div className="border-t border-border pt-3 mt-2">
                <p className="text-muted-foreground text-xs">Fecha de enrolamiento</p>
                <p className="font-medium">{formatLaPaz(device.enrolledAt)}</p>
              </div>
            </CardContent>
          </Card>
        </div>

        <div className="lg:col-span-1">
          <Card>
            <CardHeader>
              <CardTitle>Ubicación más reciente</CardTitle>
            </CardHeader>
            <CardContent>
              {device.latestLocation ? (
                <div className="space-y-3 text-sm">
                  <div>
                    <p className="text-muted-foreground text-xs">Latitud</p>
                    <p className="font-medium">{device.latestLocation.lat.toFixed(6)}</p>
                  </div>
                  <div>
                    <p className="text-muted-foreground text-xs">Longitud</p>
                    <p className="font-medium">{device.latestLocation.lon.toFixed(6)}</p>
                  </div>
                  <div>
                    <p className="text-muted-foreground text-xs">Registrada (La Paz)</p>
                    <p className="font-medium">{formatLaPaz(device.latestLocation.recordedAt)}</p>
                  </div>
                  <div>
                    <p className="text-muted-foreground text-xs">Batería</p>
                    <p className="font-medium">
                      {device.latestLocation.battery !== null && device.latestLocation.battery !== undefined
                        ? device.latestLocation.battery + '%'
                        : '—'}
                    </p>
                  </div>
                </div>
              ) : (
                <EmptyState title="Sin ubicación" description="El equipo no ha reportado ubicación." />
              )}
            </CardContent>
          </Card>
        </div>
      </div>
    </div>
  )
}
