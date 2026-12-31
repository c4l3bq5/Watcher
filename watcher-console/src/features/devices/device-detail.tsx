import { useEffect, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useParams } from 'react-router-dom'
import {
  Activity,
  ArrowLeft,
  Ban,
  CheckCircle2,
  Copy,
  DownloadCloud,
  Edit3,
  Loader2,
  Lock,
  MapPin,
  RefreshCw,
  RotateCcw,
  Save,
  Search,
  ShieldAlert,
  Unlink,
  User,
  X,
} from 'lucide-react'
import {
  getDeviceDetail,
  getGroupDetail,
  listDeviceDiagnostics,
  listGroups,
  sendDeviceCommand,
  unenrollDevice,
  updateDevice,
  updateDeviceAgent,
  updateGroupPolicy,
} from '@/api/client'
import { useSession } from '@/app/session'
import { useReauth } from '@/app/reauth-context'
import { can } from '@/lib/can'
import { formatAppName, isVisibleRealApp } from '@/lib/app-labels'
import {
  extractCommandError,
  formatCommandLabel,
  formatCommandTypeByName,
  getCommandStatusMeta,
} from '@/lib/command-labels'
import { formatLaPaz, silenceLabel } from '@/lib/time'
import { ConfirmDialog } from '@/components/ConfirmDialog'
import { DeviceLocationMap } from '@/components/DeviceLocationMap'
import { StatusBadge, PolicySyncBadge } from '@/components/StatusBadge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input-badge'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { EmptyState } from '@/components/EmptyState'

const POLL_INTERVAL_MS = 10_000

