import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { listDevices } from '@/api/client'
import {
  formatLaPaz,
  silenceLabel,
} from '@/lib/time'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input-badge'
import { StatusBadge } from '@/components/StatusBadge'
import { EmptyState } from '@/components/EmptyState'

const POLL_INTERVAL_MS = 20_000

export function DevicesList() {
  const [groupFilter, setGroupFilter] = useState('')
  const [search, setSearch] = useState('')

  const { data: devices = [], isLoading, error, refetch } = useQuery({
    queryKey: ['devices', groupFilter, search],
    queryFn: () =>
      listDevices({
        groupId: groupFilter || undefined,
        q: search || undefined,
      }),
    refetchInterval: POLL_INTERVAL_MS,
  })

  const groups = [...new Set(devices.map((d) => d.groupName))].sort()

  if (isLoading) {
    return (
      <div className="flex items-center justify-center h-64">
        <div className="flex flex-col items-center gap-2 animate-pulse">
          <div className="w-24 h-24 rounded-full bg-border"></div>
          <p className="text-muted-foreground">Cargando equipos…</p>
        </div>
      </div>
    )
  }

  if (error) {
    return (
      <div className="p-8 text-center">
        <p className="text-destructive">
          Error cargando equipos: {(error as Error).message}
        </p>
        <Button onClick={() => refetch()} className="mt-4">
          Reintentar
        </Button>
      </div>
    )
  }

  if (devices.length === 0) {
    return (
      <EmptyState
        title="No hay equipos"
        description="No se encontraron dispositivos en los grupos seleccionados."
      />
    )
  }

  return (
    <div className="space-y-6">
      <div className="flex flex-col lg:flex-row lg:items-center lg:justify-between gap-4">
        <div>
          <h1 className="text-2xl font-bold">Equipos</h1>
          <p className="text-muted-foreground">
            Listado de dispositivos enrolados. Actualización automática cada 20 s.
          </p>
        </div>
        <div className="flex flex-col lg:flex-row gap-4 w-full lg:w-auto">
          <div className="relative w-full lg:w-64">
            <Input
              placeholder="Buscar por nombre, modelo o hardware ID"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
            />
          </div>
          <select
            value={groupFilter}
            onChange={(e) => setGroupFilter(e.target.value)}
            className="bg-card border border-input rounded-md px-3 py-2 text-sm focus:outline-none focus:ring-2 focus:ring-ring"
          >
            <option value="">Todos los grupos</option>
            {groups.map((g) => (
              <option key={g} value={g}>
                {g}
              </option>
            ))}
          </select>
        </div>
      </div>

      <div className="overflow-x-auto border border-border rounded-xl">
        <table className="w-full text-left">
          <thead>
            <tr className="bg-muted/50 text-muted-foreground text-sm">
              <th className="px-4 py-3 font-medium">Nombre / Hardware</th>
              <th className="px-4 py-3 font-medium">Grupo</th>
              <th className="px-4 py-3 font-medium">Modelo</th>
              <th className="px-4 py-3 font-medium">Versión Watcher</th>
              <th className="px-4 py-3 font-medium">Política</th>
              <th className="px-4 py-3 font-medium">Estado</th>
              <th className="px-4 py-3 font-medium">
                Último check-in (La Paz)
              </th>
              <th className="px-4 py-3 font-medium">Silencio</th>
              <th className="px-4 py-3 font-medium text-right">Acciones</th>
            </tr>
          </thead>
          <tbody>
            {devices.map((device) => {
              const silence = silenceLabel(device.lastSeenAt)
              const isCritical = silence.level === 'critical'
              return (
                <tr
                  key={device.id}
                  className={`border-b border-border hover:bg-muted/30 transition-colors ${isCritical ? 'bg-destructive/10' : ''}`}
                >
                  <td className="px-4 py-3">
                    <Link
                      to={`/devices/${device.id}`}
                      className={`font-medium ${
                        isCritical ? 'text-destructive' : 'text-primary'
                      } hover:underline`}
                    >
                      {device.displayName || '(sin nombre)'}
                    </Link>
                    <br />
                    <span className="text-xs text-muted-foreground">
                      {device.hardwareId || '—'}
                    </span>
                  </td>
                  <td className="px-4 py-3 text-sm">{device.groupName}</td>
                  <td className="px-4 py-3 text-sm">
                    {device.manufacturer && device.model ? (
                      `${device.manufacturer} ${device.model}`
                    ) : (
                      device.model || '—'
                    )}
                  </td>
                  <td className="px-4 py-3 text-sm">
                    {device.watcherVersion || '—'}
                  </td>
                  <td className="px-4 py-3 text-sm">
                    {device.policyInSync ? (
                      <span className="text-green-700 bg-green/10 border border-green/20 rounded-full px-2 py-0.5">
                        Sincronizada
                      </span>
                    ) : (
                      <span className="text-amber-700 bg-amber/10 border border-amber/20 rounded-full px-2 py-0.5">
                        Desactualizada
                      </span>
                    )}
                  </td>
                  <td className="px-4 py-3 text-sm">
                    <StatusBadge
                      status={device.onlineNow ? 'online' : 'offline'}
                    />
                  </td>
                  <td className="px-4 py-3 text-sm">
                    {device.lastSeenAt ? formatLaPaz(device.lastSeenAt) : '—'}
                  </td>
                  <td className="px-4 py-3 text-sm">
                    <span
                      className={`font-medium ${
                        isCritical
                          ? 'text-destructive'
                          : silence.level === 'warn'
                            ? 'text-amber-700'
                            : 'text-green-700'
                      }`}
                    >
                      {silence.text}
                    </span>
                  </td>
                  <td className="px-4 py-3 text-right">
                    <Button size="sm" asChild>
                      <Link to={`/devices/${device.id}`}>Ver detalle</Link>
                    </Button>
                  </td>
                </tr>
              )
            })}
          </tbody>
        </table>
      </div>
    </div>
  )
}
