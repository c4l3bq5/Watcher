import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Ban,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  Code2,
  DownloadCloud,
  Folder,
  FolderPlus,
  FolderTree,
  History,
  Layers,
  Package,
  Plus,
  RotateCcw,
  Save,
  Shield,
  ShieldAlert,
  Sliders,
  Type,
} from 'lucide-react'
import {
  createGroup,
  getDeviceDetail,
  getGroupDetail,
  listCatalogApps,
  listDevices,
  listGroups,
  rollbackGroupPolicy,
  updateGroupAgent,
  updateGroupPolicy,
} from '@/api/client'
import type { GroupSummary } from '@/api/schemas'
import { useSession } from '@/app/session'
import { useReauth } from '@/app/reauth-context'
import { can } from '@/lib/can'
import { formatAppName, isSystemOrOverlayApp } from '@/lib/app-labels'
import { formatLaPaz } from '@/lib/time'
import { ConfirmDialog } from '@/components/ConfirmDialog'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input-badge'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { EmptyState } from '@/components/EmptyState'

type PolicyTab = 'texts' | 'restrictions' | 'blocked' | 'apps' | 'history' | 'json'

const RESTRICTION_GROUPS = [
  {
    title: 'Hardware',
    items: [
      { key: 'disable_camera', label: 'Deshabilitar cámara' },
      { key: 'disable_screen_capture', label: 'Deshabilitar captura de pantalla' },
      { key: 'disallow_bluetooth', label: 'Bloquear Bluetooth' },
      { key: 'disallow_usb_file_transfer', label: 'Bloquear transferencia USB' },
      { key: 'disallow_mount_physical_media', label: 'Bloquear medios físicos / SD' },
      { key: 'disallow_unmute_microphone', label: 'Bloquear desactivar silencio de micrófono' },
    ],
  },
  {
    title: 'Red y conectividad',
    items: [
      { key: 'disallow_airplane_mode', label: 'Bloquear modo avión' },
      { key: 'disallow_config_tethering', label: 'Bloquear compartir internet (hotspot)' },
      { key: 'disallow_config_wifi', label: 'Bloquear configuración de Wi-Fi' },
    ],
  },
  {
    title: 'Seguridad y aplicaciones',
    items: [
      { key: 'disallow_factory_reset', label: 'Bloquear restablecimiento de fábrica' },
      { key: 'disallow_safe_boot', label: 'Bloquear modo seguro' },
      { key: 'disallow_install_unknown_sources', label: 'Bloquear orígenes desconocidos' },
      { key: 'disallow_uninstall_apps', label: 'Bloquear desinstalación de apps' },
      { key: 'disallow_apps_control', label: 'Bloquear control de apps en Ajustes' },
      {
        key: 'disallow_debugging_features',
        label: 'Deshabilitar modo desarrollador y depuración USB (ADB)',
        warning: 'Al activarlo se bloquea el acceso por ADB y las opciones de desarrollador.',
      },
      { key: 'hide_play_store', label: 'Ocultar Google Play Store' },
    ],
  },
  {
    title: 'Sistema y Launcher',
    items: [
      { key: 'custom_launcher_enabled', label: 'Activar Launcher corporativo como HOME' },
      { key: 'disallow_config_date_time', label: 'Bloquear cambio de fecha y hora' },
      { key: 'disallow_config_location', label: 'Bloquear cambio de ubicación' },
      { key: 'disable_status_bar', label: 'Deshabilitar barra de estado' },
      { key: 'disallow_set_wallpaper', label: 'Bloquear cambio de fondo de pantalla' },
    ],
  },
]

const LAUNCHER_TEXT_FIELDS = [
  { key: 'brandBadge', label: 'Insignia de marca', placeholder: 'MDM' },
  { key: 'syncStatusLabel', label: 'Texto de estado junto a insignia', placeholder: 'Ahora (vacío = estado real)' },
  { key: 'greetingOverride', label: 'Saludo fijo (opcional)', placeholder: 'Dejar vacío para saludo automático' },
  { key: 'greetingMorning', label: 'Saludo mañana', placeholder: 'Buenos días' },
  { key: 'greetingAfternoon', label: 'Saludo tarde', placeholder: 'Buenas tardes' },
  { key: 'greetingEvening', label: 'Saludo noche', placeholder: 'Buenas noches' },
  { key: 'tabAll', label: 'Pestaña Todo', placeholder: 'Todo' },
  { key: 'tabApps', label: 'Pestaña Apps', placeholder: 'Apps' },
  { key: 'tabLinks', label: 'Pestaña Enlaces', placeholder: 'Enlaces' },
  { key: 'linksSectionTitle', label: 'Título sección enlaces', placeholder: 'COFAR' },
  { key: 'appsSectionTitle', label: 'Título sección apps', placeholder: 'APLICACIONES' },
  { key: 'supportTitle', label: 'Título diálogo soporte', placeholder: 'WatcherMDM · Soporte' },
]

