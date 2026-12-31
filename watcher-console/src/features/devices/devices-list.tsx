import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { Battery, RefreshCw, Search, Smartphone, User } from 'lucide-react'
import { listDevices, listGroups } from '@/api/client'
import { formatLaPaz, silenceLabel } from '@/lib/time'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input-badge'
import { StatusBadge } from '@/components/StatusBadge'
import { EmptyState } from '@/components/EmptyState'

const POLL_INTERVAL_MS = 20_000

type EnrollmentFilter = 'all' | 'enrolled' | 'unenrolled'

export function DevicesList() {
  const [groupFilter, setGroupFilter] = useState('')
  const [search, setSearch] = useState('')
  const [enrollmentFilter, setEnrollmentFilter] = useState<EnrollmentFilter>('all')

  const { data: groups = [] } = useQuery({
    queryKey: ['groups'],
    queryFn: listGroups,
  })

  const { data: devices = [], isLoading, error, refetch, isFetching } = useQuery({
    queryKey: ['devices', groupFilter, search],
    queryFn: () =>
      listDevices({
        groupId: groupFilter || undefined,
        q: search || undefined,
      }),
    refetchInterval: POLL_INTERVAL_MS,
  })

  const filteredDevices = devices.filter((device) => {
    const status = device.enrollmentStatus || 'enrolled'
    if (enrollmentFilter === 'enrolled') return status !== 'unenrolled'
    if (enrollmentFilter === 'unenrolled') return status === 'unenrolled'
    return true
  })

  const enrolledCount = devices.filter((d) => (d.enrollmentStatus || 'enrolled') !== 'unenrolled').length
  const unenrolledCount = devices.length - enrolledCount

  return (
    <div className="space-y-6">
      <div className="flex flex-col lg:flex-row lg:items-center lg:justify-between gap-4">
        <div>
          <h1 className="text-2xl font-bold flex items-center gap-2">
            <Smartphone className="w-6 h-6 text-primary" />
            Equipos
          </h1>
          <p className="text-muted-foreground text-sm">
            Listado de dispositivos enrolados y desvinculados. Actualización automática cada 20 s.
          </p>
        </div>
        <div className="flex flex-col sm:flex-row flex-wrap gap-3 w-full lg:w-auto">
          <div className="relative w-full sm:w-64">
            <Search className="w-4 h-4 text-muted-foreground absolute left-3 top-1/2 -translate-y-1/2" />
            <Input
              className="pl-9"
              placeholder="Buscar nombre, modelo o ID..."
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
              <option key={g.id} value={g.id}>
                {g.name}
              </option>
            ))}
          </select>
          <div className="inline-flex rounded-md border border-input bg-card p-0.5 text-xs">
            <button
              type="button"
              onClick={() => setEnrollmentFilter('all')}
              className={`px-2.5 py-1.5 rounded transition-colors ${
                enrollmentFilter === 'all'
                  ? 'bg-primary text-primary-foreground font-medium'
                  : 'text-muted-foreground hover:text-foreground'
              }`}
            >
              Todos ({devices.length})
            </button>
            <button
              type="button"
              onClick={() => setEnrollmentFilter('enrolled')}
              className={`px-2.5 py-1.5 rounded transition-colors ${
                enrollmentFilter === 'enrolled'
                  ? 'bg-primary text-primary-foreground font-medium'
                  : 'text-muted-foreground hover:text-foreground'
              }`}
            >
              Enrolados ({enrolledCount})
            </button>
            <button
              type="button"
              onClick={() => setEnrollmentFilter('unenrolled')}
              className={`px-2.5 py-1.5 rounded transition-colors ${
                enrollmentFilter === 'unenrolled'
                  ? 'bg-slate-600 text-white font-medium'
                  : 'text-muted-foreground hover:text-foreground'
              }`}
            >
              Desvinculados ({unenrolledCount})
            </button>
          </div>
          <Button
            variant="outline"
            size="sm"
            onClick={() => refetch()}
            disabled={isFetching}
            className="inline-flex items-center gap-2"
          >
            <RefreshCw className={`w-4 h-4 ${isFetching ? 'animate-spin' : ''}`} />
            Actualizar
          </Button>
        </div>
      </div>

      {isLoading ? (
        <div className="flex items-center justify-center h-64">
          <p className="text-muted-foreground animate-pulse">Cargando equipos…</p>
        </div>
      ) : error ? (
        <div className="p-8 text-center border border-destructive/30 rounded-xl bg-destructive/5">
          <p className="text-destructive">
            Error cargando equipos: {(error as Error).message}
          </p>
          <Button onClick={() => refetch()} className="mt-4">
            Reintentar
          </Button>
        </div>
      ) : filteredDevices.length === 0 ? (
        <EmptyState
          icon={<Smartphone className="w-10 h-10 text-muted-foreground" />}
          title="No hay equipos"
          description="No se encontraron dispositivos con los filtros actuales."
        />
      ) : (
        <div className="overflow-x-auto border border-border rounded-xl bg-card">
          <table className="w-full text-left">
            <thead>
              <tr className="bg-muted/50 text-muted-foreground text-xs uppercase tracking-wider">
                <th className="px-4 py-3 font-medium">Equipo / Usuario</th>
                <th className="px-4 py-3 font-medium">Grupo</th>
                <th className="px-4 py-3 font-medium">Modelo</th>
                <th className="px-4 py-3 font-medium">Batería</th>
                <th className="px-4 py-3 font-medium">Watcher</th>
                <th className="px-4 py-3 font-medium">Política</th>
                <th className="px-4 py-3 font-medium">Estado</th>
                <th className="px-4 py-3 font-medium">Último check-in</th>
                <th className="px-4 py-3 font-medium text-right">Acciones</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-border">
              {filteredDevices.map((device) => {
                const enrollStatus = device.enrollmentStatus || 'enrolled'
                const isUnenrolled = enrollStatus === 'unenrolled'
                const isUnenrolling = enrollStatus === 'unenrolling'
                const silence = silenceLabel(device.lastSeenAt)
                const isCritical = !isUnenrolled && !isUnenrolling && !device.onlineNow && silence.level === 'critical'
                const badgeStatus = isUnenrolled
                  ? 'unenrolled'
                  : isUnenrolling
                    ? 'unenrolling'
                    : device.onlineNow
                      ? 'online'
                      : 'offline'

                return (
                  <tr
                    key={device.id}
                    className={`hover:bg-muted/30 transition-colors ${
                      isUnenrolled
                        ? 'bg-slate-500/5 opacity-80'
                        : isCritical
                          ? 'bg-destructive/5'
                          : ''
                    }`}
                  >
                    <td className="px-4 py-3">
                      <Link
                        to={`/devices/${device.id}`}
                        className={`font-medium hover:underline ${
                          isUnenrolled
                            ? 'text-slate-500 dark:text-slate-400'
                            : isCritical
                              ? 'text-destructive'
                              : 'text-primary'
                        }`}
                      >
                        {device.displayName || '(sin nombre)'}
                      </Link>
                      <div className="text-xs text-muted-foreground flex items-center gap-2 mt-0.5">
                        <span>{device.hardwareId || '—'}</span>
                        {device.assignedUser && (
                          <span className="inline-flex items-center gap-1 text-foreground/80">
                            <User className="w-3 h-3" />
                            {device.assignedUser}
                          </span>
                        )}
                      </div>
                    </td>
                    <td className="px-4 py-3 text-sm">{device.groupName}</td>
                    <td className="px-4 py-3 text-sm">
                      {device.manufacturer && device.model
                        ? `${device.manufacturer} ${device.model}`
                        : device.model || '—'}
                    </td>
                    <td className="px-4 py-3 text-sm">
                      {device.batteryLevel !== null && device.batteryLevel !== undefined ? (
                        <span className="inline-flex items-center gap-1">
                          <Battery className="w-3.5 h-3.5 text-muted-foreground" />
                          {device.batteryLevel}%
                        </span>
                      ) : (
                        '—'
                      )}
                    </td>
                    <td className="px-4 py-3 text-sm">
                      {device.watcherVersion || '—'}
                    </td>
                    <td className="px-4 py-3 text-sm">
                      {isUnenrolled ? (
                        <span className="text-xs text-slate-600 dark:text-slate-400 bg-slate-200/70 dark:bg-slate-800 border border-slate-300 dark:border-slate-700 rounded-full px-2 py-0.5">
                          Sin gestión
                        </span>
                      ) : device.policyInSync ? (
                        <span className="text-xs text-green-700 dark:text-green-300 bg-green-500/10 border border-green-500/20 rounded-full px-2 py-0.5">
                          Sincronizada
                        </span>
                      ) : (
                        <span className="text-xs text-amber-700 dark:text-amber-300 bg-amber-500/10 border border-amber-500/20 rounded-full px-2 py-0.5">
                          Pendiente
                        </span>
                      )}
                    </td>
                    <td className="px-4 py-3 text-sm">
                      <StatusBadge status={badgeStatus} />
                    </td>
                    <td className="px-4 py-3 text-sm">
                      {isUnenrolled ? (
                        <div className="text-slate-500 dark:text-slate-400">
                          <div>{device.lastSeenAt ? formatLaPaz(device.lastSeenAt) : '—'}</div>
                          <div className="text-xs">
                            {device.unenrolledAt
                              ? `Desvinculado: ${formatLaPaz(device.unenrolledAt)}`
                              : 'Desvinculado'}
                          </div>
                        </div>
                      ) : (
                        <>
                          <div>{device.lastSeenAt ? formatLaPaz(device.lastSeenAt) : '—'}</div>
                          <div
                            className={`text-xs font-medium ${
                              isCritical
                                ? 'text-destructive'
                                : device.onlineNow
                                  ? 'text-green-700 dark:text-green-300'
                                  : isUnenrolling
                                    ? 'text-slate-600 dark:text-slate-400'
                                    : 'text-amber-700 dark:text-amber-300'
                            }`}
                          >
                            {isUnenrolling
                              ? 'Esperando confirmación…'
                              : device.onlineNow
                                ? 'Activo'
                                : silence.text}
                          </div>
                        </>
                      )}
                    </td>
                    <td className="px-4 py-3 text-right">
                      <Button size="sm" variant="outline" asChild>
                        <Link to={`/devices/${device.id}`}>Ver detalle</Link>
                      </Button>
                    </td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        </div>
      )}
    </div>
  )
}