export function DeviceDetail() {
  const { id } = useParams<{ id: string }>()
  const qc = useQueryClient()
  const { session } = useSession()
  const { handleError } = useReauth()

  const [activeTab, setActiveTab] = useState<'summary' | 'apps' | 'commands' | 'diagnostics'>('summary')
  const [appSearch, setAppSearch] = useState('')
  const [includeTechnicalApps, setIncludeTechnicalApps] = useState(false)
  const [locateModalOpen, setLocateModalOpen] = useState(false)
  const [locateWaiting, setLocateWaiting] = useState(false)
  const [locateBaselineAt, setLocateBaselineAt] = useState<string | null>(null)
  const [editing, setEditing] = useState(false)
  const [displayName, setDisplayName] = useState('')
  const [assignedUser, setAssignedUser] = useState('')
  const [assignedEmail, setAssignedEmail] = useState('')
  const [groupId, setGroupId] = useState('')
  const [confirmUpdateAgent, setConfirmUpdateAgent] = useState(false)
  const [unenrollModalOpen, setUnenrollModalOpen] = useState(false)
  const [unenrollForce, setUnenrollForce] = useState(false)
  const [feedback, setFeedback] = useState<string | null>(null)

  const { data: device, isLoading, error, refetch } = useQuery({
    queryKey: ['device', id],
    queryFn: () => getDeviceDetail(id!),
    enabled: !!id,
    refetchInterval: locateWaiting ? 3000 : POLL_INTERVAL_MS,
  })

  const effectiveLocateWaiting =
    locateWaiting &&
    !(device?.latestLocation?.recordedAt && device.latestLocation.recordedAt !== locateBaselineAt)

  useEffect(() => {
    if (!effectiveLocateWaiting) return
    const timer = setTimeout(() => setLocateWaiting(false), 30_000)
    return () => clearTimeout(timer)
  }, [effectiveLocateWaiting])

  const { data: groups = [] } = useQuery({
    queryKey: ['groups'],
    queryFn: listGroups,
  })

  const { data: groupDetail } = useQuery({
    queryKey: ['group-detail', device?.groupId],
    queryFn: () => getGroupDetail(device!.groupId),
    enabled: !!device?.groupId,
    staleTime: 30_000,
  })

  const canReadDiagnostics = can(session, 'devices.diagnostics', device?.groupId || '')

  const {
    data: diagnostics = [],
    isLoading: loadingDiagnostics,
    refetch: refetchDiagnostics,
  } = useQuery({
    queryKey: ['device-diagnostics', id],
    queryFn: () => listDeviceDiagnostics(id!),
    enabled: !!id && activeTab === 'diagnostics' && canReadDiagnostics,
  })

  const editMutation = useMutation({
    mutationFn: () =>
      updateDevice(id!, {
        displayName,
        assignedUser,
        assignedEmail,
        groupId,
      }),
    onSuccess: () => {
      setEditing(false)
      setFeedback('Datos del equipo actualizados.')
      qc.invalidateQueries({ queryKey: ['device', id] })
      qc.invalidateQueries({ queryKey: ['devices'] })
    },
    onError: (err) => {
      if (!handleError(err, () => editMutation.mutate())) {
        setFeedback(`Error: ${(err as Error).message}`)
      }
    },
  })

  const cmdMutation = useMutation({
    mutationFn: (type: string) => sendDeviceCommand(id!, { type, payload: {} }),
    onSuccess: (_, type) => {
      setFeedback(`Orden "${formatCommandTypeByName(type)}" enviada al equipo.`)
      qc.invalidateQueries({ queryKey: ['device', id] })
    },
    onError: (err, type) => {
      if (!handleError(err, () => cmdMutation.mutate(type))) {
        setFeedback(`Error enviando "${formatCommandTypeByName(type)}": ${(err as Error).message}`)
      }
    },
  })

  const unenrollMutation = useMutation({
    mutationFn: (force: boolean) => unenrollDevice(id!, force),
    onSuccess: (res) => {
      setUnenrollModalOpen(false)
      setUnenrollForce(false)
      if (res.enrollmentStatus === 'unenrolled') {
        setFeedback('Equipo desvinculado en consola. Token revocado y órdenes pendientes canceladas.')
      } else if (res.alreadyPending) {
        setFeedback('Ya existe una orden de desvinculación pendiente. Se despertó al equipo.')
      } else {
        setFeedback('Orden "Desvincular dispositivo" enviada. El equipo liberará sus políticas y confirmará la desvinculación.')
      }
      qc.invalidateQueries({ queryKey: ['device', id] })
      qc.invalidateQueries({ queryKey: ['devices'] })
    },
    onError: (err, force) => {
      if (!handleError(err, () => unenrollMutation.mutate(force))) {
        setFeedback(`Error al desvincular: ${(err as Error).message}`)
      }
    },
  })

  const updateAgentMutation = useMutation({
    mutationFn: () => updateDeviceAgent(id!),
    onSuccess: (res) => {
      setFeedback(
        res.alreadySent
          ? `Ya existe una actualización activa a v${res.versionName} (${res.versionCode}). Se despertó al equipo.`
          : `Actualización a v${res.versionName} (${res.versionCode}) encolada.`
      )
      qc.invalidateQueries({ queryKey: ['device', id] })
    },
    onError: (err) => {
      if (!handleError(err, () => updateAgentMutation.mutate())) {
        setFeedback(`Error enviando actualización del agente: ${(err as Error).message}`)
      }
    },
  })

  const blockAppMutation = useMutation({
    mutationFn: async (pkg: string) => {
      if (!device) return
      const grp = await getGroupDetail(device.groupId)
      const pol = { ...(grp.policy || {}) }
      const current = Array.isArray(pol.blockedPackages)
        ? (pol.blockedPackages as string[])
        : Array.isArray(pol.hidden_packages)
          ? (pol.hidden_packages as string[])
          : []
      if (!current.includes(pkg)) {
        const next = [...current, pkg]
        pol.blockedPackages = next
        pol.hidden_packages = next
        await updateGroupPolicy(device.groupId, pol, false)
      }
    },
    onSuccess: (_, pkg) => {
      setFeedback(`Paquete ${pkg} bloqueado en la política del grupo.`)
      qc.invalidateQueries({ queryKey: ['device', id] })
      if (device?.groupId) {
        qc.invalidateQueries({ queryKey: ['group-detail', device.groupId] })
      }
    },
    onError: (err, pkg) => {
      if (!handleError(err, () => blockAppMutation.mutate(pkg))) {
        setFeedback(`Error bloqueando app: ${(err as Error).message}`)
      }
    },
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
        <Button onClick={() => refetch()} className="mt-4">
          Reintentar
        </Button>
      </div>
    )
  }

  const silence = silenceLabel(device.lastSeenAt)
  const enrollStatus = device.enrollmentStatus || 'enrolled'
  const isUnenrolled = enrollStatus === 'unenrolled'
  const isUnenrolling = enrollStatus === 'unenrolling'
  const statusBadgeKind = isUnenrolled
    ? 'unenrolled'
    : isUnenrolling
      ? 'unenrolling'
      : device.onlineNow
        ? 'online'
        : 'offline'
  const isSilentCritical = !isUnenrolled && !isUnenrolling && !device.onlineNow && silence.level === 'critical'
  const canUpdateAgent = can(session, 'devices.update_agent', device.groupId)
  const canUnenroll = can(session, 'devices.unenroll', device.groupId)
  const failedPolicyRules = (device.policyOutcomes || []).filter((o) => o.status === 'failed')
  const protectedSet = new Set(session?.protectedPackages || [])

  const managedPackages = new Set<string>()
  const groupPolicy = groupDetail?.policy || {}
  for (const key of ['blockedPackages', 'hidden_packages', 'suspended_packages']) {
    const arr = groupPolicy[key]
    if (Array.isArray(arr)) {
      for (const item of arr) {
        if (typeof item === 'string' && item.trim()) managedPackages.add(item.trim())
      }
    }
  }

  const hasLegacyApps = device.apps.some((a) => typeof a.isLaunchable !== 'boolean')
  const realApps = device.apps.filter((a) => isVisibleRealApp(a, managedPackages))
  const filteredApps = (hasLegacyApps && includeTechnicalApps ? device.apps : realApps).filter((a) => {
    const q = appSearch.toLowerCase()
    if (!q) return true
    const friendly = formatAppName(a.package, a.appLabel).toLowerCase()
    return friendly.includes(q) || a.package.toLowerCase().includes(q)
  })

  const handleLocateClick = () => {
    setLocateBaselineAt(device.latestLocation?.recordedAt || null)
    setLocateModalOpen(true)
    setLocateWaiting(true)
    cmdMutation.mutate('locate')
  }

  const startEditing = () => {
    setDisplayName(device.displayName || '')
    setAssignedUser(device.assignedUser || '')
    setAssignedEmail(device.assignedEmail || '')
    setGroupId(device.groupId)
    setEditing(true)
  }

  return (
    <div className="space-y-6">
      <div className="flex flex-col lg:flex-row lg:items-start lg:justify-between gap-4">
        <div>
          <h1
            className={`text-2xl font-bold ${
              isUnenrolled
                ? 'text-slate-500 dark:text-slate-400'
                : isSilentCritical
                  ? 'text-destructive'
                  : ''
            }`}
          >
            {device.displayName || '(sin nombre)'}
          </h1>
          <p className="text-muted-foreground text-sm">
            {device.hardwareId ? `Hardware ID: ${device.hardwareId}` : '—'}
            {device.assignedUser && ` · Usuario: ${device.assignedUser}`}
          </p>
        </div>
        <div className="flex flex-wrap gap-2">
          <Button
            size="sm"
            onClick={() => cmdMutation.mutate('sync_policy')}
            disabled={cmdMutation.isPending || isUnenrolled}
            className="inline-flex items-center gap-1.5"
          >
            <RefreshCw className="w-4 h-4" />
            Sincronizar ahora
          </Button>
          {canUpdateAgent && (
            <Button
              size="sm"
              variant="outline"
              onClick={() => setConfirmUpdateAgent(true)}
              disabled={updateAgentMutation.isPending || isUnenrolled}
              className="inline-flex items-center gap-1.5"
            >
              <DownloadCloud className="w-4 h-4" />
              Actualizar agente ahora
            </Button>
          )}
          <Button
            size="sm"
            variant="outline"
            onClick={handleLocateClick}
            disabled={cmdMutation.isPending || isUnenrolled}
            className="inline-flex items-center gap-1.5"
          >
            <MapPin className="w-4 h-4" />
            Ubicar
          </Button>
          <Button
            size="sm"
            variant="outline"
            onClick={() => cmdMutation.mutate('lock')}
            disabled={cmdMutation.isPending || isUnenrolled}
            className="inline-flex items-center gap-1.5"
          >
            <Lock className="w-4 h-4" />
            Bloquear
          </Button>
          <Button
            size="sm"
            variant="outline"
            onClick={() => cmdMutation.mutate('reboot')}
            disabled={cmdMutation.isPending || isUnenrolled}
            className="inline-flex items-center gap-1.5"
          >
            <RotateCcw className="w-4 h-4" />
            Reiniciar
          </Button>
          {canUnenroll && (
            <Button
              size="sm"
              variant="outline"
              onClick={() => {
                setUnenrollForce(isUnenrolling)
                setUnenrollModalOpen(true)
              }}
              disabled={unenrollMutation.isPending || isUnenrolled}
              className="inline-flex items-center gap-1.5 border-slate-300 text-slate-700 hover:bg-slate-100 dark:border-slate-700 dark:text-slate-200 dark:hover:bg-slate-800"
            >
              <Unlink className="w-4 h-4" />
              {isUnenrolling ? 'Forzar desvinculación' : 'Desvincular'}
            </Button>
          )}
          <Button size="sm" variant="outline" onClick={startEditing} className="inline-flex items-center gap-1.5">
            <Edit3 className="w-4 h-4" />
            Editar
          </Button>
          <Button size="sm" variant="outline" asChild>
            <Link to="/devices" className="inline-flex items-center gap-1.5">
              <ArrowLeft className="w-4 h-4" />
              Volver
            </Link>
          </Button>
        </div>
      </div>

      {feedback && (
        <div className="rounded-lg border border-primary/30 bg-primary/10 px-4 py-2 text-sm flex items-center justify-between">
          <span className="inline-flex items-center gap-2">
            <CheckCircle2 className="w-4 h-4 text-primary" />
            {feedback}
          </span>
          <button onClick={() => setFeedback(null)} className="text-xs text-muted-foreground hover:text-foreground">
            Cerrar
          </button>
        </div>
      )}

      {editing && (
        <Card>
          <CardHeader>
            <CardTitle className="text-base">Editar equipo</CardTitle>
            <CardDescription>Actualiza nombre visible, usuario asignado o grupo/carpeta.</CardDescription>
          </CardHeader>
          <CardContent>
            <form
              onSubmit={(e) => {
                e.preventDefault()
                editMutation.mutate()
              }}
              className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-4 gap-4"
            >
              <div>
                <label className="text-xs text-muted-foreground">Nombre visible</label>
                <Input value={displayName} onChange={(e) => setDisplayName(e.target.value)} placeholder="Ej. Ventas-01" />
              </div>
              <div>
                <label className="text-xs text-muted-foreground">Usuario asignado</label>
                <Input value={assignedUser} onChange={(e) => setAssignedUser(e.target.value)} placeholder="Nombre completo" />
              </div>
              <div>
                <label className="text-xs text-muted-foreground">Correo corporativo</label>
                <Input value={assignedEmail} onChange={(e) => setAssignedEmail(e.target.value)} placeholder="usuario@empresa.com" />
              </div>
              <div>
                <label className="text-xs text-muted-foreground">Perfil / Carpeta</label>
                <select
                  value={groupId}
                  onChange={(e) => setGroupId(e.target.value)}
                  className="w-full bg-card border border-input rounded-md px-3 py-2 text-sm"
                >
                  {[...groups]
                    .sort((a, b) => {
                      const aFolder = a.kind === 'folder' ? 1 : 0
                      const bFolder = b.kind === 'folder' ? 1 : 0
                      if (aFolder !== bFolder) return aFolder - bFolder
                      return a.name.localeCompare(b.name)
                    })
                    .map((g) => (
                      <option key={g.id} value={g.id}>
                        {g.kind === 'folder' ? `[Carpeta] ${g.name}` : `[Perfil] ${g.name}`}
                      </option>
                    ))}
                </select>
              </div>
              <div className="md:col-span-2 lg:col-span-4 flex justify-end gap-2">
                <Button type="button" variant="outline" onClick={() => setEditing(false)}>
                  Cancelar
                </Button>
                <Button type="submit" disabled={editMutation.isPending} className="inline-flex items-center gap-1.5">
                  <Save className="w-4 h-4" />
                  {editMutation.isPending ? 'Guardando…' : 'Guardar cambios'}
                </Button>
              </div>
            </form>
          </CardContent>
        </Card>
      )}

      <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-4 gap-4">
        <Card className="p-4">
          <CardHeader className="p-0 pb-2">
            <CardTitle className="text-sm">Estado</CardTitle>
            <CardDescription className="text-xs">
              {isUnenrolled ? 'Desvinculación' : 'Último check-in'}
            </CardDescription>
          </CardHeader>
          <CardContent className="p-0">
            <StatusBadge status={statusBadgeKind} />
            {isUnenrolled ? (
              <>
                <p className="text-sm text-slate-500 dark:text-slate-400 mt-1">
                  {device.unenrolledAt ? formatLaPaz(device.unenrolledAt) : '—'}
                </p>
                <p className="text-xs text-muted-foreground mt-1">
                  Último check-in: {device.lastSeenAt ? formatLaPaz(device.lastSeenAt) : '—'}
                </p>
              </>
            ) : (
              <>
                <p className="text-sm text-muted-foreground mt-1">
                  {device.lastSeenAt ? formatLaPaz(device.lastSeenAt) : '—'}
                </p>
                <p
                  className={`text-xs font-medium mt-1 ${
                    isSilentCritical
                      ? 'text-destructive'
                      : device.onlineNow
                        ? 'text-green-700 dark:text-green-300'
                        : isUnenrolling
                          ? 'text-slate-600 dark:text-slate-400'
                          : 'text-amber-700 dark:text-amber-300'
                  }`}
                >
                  {isUnenrolling
                    ? 'Orden de desvinculación enviada; esperando respuesta…'
                    : device.onlineNow
                      ? 'Activo'
                      : silence.text}
                </p>
              </>
            )}
          </CardContent>
        </Card>

        <Card className="p-4">
          <CardHeader className="p-0 pb-2">
            <CardTitle className="text-sm">Grupo y Usuario</CardTitle>
          </CardHeader>
          <CardContent className="p-0 space-y-1">
            <p className="text-sm font-medium">{device.groupName}</p>
            <p className="text-xs text-muted-foreground flex items-center gap-1">
              <User className="w-3.5 h-3.5" />
              {device.assignedUser || 'Sin usuario asignado'}
            </p>
            {device.assignedEmail && <p className="text-xs text-muted-foreground">{device.assignedEmail}</p>}
          </CardContent>
        </Card>

        <Card className="p-4">
          <CardHeader className="p-0 pb-2">
            <CardTitle className="text-sm">WatcherMDM</CardTitle>
          </CardHeader>
          <CardContent className="p-0 space-y-1">
            <p className="text-sm font-medium">
              {device.watcherVersion || '—'}
              {device.watcherVersionCode ? ` (${device.watcherVersionCode})` : ''}
            </p>
            <p className="text-xs text-muted-foreground">
              Device Owner: {device.isDeviceOwner ? 'Sí' : 'No'} · Modo: {device.mode}
            </p>
            {device.agentUpdateStatus && device.agentUpdateStatus !== 'idle' && (
              <p className="text-xs text-muted-foreground">
                OTA: {device.agentUpdateStatus}
                {device.agentUpdateTargetCode ? ` -> vCode ${device.agentUpdateTargetCode}` : ''}
                {device.agentUpdateAttempts ? ` (${device.agentUpdateAttempts}/3)` : ''}
              </p>
            )}
          </CardContent>
        </Card>

        <Card className="p-4">
          <CardHeader className="p-0 pb-2">
            <CardTitle className="text-sm">Política</CardTitle>
          </CardHeader>
          <CardContent className="p-0 space-y-1">
            <PolicySyncBadge inSync={device.policyInSync} />
            {failedPolicyRules.length > 0 && (
              <p className="text-xs text-destructive">
                Fallaron {failedPolicyRules.length} regla(s):{' '}
                {failedPolicyRules.map((r) => r.ruleKey).join(', ')}
              </p>
            )}
            <p className="text-xs text-muted-foreground">
              Batería: {device.batteryLevel !== null && device.batteryLevel !== undefined ? `${device.batteryLevel}%` : '—'}
            </p>
          </CardContent>
        </Card>
      </div>

      <div className="flex gap-4 border-b border-border">
        <button
          onClick={() => setActiveTab('summary')}
          className={`pb-2 text-sm font-medium border-b-2 transition-colors ${
            activeTab === 'summary' ? 'border-primary text-primary' : 'border-transparent text-muted-foreground hover:text-foreground'
          }`}
        >
          Resumen
        </button>
        <button
          onClick={() => setActiveTab('apps')}
          className={`pb-2 text-sm font-medium border-b-2 transition-colors ${
            activeTab === 'apps' ? 'border-primary text-primary' : 'border-transparent text-muted-foreground hover:text-foreground'
          }`}
        >
          Apps instaladas ({realApps.length})
        </button>
        <button
          onClick={() => setActiveTab('commands')}
          className={`pb-2 text-sm font-medium border-b-2 transition-colors ${
            activeTab === 'commands' ? 'border-primary text-primary' : 'border-transparent text-muted-foreground hover:text-foreground'
          }`}
        >
          Órdenes / Historial ({device.recentCommands.length})
        </button>
        {canReadDiagnostics && (
          <button
            onClick={() => setActiveTab('diagnostics')}
            className={`pb-2 text-sm font-medium border-b-2 transition-colors ${
              activeTab === 'diagnostics' ? 'border-primary text-primary' : 'border-transparent text-muted-foreground hover:text-foreground'
            }`}
          >
            Diagnóstico remoto
          </button>
        )}
      </div>

      {activeTab === 'summary' && (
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
                    <p className="text-muted-foreground text-xs">ABIs</p>
                    <p className="font-medium">{device.abis.length > 0 ? device.abis.join(', ') : '—'}</p>
                  </div>
                </div>
                <div className="border-t border-border pt-3">
                  <p className="text-muted-foreground text-xs">Hash de política aplicada</p>
                  <p className="font-mono text-xs truncate">{device.appliedPolicyHash || '—'}</p>
                </div>
                <div className="border-t border-border pt-3">
                  <p className="text-muted-foreground text-xs">Fecha de enrolamiento</p>
                  <p className="font-medium text-sm">{formatLaPaz(device.enrolledAt)}</p>
                </div>
                {(device.policyOutcomes?.length ?? 0) > 0 && (
                  <div className="border-t border-border pt-3 space-y-2">
                    <p className="text-muted-foreground text-xs">Resultado por regla de política</p>
                    {failedPolicyRules.length > 0 ? (
                      <div className="space-y-1.5">
                        {failedPolicyRules.map((rule) => (
                          <div
                            key={rule.ruleKey}
                            className="rounded-md border border-destructive/30 bg-destructive/10 px-3 py-2 text-xs"
                          >
                            <span className="font-mono font-semibold text-destructive">{rule.ruleKey}</span>
                            {rule.errorClass && <span className="ml-2 text-muted-foreground">({rule.errorClass})</span>}
                            {rule.errorMessage && <p className="text-foreground mt-0.5">{rule.errorMessage}</p>}
                          </div>
                        ))}
                      </div>
                    ) : (
                      <p className="text-xs text-green-700">
                        Todas las reglas reportadas ({device.policyOutcomes?.length}) se aplicaron sin errores.
                      </p>
                    )}
                  </div>
                )}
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
                    <DeviceLocationMap
                      lat={device.latestLocation.lat}
                      lon={device.latestLocation.lon}
                      accuracy={device.latestLocation.accuracy}
                      battery={device.latestLocation.battery}
                      recordedAt={device.latestLocation.recordedAt}
                      heightClassName="h-56"
                    />
                    <div className="grid grid-cols-2 gap-2 pt-1">
                      <div>
                        <p className="text-muted-foreground text-xs">Registrada (La Paz)</p>
                        <p className="font-medium text-xs">{formatLaPaz(device.latestLocation.recordedAt)}</p>
                      </div>
                      <div>
                        <p className="text-muted-foreground text-xs">Batería</p>
                        <p className="font-medium text-xs">
                          {device.latestLocation.battery !== null && device.latestLocation.battery !== undefined
                            ? `${device.latestLocation.battery}%`
                            : '—'}
                        </p>
                      </div>
                    </div>
                  </div>
                ) : (
                  <EmptyState title="Sin ubicación" description="El equipo no ha reportado ubicación." />
                )}
              </CardContent>
            </Card>
          </div>
        </div>
      )}

      {activeTab === 'apps' && (
        <Card>
          <CardHeader className="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-3">
            <div>
              <CardTitle>Aplicaciones instaladas</CardTitle>
              <CardDescription>Reportadas por el dispositivo en el último inventario.</CardDescription>
            </div>
            <div className="flex flex-col sm:flex-row sm:items-center gap-3">
              {hasLegacyApps && (
                <label className="inline-flex items-center gap-2 text-xs text-muted-foreground cursor-pointer">
                  <input
                    type="checkbox"
                    checked={includeTechnicalApps}
                    onChange={(e) => setIncludeTechnicalApps(e.target.checked)}
                    className="h-4 w-4 accent-primary"
                  />
                  Incluir paquetes técnicos del sistema
                </label>
              )}
              <div className="relative w-full sm:w-64">
                <Search className="w-4 h-4 text-muted-foreground absolute left-3 top-1/2 -translate-y-1/2" />
                <Input
                  className="pl-9"
                  placeholder="Buscar nombre o paquete..."
                  value={appSearch}
                  onChange={(e) => setAppSearch(e.target.value)}
                />
              </div>
            </div>
          </CardHeader>
          <CardContent>
            <div className="overflow-x-auto border border-border rounded-lg">
              <table className="w-full text-left text-sm">
                <thead>
                  <tr className="bg-muted/50 text-muted-foreground text-xs">
                    <th className="px-4 py-2 font-medium">Aplicación</th>
                    <th className="px-4 py-2 font-medium">Versión</th>
                    <th className="px-4 py-2 font-medium text-right">Acción rápida</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-border">
                  {filteredApps.map((app) => {
                    const isProtected = protectedSet.has(app.package)
                    const isBlockedInGroup = managedPackages.has(app.package)
                    const isHiddenOnDevice = app.isHidden === true
                    const friendly = formatAppName(app.package, app.appLabel)
                    return (
                      <tr key={app.package} className="hover:bg-muted/20">
                        <td className="px-4 py-2" title={app.package}>
                          <div className="flex items-center gap-2">
                            <span className="font-medium text-sm">{friendly}</span>
                            {isBlockedInGroup ? (
                              <span className="text-[10px] font-medium px-1.5 py-0.5 rounded-full bg-destructive/10 text-destructive border border-destructive/20">
                                Bloqueada
                              </span>
                            ) : isHiddenOnDevice ? (
                              <span className="text-[10px] font-medium px-1.5 py-0.5 rounded-full bg-amber-500/10 text-amber-700 border border-amber-500/20">
                                Oculta
                              </span>
                            ) : null}
                          </div>
                          <div className="font-mono text-[11px] text-muted-foreground">{app.package}</div>
                        </td>
                        <td className="px-4 py-2 text-xs text-muted-foreground">
                          {app.versionName || '—'} ({app.versionCode})
                        </td>
                        <td className="px-4 py-2 text-right">
                          {isProtected ? (
                            <span className="inline-flex items-center gap-1 text-xs text-muted-foreground">
                              <ShieldAlert className="w-3.5 h-3.5" />
                              Protegida
                            </span>
                          ) : isBlockedInGroup ? (
                            <span className="text-xs text-muted-foreground">En política</span>
                          ) : (
                            <Button
                              size="sm"
                              variant="outline"
                              onClick={() => blockAppMutation.mutate(app.package)}
                              disabled={blockAppMutation.isPending || isUnenrolled}
                              className="inline-flex items-center gap-1 text-xs"
                            >
                              <Ban className="w-3.5 h-3.5" />
                              Bloquear en grupo
                            </Button>
                          )}
                        </td>
                      </tr>
                    )
                  })}
                </tbody>
              </table>
            </div>
          </CardContent>
        </Card>
      )}

      {activeTab === 'commands' && (
        <Card>
          <CardHeader>
            <CardTitle>Historial de órdenes</CardTitle>
            <CardDescription>Últimos comandos encolados hacia este dispositivo.</CardDescription>
          </CardHeader>
          <CardContent>
            {device.recentCommands.length === 0 ? (
              <EmptyState title="Sin órdenes recientes" description="No hay comandos registrados para este equipo." />
            ) : (
              <div className="overflow-x-auto border border-border rounded-lg">
                <table className="w-full text-left text-sm">
                  <thead>
                    <tr className="bg-muted/50 text-muted-foreground text-xs">
                      <th className="px-4 py-2 font-medium">Orden</th>
                      <th className="px-4 py-2 font-medium">Estado</th>
                      <th className="px-4 py-2 font-medium">Intentos</th>
                      <th className="px-4 py-2 font-medium">Creada</th>
                      <th className="px-4 py-2 font-medium">Finalizada</th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-border">
                    {device.recentCommands.map((cmd) => {
                      const statusMeta = getCommandStatusMeta(cmd.status)
                      const errDetail = cmd.status === 'failed' ? extractCommandError(cmd.result) : null
                      return (
                        <tr key={cmd.id} className="hover:bg-muted/20">
                          <td className="px-4 py-2 text-xs font-medium" title={cmd.type}>
                            {formatCommandLabel(cmd)}
                          </td>
                          <td className="px-4 py-2 text-xs" title={cmd.status}>
                            <span
                              className={`inline-flex items-center rounded-full border px-2 py-0.5 text-[11px] font-medium ${statusMeta.className}`}
                            >
                              {statusMeta.label}
                            </span>
                            {errDetail && (
                              <p className="text-[11px] text-destructive mt-1 break-all max-w-xs">
                                {errDetail}
                              </p>
                            )}
                          </td>
                          <td className="px-4 py-2 text-xs">{cmd.attempts}</td>
                          <td className="px-4 py-2 text-xs text-muted-foreground">{formatLaPaz(cmd.createdAt)}</td>
                          <td className="px-4 py-2 text-xs text-muted-foreground">
                            {cmd.finishedAt ? formatLaPaz(cmd.finishedAt) : '—'}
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
      )}

      {activeTab === 'diagnostics' && canReadDiagnostics && (
        <Card>
          <CardHeader className="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-3">
            <div>
              <CardTitle className="flex items-center gap-2">
                <Activity className="w-5 h-5 text-primary" />
                Diagnóstico remoto
              </CardTitle>
              <CardDescription>
                Paquetes recolectados sin USB/ADB (retención de 14 días).
              </CardDescription>
            </div>
            <div className="flex gap-2">
              <Button
                size="sm"
                variant="outline"
                onClick={() => refetchDiagnostics()}
                disabled={loadingDiagnostics}
              >
                Refrescar
              </Button>
              <Button
                size="sm"
                onClick={() => cmdMutation.mutate('collect_diagnostics')}
                disabled={cmdMutation.isPending}
                className="inline-flex items-center gap-1.5"
              >
                <Activity className="w-4 h-4" />
                Recolectar diagnóstico
              </Button>
            </div>
          </CardHeader>
          <CardContent className="space-y-4">
            {loadingDiagnostics ? (
              <p className="text-sm text-muted-foreground">Cargando diagnósticos…</p>
            ) : diagnostics.length === 0 ? (
              <EmptyState
                title="Sin paquetes de diagnóstico"
                description="Pulsa 'Recolectar diagnóstico' para solicitar al dispositivo el registro interno y estado actual."
              />
            ) : (
              diagnostics.map((diag) => {
                const p = diag.payload || {}
                const restrictions = Array.isArray(p.activeUserRestrictions)
                  ? (p.activeUserRestrictions as string[])
                  : []
                const logsText = typeof p.logs === 'string' ? p.logs : ''
                return (
                  <div key={diag.id} className="border border-border rounded-lg p-4 space-y-3">
                    <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-muted-foreground">
                      <span>Recibido: {formatLaPaz(diag.createdAt)}</span>
                      <span>Tamaño: {(diag.sizeBytes / 1024).toFixed(1)} KB</span>
                    </div>
                    <div className="grid grid-cols-2 md:grid-cols-4 gap-3 text-xs">
                      <div>
                        <p className="text-muted-foreground">Agente / SDK</p>
                        <p className="font-medium">
                          {String(p.watcherVersion || '—')} ({String(p.watcherVersionCode || '—')}) · SDK {String(p.sdk || '—')}
                        </p>
                      </div>
                      <div>
                        <p className="text-muted-foreground">Device Owner / Red</p>
                        <p className="font-medium">
                          {p.isDeviceOwner ? 'Sí' : 'No'} · {String(p.networkType || '—')}
                        </p>
                      </div>
                      <div>
                        <p className="text-muted-foreground">Exclusión batería</p>
                        <p className="font-medium">{p.batteryOptimizationExempt ? 'Excluida' : 'No excluida'}</p>
                      </div>
                      <div>
                        <p className="text-muted-foreground">Desfase reloj</p>
                        <p className="font-medium">{String(p.clockOffsetSec ?? '—')} s</p>
                      </div>
                    </div>
                    <div className="grid grid-cols-1 md:grid-cols-2 gap-3 text-xs">
                      <div>
                        <p className="text-muted-foreground">Hash aplicada vs deseada</p>
                        <p className="font-mono truncate">
                          {String(p.appliedPolicyHash || '∅')} / {String(p.desiredPolicyHash || '∅')}
                        </p>
                      </div>
                      <div>
                        <p className="text-muted-foreground">Restricciones activas ({restrictions.length})</p>
                        <p className="font-mono text-[11px] break-all">
                          {restrictions.length > 0 ? restrictions.join(', ') : 'Ninguna'}
                        </p>
                      </div>
                    </div>
                    {logsText && (
                      <div className="space-y-1">
                        <div className="flex items-center justify-between">
                          <p className="text-xs text-muted-foreground">Registro interno reciente</p>
                          <button
                            type="button"
                            onClick={() => navigator.clipboard.writeText(logsText)}
                            className="text-xs text-primary hover:underline inline-flex items-center gap-1"
                          >
                            <Copy className="w-3 h-3" />
                            Copiar logs
                          </button>
                        </div>
                        <pre className="max-h-64 overflow-auto rounded bg-background border border-border p-3 text-[11px] font-mono whitespace-pre-wrap">
                          {logsText}
                        </pre>
                      </div>
                    )}
                  </div>
                )
              })
            )}
          </CardContent>
        </Card>
      )}

      {locateModalOpen && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/70 p-4">
          <Card className="w-full max-w-2xl">
            <CardHeader className="flex flex-row items-center justify-between">
              <div>
                <CardTitle className="text-base flex items-center gap-2">
                  <MapPin className="w-4 h-4 text-primary" />
                  Ubicación del equipo — {device.displayName || device.hardwareId}
                </CardTitle>
                <CardDescription className="flex items-center gap-2 mt-1">
                  {effectiveLocateWaiting ? (
                    <>
                      <Loader2 className="w-3.5 h-3.5 animate-spin text-primary" />
                      Solicitando ubicación actualizada...
                    </>
                  ) : (
                    'Última coordenada recibida'
                  )}
                </CardDescription>
              </div>
              <button
                onClick={() => {
                  setLocateModalOpen(false)
                  setLocateWaiting(false)
                }}
                className="p-1 text-muted-foreground hover:text-foreground"
              >
                <X className="w-5 h-5" />
              </button>
            </CardHeader>
            <CardContent>
              {device.latestLocation ? (
                <DeviceLocationMap
                  lat={device.latestLocation.lat}
                  lon={device.latestLocation.lon}
                  accuracy={device.latestLocation.accuracy}
                  battery={device.latestLocation.battery}
                  recordedAt={device.latestLocation.recordedAt}
                  heightClassName="h-80"
                />
              ) : (
                <EmptyState
                  title="Sin coordenadas previas"
                  description="Esperando respuesta del comando locate enviado al dispositivo..."
                />
              )}
            </CardContent>
          </Card>
        </div>
      )}
      {confirmUpdateAgent && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/70 p-4">
          <ConfirmDialog
            open={confirmUpdateAgent}
            onOpenChange={setConfirmUpdateAgent}
            title="Actualizar agente WatcherMDM"
            description={`Se encolará la orden "Actualizar MDM" con la última versión publicada para "${device.displayName || device.hardwareId || device.id}".`}
            confirmLabel="Actualizar agente"
            onConfirm={() => updateAgentMutation.mutate()}
          />
        </div>
      )}
      {unenrollModalOpen && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/70 p-4">
          <Card className="w-full max-w-md">
            <CardHeader>
              <CardTitle>
                {isUnenrolling ? 'Forzar desvinculación en consola' : 'Desvincular equipo'}
              </CardTitle>
              <CardDescription>
                {isUnenrolling
                  ? `El equipo "${device.displayName || device.hardwareId || device.id}" ya tiene una desvinculación pendiente. Forzarla revocará su token y lo marcará como Desvinculado de inmediato sin esperar conexión.`
                  : `Se enviará la orden de desvinculación a "${device.displayName || device.hardwareId || device.id}" para quitar todas las restricciones (incluido el bloqueo de restablecimiento de fábrica), retirar políticas y liberar el equipo al confirmar.`}
              </CardDescription>
            </CardHeader>
            <CardContent className="space-y-4">
              {!isUnenrolling && (
                <label className="flex items-start gap-2.5 rounded-lg border border-border bg-muted/40 p-3 text-xs cursor-pointer">
                  <input
                    type="checkbox"
                    checked={unenrollForce}
                    onChange={(e) => setUnenrollForce(e.target.checked)}
                    className="mt-0.5 h-4 w-4 accent-primary"
                  />
                  <span>
                    Forzar desvinculación inmediata solo en consola (equipos de prueba o sin conexión)
                  </span>
                </label>
              )}
              <div className="flex justify-end gap-2 pt-2">
                <Button
                  variant="outline"
                  onClick={() => setUnenrollModalOpen(false)}
                  disabled={unenrollMutation.isPending}
                >
                  Cancelar
                </Button>
                <Button
                  variant={unenrollForce || isUnenrolling ? 'destructive' : 'default'}
                  onClick={() => unenrollMutation.mutate(isUnenrolling ? true : unenrollForce)}
                  disabled={unenrollMutation.isPending}
                >
                  {unenrollMutation.isPending
                    ? 'Procesando…'
                    : unenrollForce || isUnenrolling
                      ? 'Forzar desvinculación'
                      : 'Desvincular equipo'}
                </Button>
              </div>
            </CardContent>
          </Card>
        </div>
      )}
    </div>
  )
}