export function GroupsPage() {
  const qc = useQueryClient()
  const { session } = useSession()
  const { handleError } = useReauth()

  const [selectedId, setSelectedId] = useState<string>('')
  const [expanded, setExpanded] = useState<Record<string, boolean>>({})
  const [tab, setTab] = useState<PolicyTab>('texts')
  const [showCreate, setShowCreate] = useState(false)
  const [newName, setNewName] = useState('')
  const [newDesc, setNewDesc] = useState('')
  const [newKind, setNewKind] = useState<'group' | 'folder' | 'profile'>('group')
  const [newParentId, setNewParentId] = useState('')
  const [draftState, setDraftState] = useState<{
    groupId: string
    policy: Record<string, unknown>
    rawJson: string
    jsonError: string | null
  } | null>(null)
  const [manualPkg, setManualPkg] = useState('')
  const [pkgSearch, setPkgSearch] = useState('')
  const [hideSystemApps, setHideSystemApps] = useState(true)
  const [confirmUpdateGroupAgent, setConfirmUpdateGroupAgent] = useState(false)
  const [feedback, setFeedback] = useState<string | null>(null)

  const { data: groups = [], isLoading } = useQuery({
    queryKey: ['groups'],
    queryFn: listGroups,
  })

  const effectiveGroupId = selectedId || groups[0]?.id || ''

  const { data: groupDetail, isLoading: loadingDetail } = useQuery({
    queryKey: ['group', effectiveGroupId],
    queryFn: () => getGroupDetail(effectiveGroupId),
    enabled: !!effectiveGroupId,
  })

  const { data: groupDevices = [] } = useQuery({
    queryKey: ['devices', effectiveGroupId],
    queryFn: () => listDevices({ groupId: effectiveGroupId }),
    enabled: !!effectiveGroupId,
  })

  const { data: sampleDeviceApps = [] } = useQuery({
    queryKey: ['group-sample-apps', groupDevices[0]?.id],
    queryFn: async () => {
      if (!groupDevices[0]?.id) return []
      const d = await getDeviceDetail(groupDevices[0].id)
      return d.apps
    },
    enabled: !!groupDevices[0]?.id,
  })

  const { data: catalogApps = [] } = useQuery({
    queryKey: ['catalog'],
    queryFn: listCatalogApps,
  })

  const draftPolicy = useMemo(
    () =>
      draftState?.groupId === effectiveGroupId
        ? draftState.policy
        : groupDetail?.policy || {},
    [draftState, effectiveGroupId, groupDetail]
  )
  const rawJson =
    draftState?.groupId === effectiveGroupId
      ? draftState.rawJson
      : JSON.stringify(groupDetail?.policy || {}, null, 2)
  const jsonError = draftState?.groupId === effectiveGroupId ? draftState.jsonError : null

  const setDraftPolicy = (policy: Record<string, unknown>) => {
    setDraftState({
      groupId: effectiveGroupId,
      policy,
      rawJson: JSON.stringify(policy, null, 2),
      jsonError: null,
    })
  }

  const setRawJson = (nextRaw: string) => {
    setDraftState((prev) => ({
      groupId: effectiveGroupId,
      policy: prev?.groupId === effectiveGroupId ? prev.policy : groupDetail?.policy || {},
      rawJson: nextRaw,
      jsonError: prev?.groupId === effectiveGroupId ? prev.jsonError : null,
    }))
  }

  const setJsonError = (err: string | null) => {
    setDraftState((prev) => ({
      groupId: effectiveGroupId,
      policy: prev?.groupId === effectiveGroupId ? prev.policy : groupDetail?.policy || {},
      rawJson:
        prev?.groupId === effectiveGroupId
          ? prev.rawJson
          : JSON.stringify(groupDetail?.policy || {}, null, 2),
      jsonError: err,
    }))
  }

  const createMutation = useMutation({
    mutationFn: () =>
      createGroup({
        name: newName,
        description: newDesc,
        kind: newKind,
        parentId: newParentId || null,
        policy: {},
      }),
    onSuccess: (created) => {
      setShowCreate(false)
      setNewName('')
      setNewDesc('')
      setSelectedId(created.id)
      setFeedback(`Grupo "${created.name}" creado.`)
      qc.invalidateQueries({ queryKey: ['groups'] })
    },
    onError: (err) => {
      if (!handleError(err, () => createMutation.mutate())) {
        setFeedback(`Error creando grupo: ${(err as Error).message}`)
      }
    },
  })

  const savePolicyMutation = useMutation({
    mutationFn: (markLKG: boolean) => {
      let toSave = draftPolicy
      if (tab === 'json') {
        const parsed = JSON.parse(rawJson)
        if (typeof parsed !== 'object' || parsed === null || Array.isArray(parsed)) {
          throw new Error('La política debe ser un objeto JSON')
        }
        toSave = parsed
      }
      return updateGroupPolicy(effectiveGroupId, toSave, markLKG)
    },
    onSuccess: (res) => {
      setFeedback(
        `Política v${res.policyVersion} guardada.${res.warnings?.length ? ' ' + res.warnings.join(' ') : ''}`
      )
      setDraftState(null)
      qc.invalidateQueries({ queryKey: ['group', effectiveGroupId] })
      qc.invalidateQueries({ queryKey: ['groups'] })
    },
    onError: (err, markLKG) => {
      if (!handleError(err, () => savePolicyMutation.mutate(markLKG))) {
        setFeedback(`Error guardando política: ${(err as Error).message}`)
      }
    },
  })

  const rollbackMutation = useMutation({
    mutationFn: (version: number) => rollbackGroupPolicy(effectiveGroupId, version),
    onSuccess: (res) => {
      setFeedback(`Rollback aplicado: ahora vigente v${res.policyVersion}.`)
      setDraftState(null)
      qc.invalidateQueries({ queryKey: ['group', effectiveGroupId] })
      qc.invalidateQueries({ queryKey: ['groups'] })
    },
    onError: (err, version) => {
      if (!handleError(err, () => rollbackMutation.mutate(version))) {
        setFeedback(`Error en rollback: ${(err as Error).message}`)
      }
    },
  })

  const updateGroupAgentMutation = useMutation({
    mutationFn: () => updateGroupAgent(effectiveGroupId),
    onSuccess: (res) => {
      setFeedback(
        `Actualización a v${res.versionName} (${res.versionCode}): ${res.queued} encolados, ${res.skipped} omitidos de ${res.totalDevices} equipos.`
      )
      qc.invalidateQueries({ queryKey: ['devices', effectiveGroupId] })
    },
    onError: (err) => {
      if (!handleError(err, () => updateGroupAgentMutation.mutate())) {
        setFeedback(`Error encolando actualización del grupo: ${(err as Error).message}`)
      }
    },
  })

  const childrenMap = useMemo(() => {
    const map = new Map<string, GroupSummary[]>()
    for (const g of groups) {
      const key = g.parentId || '__root__'
      const list = map.get(key) || []
      list.push(g)
      map.set(key, list)
    }
    return map
  }, [groups])

  const protectedSet = useMemo(() => new Set(session?.protectedPackages || []), [session])

  const blockedPackages = useMemo(() => {
    const b = draftPolicy.blockedPackages
    const h = draftPolicy.hidden_packages
    const arr = Array.isArray(b) ? b : Array.isArray(h) ? h : []
    return arr.filter((x): x is string => typeof x === 'string')
  }, [draftPolicy])

  const setBlockedPackages = (next: string[]) => {
    const filtered = next.filter((p) => !protectedSet.has(p))
    const updated = { ...draftPolicy, blockedPackages: filtered, hidden_packages: filtered }
    setDraftPolicy(updated)
    setRawJson(JSON.stringify(updated, null, 2))
  }

  const managedApps = useMemo(() => {
    const raw = draftPolicy.managedApps
    return Array.isArray(raw) ? (raw as Array<Record<string, unknown>>) : []
  }, [draftPolicy])

  const setManagedAppPolicy = (
    appId: string,
    pkg: string,
    title: string,
    source: string,
    policyMode: 'required' | 'available' | 'none',
    extra?: { url?: string | null; sha256?: string | null; iconUrl?: string | null; objectKey?: string | null; storageProvider?: string }
  ) => {
    const remaining = managedApps.filter((a) => a.packageName !== pkg)
    if (policyMode !== 'none') {
      remaining.push({
        id: appId,
        packageName: pkg,
        title,
        source,
        policy: policyMode,
        ...(extra?.url ? { url: extra.url } : {}),
        ...(extra?.sha256 ? { sha256: extra.sha256 } : {}),
        ...(extra?.iconUrl ? { iconUrl: extra.iconUrl } : {}),
        ...(extra?.objectKey ? { objectKey: extra.objectKey } : {}),
        ...(extra?.storageProvider ? { storageProvider: extra.storageProvider } : {}),
      })
    }
    const updated = { ...draftPolicy, managedApps: remaining }
    setDraftPolicy(updated)
    setRawJson(JSON.stringify(updated, null, 2))
  }

  const launcherTexts = useMemo(() => {
    const l = (draftPolicy.launcher as Record<string, unknown> | undefined) || {}
    return ((l.texts as Record<string, string> | undefined) || {}) as Record<string, string>
  }, [draftPolicy])

  const updateLauncherText = (key: string, value: string) => {
    const l = { ...((draftPolicy.launcher as Record<string, unknown>) || {}) }
    const t = { ...((l.texts as Record<string, string>) || {}), [key]: value }
    const updated = { ...draftPolicy, launcher: { ...l, texts: t } }
    setDraftPolicy(updated)
    setRawJson(JSON.stringify(updated, null, 2))
  }

  const toggleBool = (key: string) => {
    const updated = { ...draftPolicy, [key]: !draftPolicy[key] }
    setDraftPolicy(updated)
    setRawJson(JSON.stringify(updated, null, 2))
  }

  const renderTree = (parentKey: string, depth = 0) => {
    const nodes = childrenMap.get(parentKey) || []
    return nodes.map((node) => {
      const kids = childrenMap.get(node.id) || []
      const isExpanded = expanded[node.id] ?? true
      const isSelected = effectiveGroupId === node.id
      return (
        <div key={node.id}>
          <div
            onClick={() => setSelectedId(node.id)}
            style={{ paddingLeft: `${depth * 14 + 8}px` }}
            className={`flex items-center justify-between pr-2 py-1.5 rounded-md cursor-pointer text-sm transition-colors ${
              isSelected ? 'bg-primary text-primary-foreground font-medium' : 'hover:bg-accent text-foreground'
            }`}
          >
            <div className="flex items-center gap-1.5 min-w-0">
              {kids.length > 0 ? (
                <button
                  type="button"
                  onClick={(e) => {
                    e.stopPropagation()
                    setExpanded((prev) => ({ ...prev, [node.id]: !isExpanded }))
                  }}
                  className="p-0.5"
                >
                  {isExpanded ? <ChevronDown className="w-3.5 h-3.5" /> : <ChevronRight className="w-3.5 h-3.5" />}
                </button>
              ) : (
                <span className="w-4" />
              )}
              {node.kind === 'folder' ? (
                <Folder className="w-4 h-4 shrink-0" />
              ) : (
                <Layers className="w-4 h-4 shrink-0" />
              )}
              <span className="truncate">{node.name}</span>
            </div>
            <span className={`text-xs px-1.5 py-0.5 rounded-full ${isSelected ? 'bg-black/20' : 'bg-muted text-muted-foreground'}`}>
              {node.deviceCount}
            </span>
          </div>
          {kids.length > 0 && isExpanded && renderTree(node.id, depth + 1)}
        </div>
      )
    })
  }

  return (
    <div className="space-y-6">
      <div className="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-4">
        <div>
          <h1 className="text-2xl font-bold flex items-center gap-2">
            <FolderTree className="w-6 h-6 text-primary" />
            Grupos y políticas
          </h1>
          <p className="text-muted-foreground text-sm">
            Estructura jerárquica estilo Active Directory y editor de política v6.
          </p>
        </div>
        <Button onClick={() => setShowCreate((v) => !v)} className="inline-flex items-center gap-2">
          <FolderPlus className="w-4 h-4" />
          Nuevo grupo / carpeta
        </Button>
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

      {showCreate && (
        <Card>
          <CardHeader>
            <CardTitle className="text-base">Crear grupo o carpeta</CardTitle>
          </CardHeader>
          <CardContent>
            <form
              onSubmit={(e) => {
                e.preventDefault()
                createMutation.mutate()
              }}
              className="grid grid-cols-1 md:grid-cols-4 gap-4"
            >
              <div>
                <label className="text-xs text-muted-foreground">Nombre</label>
                <Input value={newName} onChange={(e) => setNewName(e.target.value)} required placeholder="Ej. Sucursal Norte" />
              </div>
              <div>
                <label className="text-xs text-muted-foreground">Tipo</label>
                <select
                  value={newKind}
                  onChange={(e) => setNewKind(e.target.value as 'group' | 'folder' | 'profile')}
                  className="w-full bg-card border border-input rounded-md px-3 py-2 text-sm"
                >
                  <option value="group">Grupo</option>
                  <option value="folder">Carpeta (OU)</option>
                  <option value="profile">Perfil</option>
                </select>
              </div>
              <div>
                <label className="text-xs text-muted-foreground">Carpeta padre</label>
                <select
                  value={newParentId}
                  onChange={(e) => setNewParentId(e.target.value)}
                  className="w-full bg-card border border-input rounded-md px-3 py-2 text-sm"
                >
                  <option value="">Raíz</option>
                  {groups.map((g) => (
                    <option key={g.id} value={g.id}>
                      {g.name}
                    </option>
                  ))}
                </select>
              </div>
              <div>
                <label className="text-xs text-muted-foreground">Descripción</label>
                <Input value={newDesc} onChange={(e) => setNewDesc(e.target.value)} placeholder="Opcional" />
              </div>
              <div className="md:col-span-4 flex justify-end gap-2">
                <Button type="button" variant="outline" onClick={() => setShowCreate(false)}>
                  Cancelar
                </Button>
                <Button type="submit" disabled={createMutation.isPending}>
                  {createMutation.isPending ? 'Creando…' : 'Crear'}
                </Button>
              </div>
            </form>
          </CardContent>
        </Card>
      )}

      <div className="grid grid-cols-1 lg:grid-cols-12 gap-6">
        <Card className="lg:col-span-4 xl:col-span-3">
          <CardHeader className="pb-3">
            <CardTitle className="text-base">Directorio de grupos</CardTitle>
            <CardDescription>{groups.length} grupos registrados</CardDescription>
          </CardHeader>
          <CardContent className="space-y-1">
            {isLoading ? (
              <p className="text-sm text-muted-foreground">Cargando árbol…</p>
            ) : groups.length === 0 ? (
              <EmptyState title="Sin grupos" />
            ) : (
              renderTree('__root__')
            )}
          </CardContent>
        </Card>

        <div className="lg:col-span-8 xl:col-span-9 space-y-4">
          {!effectiveGroupId || loadingDetail || !groupDetail ? (
            <Card className="p-8 text-center text-muted-foreground">
              {loadingDetail ? 'Cargando política del grupo…' : 'Selecciona un grupo del árbol'}
            </Card>
          ) : (
            <Card>
              <CardHeader className="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-3 border-b border-border pb-4">
                <div>
                  <CardTitle>{groupDetail.name}</CardTitle>
                  <CardDescription>
                    Versión vigente: v{groupDetail.policyVersion} · {groupDetail.deviceCount} equipos ·{' '}
                    {groupDetail.description || 'Sin descripción'}
                  </CardDescription>
                </div>
                <div className="flex flex-wrap gap-2">
                  {can(session, 'devices.update_agent', groupDetail.id) && (
                    <Button
                      size="sm"
                      variant="outline"
                      onClick={() => setConfirmUpdateGroupAgent(true)}
                      disabled={updateGroupAgentMutation.isPending}
                      className="inline-flex items-center gap-1.5"
                    >
                      <DownloadCloud className="w-4 h-4" />
                      Actualizar agente ahora
                    </Button>
                  )}
                  <Button
                    size="sm"
                    variant="outline"
                    onClick={() => savePolicyMutation.mutate(false)}
                    disabled={savePolicyMutation.isPending}
                    className="inline-flex items-center gap-1.5"
                  >
                    <Save className="w-4 h-4" />
                    Guardar política
                  </Button>
                  <Button
                    size="sm"
                    onClick={() => savePolicyMutation.mutate(true)}
                    disabled={savePolicyMutation.isPending}
                    className="inline-flex items-center gap-1.5"
                  >
                    <Shield className="w-4 h-4" />
                    Guardar y marcar LKG
                  </Button>
                </div>
              </CardHeader>

              <div className="flex overflow-x-auto gap-1 px-6 pt-3 border-b border-border">
                {[
                  { id: 'texts', label: 'Textos del Launcher', icon: Type },
                  { id: 'restrictions', label: 'Hardware y Restricciones', icon: Sliders },
                  { id: 'blocked', label: 'Apps bloqueadas', icon: Ban },
                  { id: 'apps', label: 'Apps desplegadas', icon: Package },
                  { id: 'history', label: 'Historial / Rollback', icon: History },
                  { id: 'json', label: 'JSON avanzado', icon: Code2 },
                ].map((t) => {
                  const Icon = t.icon
                  const active = tab === t.id
                  return (
                    <button
                      key={t.id}
                      onClick={() => setTab(t.id as PolicyTab)}
                      className={`inline-flex items-center gap-1.5 px-3 py-2 text-xs font-medium border-b-2 whitespace-nowrap transition-colors ${
                        active
                          ? 'border-primary text-primary'
                          : 'border-transparent text-muted-foreground hover:text-foreground'
                      }`}
                    >
                      <Icon className="w-3.5 h-3.5" />
                      {t.label}
                    </button>
                  )
                })}
              </div>

              <CardContent className="pt-6">
                {tab === 'texts' && (
                  <div className="space-y-6">
                    <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
                      {LAUNCHER_TEXT_FIELDS.map((f) => (
                        <div key={f.key}>
                          <label className="text-xs text-muted-foreground">{f.label}</label>
                          <Input
                            value={launcherTexts[f.key] || ''}
                            onChange={(e) => updateLauncherText(f.key, e.target.value)}
                            placeholder={f.placeholder}
                          />
                        </div>
                      ))}
                    </div>

                    <div className="border-t border-border pt-5 space-y-4">
                      <div>
                        <h3 className="text-sm font-semibold">Mensajes de administración del dispositivo (Android)</h3>
                        <p className="text-xs text-muted-foreground mt-0.5">
                          Nota: en Samsung One UI la frase &ldquo;Este dispositivo pertenece a tu organización&rdquo; puede permanecer fija en la cortina; el texto personalizado se refleja al pulsar (i) o en Ajustes.
                        </p>
                      </div>
                      <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
                        <div>
                          <label className="text-xs text-muted-foreground">Nombre de la organización</label>
                          <Input
                            value={String(draftPolicy.organization_name ?? '')}
                            onChange={(e) => {
                              const updated = { ...draftPolicy, organization_name: e.target.value }
                              setDraftPolicy(updated)
                              setRawJson(JSON.stringify(updated, null, 2))
                            }}
                            placeholder="Ej. COFAR S.A."
                          />
                        </div>
                        <div>
                          <label className="text-xs text-muted-foreground">Info en pantalla de bloqueo</label>
                          <Input
                            value={String(draftPolicy.lock_screen_info ?? '')}
                            onChange={(e) => {
                              const updated = { ...draftPolicy, lock_screen_info: e.target.value }
                              setDraftPolicy(updated)
                              setRawJson(JSON.stringify(updated, null, 2))
                            }}
                            placeholder="Ej. Si se extravía contactar a TI"
                          />
                        </div>
                        <div>
                          <label className="text-xs text-muted-foreground">Mensaje corto de soporte</label>
                          <Input
                            value={String(draftPolicy.short_support_message ?? '')}
                            onChange={(e) => {
                              const updated = { ...draftPolicy, short_support_message: e.target.value }
                              setDraftPolicy(updated)
                              setRawJson(JSON.stringify(updated, null, 2))
                            }}
                            placeholder="Ej. Configurado por TI"
                          />
                        </div>
                        <div>
                          <label className="text-xs text-muted-foreground">Mensaje largo de soporte</label>
                          <Input
                            value={String(draftPolicy.long_support_message ?? '')}
                            onChange={(e) => {
                              const updated = { ...draftPolicy, long_support_message: e.target.value }
                              setDraftPolicy(updated)
                              setRawJson(JSON.stringify(updated, null, 2))
                            }}
                            placeholder="Ej. Para asistencia comunícate con mesa de ayuda"
                          />
                        </div>
                      </div>
                    </div>
                  </div>
                )}

                {tab === 'restrictions' && (
                  <div className="space-y-6">
                    <div className="max-w-xs">
                      <label className="text-xs text-muted-foreground">Intervalo de check-in (segundos, 30–3600)</label>
                      <Input
                        type="number"
                        min={30}
                        max={3600}
                        value={Number(draftPolicy.checkin_interval_sec ?? 300)}
                        onChange={(e) => {
                          const updated = { ...draftPolicy, checkin_interval_sec: Number(e.target.value) || 300 }
                          setDraftPolicy(updated)
                          setRawJson(JSON.stringify(updated, null, 2))
                        }}
                      />
                    </div>
                    <div className="grid grid-cols-1 md:grid-cols-2 gap-6">
                      {RESTRICTION_GROUPS.map((grp) => (
                        <div key={grp.title} className="space-y-3 border border-border rounded-lg p-4">
                          <h3 className="text-sm font-semibold text-primary">{grp.title}</h3>
                          <div className="space-y-2">
                            {grp.items.map((item) => {
                              const checked = Boolean(draftPolicy[item.key])
                              const warning = 'warning' in item ? (item as { warning?: string }).warning : undefined
                              return (
                                <div key={item.key} className="space-y-1">
                                  <label className="flex items-center justify-between gap-3 text-sm cursor-pointer">
                                    <span>{item.label}</span>
                                    <input
                                      type="checkbox"
                                      checked={checked}
                                      onChange={() => toggleBool(item.key)}
                                      className="h-4 w-4 accent-primary"
                                    />
                                  </label>
                                  {warning && checked && (
                                    <p className="text-xs text-amber-700 bg-amber/10 border border-amber/20 rounded px-2 py-1">
                                      {warning}
                                    </p>
                                  )}
                                </div>
                              )
                            })}
                          </div>
                        </div>
                      ))}
                    </div>
                  </div>
                )}

                {tab === 'blocked' && (
                  <div className="space-y-4">
                    <div className="flex flex-col sm:flex-row gap-2">
                      <Input
                        value={manualPkg}
                        onChange={(e) => setManualPkg(e.target.value)}
                        placeholder="Agregar packageName manualmente (ej. com.facebook.katana)"
                      />
                      <Button
                        type="button"
                        onClick={() => {
                          const pkg = manualPkg.trim()
                          if (!pkg) return
                          if (protectedSet.has(pkg)) {
                            setFeedback(`El paquete ${pkg} está protegido y no puede bloquearse.`)
                            return
                          }
                          if (!blockedPackages.includes(pkg)) {
                            setBlockedPackages([...blockedPackages, pkg])
                          }
                          setManualPkg('')
                        }}
                        className="inline-flex items-center gap-1.5"
                      >
                        <Plus className="w-4 h-4" />
                        Bloquear paquete
                      </Button>
                    </div>

                    {blockedPackages.length > 0 && (
                      <div className="flex flex-wrap gap-2">
                        {blockedPackages.map((pkg) => (
                          <span
                            key={pkg}
                            className="inline-flex items-center gap-2 text-xs font-mono bg-destructive/15 text-destructive border border-destructive/30 px-2.5 py-1 rounded-full"
                          >
                            {pkg}
                            <button
                              type="button"
                              onClick={() => setBlockedPackages(blockedPackages.filter((p) => p !== pkg))}
                              className="hover:underline"
                            >
                              Quitar
                            </button>
                          </span>
                        ))}
                      </div>
                    )}

                    <div className="border-t border-border pt-4 space-y-2">
                      <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
                        <label className="inline-flex items-center gap-2 text-xs text-muted-foreground cursor-pointer">
                          <input
                            type="checkbox"
                            checked={hideSystemApps}
                            onChange={(e) => setHideSystemApps(e.target.checked)}
                            className="h-4 w-4 accent-primary"
                          />
                          Ocultar apps de sistema y overlays RRO
                        </label>
                        <Input
                          className="max-w-xs"
                          value={pkgSearch}
                          onChange={(e) => setPkgSearch(e.target.value)}
                          placeholder="Buscar nombre o paquete..."
                        />
                      </div>
                      <div className="max-h-64 overflow-y-auto border border-border rounded-lg divide-y divide-border">
                        {sampleDeviceApps
                          .filter((a) => {
                            if (hideSystemApps && isSystemOrOverlayApp(a.package, a.isSystem)) return false
                            const q = pkgSearch.toLowerCase()
                            if (!q) return true
                            const friendly = formatAppName(a.package, a.appLabel).toLowerCase()
                            return friendly.includes(q) || a.package.toLowerCase().includes(q)
                          })
                          .map((a) => {
                            const isProtected = protectedSet.has(a.package)
                            const isBlocked = blockedPackages.includes(a.package)
                            const friendly = formatAppName(a.package, a.appLabel)
                            return (
                              <div key={a.package} className="flex items-center justify-between px-3 py-2 text-xs">
                                <div title={a.package} className="min-w-0 pr-2">
                                  <div className="font-medium text-sm truncate">{friendly}</div>
                                  <div className="font-mono text-[11px] text-muted-foreground truncate">{a.package}</div>
                                </div>
                                {isProtected ? (
                                  <span className="inline-flex items-center gap-1 text-muted-foreground">
                                    <ShieldAlert className="w-3.5 h-3.5" />
                                    Protegida
                                  </span>
                                ) : (
                                  <Button
                                    size="sm"
                                    variant={isBlocked ? 'destructive' : 'outline'}
                                    onClick={() =>
                                      setBlockedPackages(
                                        isBlocked
                                          ? blockedPackages.filter((p) => p !== a.package)
                                          : [...blockedPackages, a.package]
                                      )
                                    }
                                  >
                                    {isBlocked ? 'Desbloquear' : 'Bloquear'}
                                  </Button>
                                )}
                              </div>
                            )
                          })}
                      </div>
                    </div>
                  </div>
                )}

                {tab === 'apps' && (
                  <div className="space-y-3">
                    {catalogApps.length === 0 ? (
                      <EmptyState
                        title="Catálogo vacío"
                        description="Agrega APKs propias o apps de Play Store en la sección Catálogo de apps."
                      />
                    ) : (
                      <div className="divide-y divide-border border border-border rounded-lg">
                        {catalogApps.map((app) => {
                          const assigned = managedApps.find((m) => m.packageName === app.packageName)
                          const mode = (assigned?.policy as 'required' | 'available' | undefined) || 'none'
                          return (
                            <div key={app.id} className="flex flex-col sm:flex-row sm:items-center justify-between gap-3 p-3">
                              <div>
                                <p className="text-sm font-medium">{app.displayName}</p>
                                <p className="text-xs text-muted-foreground font-mono">
                                  {app.packageName} · {app.source === 'play_store' ? 'Play Store' : 'APK propia'}
                                </p>
                              </div>
                              <select
                                value={mode}
                                onChange={(e) =>
                                  setManagedAppPolicy(
                                    app.id,
                                    app.packageName,
                                    app.displayName,
                                    app.source,
                                    e.target.value as 'required' | 'available' | 'none',
                                    {
                                      url: app.downloadUrl,
                                      sha256: app.sha256,
                                      iconUrl: app.iconUrl,
                                      objectKey: app.objectKey,
                                      storageProvider: app.storageProvider,
                                    }
                                  )
                                }
                                className="bg-card border border-input rounded-md px-3 py-1.5 text-xs"
                              >
                                <option value="none">No asignada</option>
                                <option value="available">Disponible en autoservicio</option>
                                <option value="required">Obligatoria (auto-instalar)</option>
                              </select>
                            </div>
                          )
                        })}
                      </div>
                    )}
                  </div>
                )}

                {tab === 'history' && (
                  <div className="space-y-2">
                    {groupDetail.versions.map((v) => (
                      <div
                        key={v.id}
                        className="flex items-center justify-between p-3 border border-border rounded-lg text-sm"
                      >
                        <div>
                          <span className="font-semibold">v{v.version}</span>
                          {v.isLastKnownGood && (
                            <span className="ml-2 text-xs bg-primary/15 text-primary px-2 py-0.5 rounded-full">
                              LKG
                            </span>
                          )}
                          <p className="text-xs text-muted-foreground mt-0.5">
                            {formatLaPaz(v.createdAt)} · {v.policyHash.slice(0, 12)}…
                          </p>
                        </div>
                        <Button
                          size="sm"
                          variant="outline"
                          onClick={() => rollbackMutation.mutate(v.version)}
                          disabled={rollbackMutation.isPending || v.version === groupDetail.policyVersion}
                          className="inline-flex items-center gap-1.5"
                        >
                          <RotateCcw className="w-3.5 h-3.5" />
                          Restaurar
                        </Button>
                      </div>
                    ))}
                  </div>
                )}

                {tab === 'json' && (
                  <div className="space-y-2">
                    {jsonError && <p className="text-xs text-destructive">{jsonError}</p>}
                    <textarea
                      value={rawJson}
                      onChange={(e) => {
                        setRawJson(e.target.value)
                        try {
                          const parsed = JSON.parse(e.target.value)
                          setDraftPolicy(parsed)
                          setJsonError(null)
                        } catch {
                          setJsonError('JSON inválido')
                        }
                      }}
                      rows={18}
                      className="w-full font-mono text-xs bg-background border border-input rounded-lg p-3 focus:outline-none focus:ring-2 focus:ring-ring"
                    />
                  </div>
                )}
              </CardContent>
            </Card>
          )}
        </div>
      </div>
      {confirmUpdateGroupAgent && groupDetail && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/70 p-4">
          <ConfirmDialog
            open={confirmUpdateGroupAgent}
            onOpenChange={setConfirmUpdateGroupAgent}
            title="Actualizar agente en grupo"
            description={`Se encolará update_watcher con la última versión publicada para los equipos desactualizados del grupo "${groupDetail.name}".`}
            confirmLabel="Actualizar grupo"
            onConfirm={() => updateGroupAgentMutation.mutate()}
          />
        </div>
      )}
    </div>
  )
}
