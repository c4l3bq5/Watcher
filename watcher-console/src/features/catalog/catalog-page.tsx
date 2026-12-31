import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  CheckCircle2,
  Edit3,
  ExternalLink,
  Package,
  Plus,
  Rocket,
  Search,
  Store,
  Trash2,
  Upload,
} from 'lucide-react'
import {
  addPlayStoreApp,
  deleteCatalogApp,
  deployCatalogApp,
  listCatalogApps,
  listGroups,
  presignUpload,
  registerExternalAPK,
  searchPlayStore,
  updateCatalogApp,
  uploadAPK,
} from '@/api/client'
import type { PlayStoreAppResult } from '@/api/schemas'
import { useReauth } from '@/app/reauth-context'
import { ApiError } from '@/lib/errors'
import {
  computeSha256Hex,
  uploadFileToPresignedUrl,
  uploadFileViaBackendFallback,
} from '@/lib/r2-upload'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input-badge'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { EmptyState } from '@/components/EmptyState'

export function CatalogPage() {
  const qc = useQueryClient()
  const { handleError } = useReauth()

  const [tab, setTab] = useState<'custom' | 'play'>('custom')
  const [feedback, setFeedback] = useState<string | null>(null)

  // Custom APK upload / external URL
  const [apkFile, setApkFile] = useState<File | null>(null)
  const [apkTitle, setApkTitle] = useState('')
  const [apkPkg, setApkPkg] = useState('')
  const [apkVersion, setApkVersion] = useState('')
  const [extUrl, setExtUrl] = useState('')
  const [uploadPct, setUploadPct] = useState<number | null>(null)
  const [uploadStatus, setUploadStatus] = useState<string | null>(null)

  // Inline rename
  const [editingId, setEditingId] = useState<string | null>(null)
  const [editingName, setEditingName] = useState('')

  // Play Store search
  const [playQuery, setPlayQuery] = useState('')
  const [playResults, setPlayResults] = useState<PlayStoreAppResult[]>([])

  // Deploy target group
  const [deployGroupByApp, setDeployGroupByApp] = useState<Record<string, string>>({})

  const { data: apps = [], isLoading } = useQuery({
    queryKey: ['catalog'],
    queryFn: listCatalogApps,
  })

  const { data: groups = [] } = useQuery({
    queryKey: ['groups'],
    queryFn: listGroups,
  })

  const customApps = apps.filter((a) => a.source !== 'play_store')
  const playApps = apps.filter((a) => a.source === 'play_store')

  const uploadMutation = useMutation({
    mutationFn: async () => {
      if (apkFile) {
        const baseName = apkFile.name.replace(/\.apk$/i, '')
        const resolvedTitle = apkTitle.trim() || baseName
        const sha256 = await computeSha256Hex(apkFile)
        try {
          setUploadPct(0)
          setUploadStatus('Subiendo directo a R2…')
          const presign = await presignUpload({
            kind: 'apk',
            filename: apkFile.name,
            contentType: 'application/vnd.android.package-archive',
            sizeBytes: apkFile.size,
          })
          try {
            await uploadFileToPresignedUrl(presign.uploadUrl, apkFile, presign.contentType, setUploadPct)
            return await registerExternalAPK({
              packageName: '',
              title: resolvedTitle,
              externalUrl: presign.publicUrl || '',
              objectKey: presign.objectKey,
              storageProvider: 'r2',
              sha256,
              sizeBytes: apkFile.size,
              versionName: '',
            })
          } catch (directErr) {
            const reason = (directErr as Error).message || 'error de red'
            setUploadPct(0)
            setUploadStatus(`Subida directa a R2 falló (${reason}); reintentando por respaldo del backend…`)
            const fb = await uploadFileViaBackendFallback(
              {
                kind: 'apk',
                file: apkFile,
                expectedSha256: sha256,
              },
              setUploadPct
            )
            setUploadStatus(`Subido vía respaldo del backend (${reason}).`)
            return await registerExternalAPK({
              packageName: fb.packageName || '',
              title: resolvedTitle,
              externalUrl: fb.publicUrl || '',
              objectKey: fb.objectKey,
              storageProvider: 'r2',
              sha256: fb.sha256,
              sizeBytes: fb.sizeBytes,
              versionName: fb.versionName || '',
              versionCode: fb.versionCode || undefined,
            })
          }
        } catch (err) {
          if (err instanceof ApiError && err.status === 503) {
            setUploadStatus('R2 no configurado; subiendo al almacenamiento del backend…')
            const fd = new FormData()
            fd.append('file', apkFile)
            fd.append('title', resolvedTitle)
            return uploadAPK(fd)
          }
          throw err
        } finally {
          setUploadPct(null)
        }
      }
      return registerExternalAPK({
        packageName: apkPkg.trim(),
        title: apkTitle.trim(),
        externalUrl: extUrl.trim(),
        versionName: apkVersion.trim(),
      })
    },
    onSuccess: () => {
      setApkFile(null)
      setApkTitle('')
      setApkPkg('')
      setApkVersion('')
      setExtUrl('')
      setFeedback(uploadStatus ? `APK registrado en el catálogo. ${uploadStatus}` : 'APK registrado en el catálogo.')
      setUploadStatus(null)
      qc.invalidateQueries({ queryKey: ['catalog'] })
    },
    onError: (err) => {
      if (!handleError(err, () => uploadMutation.mutate())) {
        setFeedback(`Error registrando APK: ${(err as Error).message}`)
      }
    },
  })

  const renameMutation = useMutation({
    mutationFn: ({ id, displayName }: { id: string; displayName: string }) =>
      updateCatalogApp(id, { displayName }),
    onSuccess: () => {
      setEditingId(null)
      setFeedback('Nombre visible actualizado.')
      qc.invalidateQueries({ queryKey: ['catalog'] })
    },
    onError: (err, vars) => {
      if (!handleError(err, () => renameMutation.mutate(vars))) {
        setFeedback(`Error renombrando app: ${(err as Error).message}`)
      }
    },
  })

  const deleteMutation = useMutation({
    mutationFn: (id: string) => deleteCatalogApp(id),
    onSuccess: () => {
      setFeedback('Aplicación eliminada del catálogo.')
      qc.invalidateQueries({ queryKey: ['catalog'] })
    },
    onError: (err, id) => {
      if (!handleError(err, () => deleteMutation.mutate(id))) {
        setFeedback(`Error eliminando app: ${(err as Error).message}`)
      }
    },
  })

  const deployMutation = useMutation({
    mutationFn: ({ appId, groupId }: { appId: string; groupId: string }) =>
      deployCatalogApp(appId, groupId),
    onSuccess: (res) => {
      setFeedback(`Despliegue encolado para ${res.queued} equipos del grupo.`)
    },
    onError: (err, vars) => {
      if (!handleError(err, () => deployMutation.mutate(vars))) {
        setFeedback(`Error desplegando: ${(err as Error).message}`)
      }
    },
  })

  const searchPlayMutation = useMutation({
    mutationFn: () => searchPlayStore(playQuery),
    onSuccess: (res) => setPlayResults(res),
    onError: (err) => setFeedback(`Error buscando en Play Store: ${(err as Error).message}`),
  })

  const addPlayMutation = useMutation({
    mutationFn: (item: PlayStoreAppResult) => addPlayStoreApp(item),
    onSuccess: (added) => {
      setFeedback(`"${added.displayName}" agregada al catálogo.`)
      qc.invalidateQueries({ queryKey: ['catalog'] })
    },
    onError: (err, item) => {
      if (!handleError(err, () => addPlayMutation.mutate(item))) {
        setFeedback(`Error agregando app: ${(err as Error).message}`)
      }
    },
  })

  const renderAppRow = (app: (typeof apps)[number]) => {
    const selectedGroup = deployGroupByApp[app.id] || groups[0]?.id || ''
    const isEditing = editingId === app.id

    return (
      <div key={app.id} className="flex flex-col lg:flex-row lg:items-center justify-between gap-4 p-4 border-b border-border last:border-b-0">
        <div className="flex items-start gap-3 min-w-0">
          {app.iconUrl ? (
            <img src={app.iconUrl} alt="" className="w-10 h-10 rounded-lg object-cover shrink-0 bg-muted" />
          ) : (
            <div className="w-10 h-10 rounded-lg bg-muted flex items-center justify-center shrink-0">
              <Package className="w-5 h-5 text-muted-foreground" />
            </div>
          )}
          <div className="min-w-0">
            {isEditing ? (
              <div className="flex items-center gap-2">
                <Input
                  value={editingName}
                  onChange={(e) => setEditingName(e.target.value)}
                  className="h-8 text-sm"
                />
                <Button
                  size="sm"
                  onClick={() => renameMutation.mutate({ id: app.id, displayName: editingName })}
                  disabled={renameMutation.isPending}
                >
                  Guardar
                </Button>
                <Button size="sm" variant="outline" onClick={() => setEditingId(null)}>
                  Cancelar
                </Button>
              </div>
            ) : (
              <div className="flex items-center gap-2">
                <p className="font-medium truncate">{app.displayName}</p>
                <button
                  onClick={() => {
                    setEditingId(app.id)
                    setEditingName(app.displayName)
                  }}
                  className="text-muted-foreground hover:text-foreground"
                  title="Editar nombre visible"
                >
                  <Edit3 className="w-3.5 h-3.5" />
                </button>
              </div>
            )}
            <p className="text-xs text-muted-foreground font-mono truncate">{app.packageName}</p>
            <div className="flex flex-wrap gap-3 text-xs text-muted-foreground mt-1">
              {app.versionName && <span>Versión: {app.versionName}</span>}
              {app.sha256 && <span className="font-mono">SHA-256: {app.sha256.slice(0, 12)}…</span>}
              {app.sizeBytes && <span>{(app.sizeBytes / (1024 * 1024)).toFixed(1)} MB</span>}
            </div>
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-2 shrink-0">
          {groups.length > 0 && (
            <>
              <select
                value={selectedGroup}
                onChange={(e) =>
                  setDeployGroupByApp((prev) => ({ ...prev, [app.id]: e.target.value }))
                }
                className="bg-card border border-input rounded-md px-2.5 py-1.5 text-xs"
              >
                {groups.map((g) => (
                  <option key={g.id} value={g.id}>
                    {g.name}
                  </option>
                ))}
              </select>
              <Button
                size="sm"
                variant="outline"
                onClick={() => deployMutation.mutate({ appId: app.id, groupId: selectedGroup })}
                disabled={deployMutation.isPending || !selectedGroup}
                className="inline-flex items-center gap-1.5"
              >
                <Rocket className="w-3.5 h-3.5" />
                Desplegar
              </Button>
            </>
          )}
          <Button
            size="sm"
            variant="ghost"
            onClick={() => deleteMutation.mutate(app.id)}
            disabled={deleteMutation.isPending}
            className="text-destructive hover:bg-destructive/10"
          >
            <Trash2 className="w-4 h-4" />
          </Button>
        </div>
      </div>
    )
  }

  return (
    <div className="space-y-6">
      <div>
        <h1 className="text-2xl font-bold flex items-center gap-2">
          <Package className="w-6 h-6 text-primary" />
          Catálogo de aplicaciones
        </h1>
        <p className="text-muted-foreground text-sm">
          Gestiona APKs propias y aplicaciones de Google Play Store (vía gplayapi).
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

      <div className="flex gap-4 border-b border-border">
        <button
          onClick={() => setTab('custom')}
          className={`pb-2 text-sm font-medium border-b-2 inline-flex items-center gap-2 ${
            tab === 'custom' ? 'border-primary text-primary' : 'border-transparent text-muted-foreground'
          }`}
        >
          <Upload className="w-4 h-4" />
          APKs propias ({customApps.length})
        </button>
        <button
          onClick={() => setTab('play')}
          className={`pb-2 text-sm font-medium border-b-2 inline-flex items-center gap-2 ${
            tab === 'play' ? 'border-primary text-primary' : 'border-transparent text-muted-foreground'
          }`}
        >
          <Store className="w-4 h-4" />
          Play Store ({playApps.length})
        </button>
      </div>

      {tab === 'custom' ? (
        <div className="space-y-6">
          <Card>
            <CardHeader>
              <CardTitle className="text-base">Subir o registrar APK propia</CardTitle>
              <CardDescription>
                Sube un archivo .apk (el packageName y la versión se detectan automáticamente) o registra una URL externa.
              </CardDescription>
            </CardHeader>
            <CardContent>
              <form
                onSubmit={(e) => {
                  e.preventDefault()
                  uploadMutation.mutate()
                }}
                className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-4"
              >
                <div>
                  <label className="text-xs text-muted-foreground">Archivo APK (opcional si usas URL)</label>
                  <input
                    type="file"
                    accept=".apk"
                    onChange={(e) => {
                      const file = e.target.files?.[0] || null
                      setApkFile(file)
                      if (file) {
                        const suggested = file.name.replace(/\.apk$/i, '')
                        setApkTitle((prev) => (prev.trim() ? prev : suggested))
                      }
                    }}
                    className="block w-full text-xs text-muted-foreground file:mr-3 file:py-1.5 file:px-3 file:rounded-md file:border-0 file:bg-secondary file:text-foreground"
                  />
                </div>
                <div>
                  <label className="text-xs text-muted-foreground">Nombre visible</label>
                  <Input
                    value={apkTitle}
                    onChange={(e) => setApkTitle(e.target.value)}
                    placeholder={apkFile ? apkFile.name.replace(/\.apk$/i, '') : 'Ej. Ventas Móvil'}
                    required={!apkFile}
                  />
                </div>
                <div>
                  <label className="text-xs text-muted-foreground">
                    Package name {apkFile ? '(automático)' : ''}
                  </label>
                  <Input
                    value={apkFile ? '' : apkPkg}
                    onChange={(e) => setApkPkg(e.target.value)}
                    placeholder={apkFile ? 'Se detectará automáticamente del APK' : 'com.empresa.app'}
                    disabled={!!apkFile}
                    required={!apkFile}
                  />
                </div>
                <div>
                  <label className="text-xs text-muted-foreground">
                    Versión {apkFile ? '(automática)' : ''}
                  </label>
                  <Input
                    value={apkFile ? '' : apkVersion}
                    onChange={(e) => setApkVersion(e.target.value)}
                    placeholder={apkFile ? 'Se detectará automáticamente del APK' : '1.0.0'}
                    disabled={!!apkFile}
                    required={!apkFile}
                  />
                </div>
                <div className="md:col-span-2">
                  <label className="text-xs text-muted-foreground">URL externa (si no subes archivo)</label>
                  <Input
                    value={extUrl}
                    onChange={(e) => setExtUrl(e.target.value)}
                    placeholder="https://..."
                    disabled={!!apkFile}
                    required={!apkFile}
                  />
                </div>
                <div className="lg:col-span-3 flex items-center justify-between gap-4">
                  {uploadPct !== null ? (
                    <div className="flex-1 max-w-xs space-y-1">
                      <div className="h-2 rounded-full bg-muted overflow-hidden">
                        <div className="h-full bg-primary transition-all" style={{ width: `${uploadPct}%` }} />
                      </div>
                      <p className="text-xs text-muted-foreground">
                        {uploadStatus || 'Subiendo…'} {uploadPct}%
                      </p>
                    </div>
                  ) : (
                    <span />
                  )}
                  <Button type="submit" disabled={uploadMutation.isPending} className="inline-flex items-center gap-2">
                    <Plus className="w-4 h-4" />
                    {uploadMutation.isPending ? 'Registrando…' : 'Registrar APK'}
                  </Button>
                </div>
              </form>
            </CardContent>
          </Card>

          <Card>
            <CardHeader>
              <CardTitle className="text-base">APKs registradas</CardTitle>
            </CardHeader>
            <CardContent className="p-0">
              {isLoading ? (
                <p className="p-6 text-sm text-muted-foreground">Cargando…</p>
              ) : customApps.length === 0 ? (
                <div className="p-6">
                  <EmptyState title="Sin APKs propias" description="Sube o registra tu primera APK." />
                </div>
              ) : (
                customApps.map(renderAppRow)
              )}
            </CardContent>
          </Card>
        </div>
      ) : (
        <div className="space-y-6">
          <Card>
            <CardHeader>
              <CardTitle className="text-base">Buscar en Google Play Store</CardTitle>
              <CardDescription>
                Busca por nombre, pega un packageName (ej. com.whatsapp) o una URL de Play Store.
              </CardDescription>
            </CardHeader>
            <CardContent className="space-y-4">
              <form
                onSubmit={(e) => {
                  e.preventDefault()
                  searchPlayMutation.mutate()
                }}
                className="flex gap-2"
              >
                <div className="relative flex-1">
                  <Search className="w-4 h-4 text-muted-foreground absolute left-3 top-1/2 -translate-y-1/2" />
                  <Input
                    className="pl-9"
                    value={playQuery}
                    onChange={(e) => setPlayQuery(e.target.value)}
                    placeholder="Buscar app, com.paquete o https://play.google.com/..."
                  />
                </div>
                <Button type="submit" disabled={searchPlayMutation.isPending}>
                  {searchPlayMutation.isPending ? 'Buscando…' : 'Buscar'}
                </Button>
              </form>

              {playResults.length > 0 && (
                <div className="divide-y divide-border border border-border rounded-lg">
                  {playResults.map((item) => (
                    <div key={item.packageName} className="flex items-center justify-between gap-4 p-3">
                      <div className="flex items-center gap-3 min-w-0">
                        {item.iconUrl ? (
                          <img src={item.iconUrl} alt="" className="w-10 h-10 rounded-lg object-cover shrink-0" />
                        ) : (
                          <div className="w-10 h-10 rounded-lg bg-muted flex items-center justify-center shrink-0">
                            <Store className="w-5 h-5 text-muted-foreground" />
                          </div>
                        )}
                        <div className="min-w-0">
                          <p className="text-sm font-medium truncate">{item.title}</p>
                          <p className="text-xs text-muted-foreground font-mono truncate">{item.packageName}</p>
                          {item.shortDescription && (
                            <p className="text-xs text-muted-foreground truncate max-w-xl">{item.shortDescription}</p>
                          )}
                        </div>
                      </div>
                      <div className="flex items-center gap-2 shrink-0">
                        {item.playUrl && (
                          <a
                            href={item.playUrl}
                            target="_blank"
                            rel="noreferrer"
                            className="p-2 text-muted-foreground hover:text-foreground"
                          >
                            <ExternalLink className="w-4 h-4" />
                          </a>
                        )}
                        <Button
                          size="sm"
                          onClick={() => addPlayMutation.mutate(item)}
                          disabled={addPlayMutation.isPending}
                          className="inline-flex items-center gap-1.5"
                        >
                          <Plus className="w-3.5 h-3.5" />
                          Agregar al catálogo
                        </Button>
                      </div>
                    </div>
                  ))}
                </div>
              )}
            </CardContent>
          </Card>

          <Card>
            <CardHeader>
              <CardTitle className="text-base">Apps de Play Store en catálogo</CardTitle>
            </CardHeader>
            <CardContent className="p-0">
              {playApps.length === 0 ? (
                <div className="p-6">
                  <EmptyState title="Sin apps de Play Store" description="Busca y agrega aplicaciones arriba." />
                </div>
              ) : (
                playApps.map(renderAppRow)
              )}
            </CardContent>
          </Card>
        </div>
      )}
    </div>
  )
}
