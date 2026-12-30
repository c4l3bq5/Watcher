import { useEffect, useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import QRCode from 'qrcode'
import { AlertTriangle, Ban, CheckCircle2, Copy, Plus, QrCode, Wifi } from 'lucide-react'
import {
  createEnrollmentToken,
  getWatcherLatest,
  listEnrollmentTokens,
  listGroups,
  revokeEnrollmentToken,
} from '@/api/client'
import { useReauth } from '@/app/reauth-context'
import { formatLaPaz } from '@/lib/time'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input-badge'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { EmptyState } from '@/components/EmptyState'

const DEFAULT_BACKEND_URL = (() => {
  const envUrl = (
    import.meta.env.VITE_BACKEND_URL ||
    import.meta.env.VITE_API_BASE ||
    ''
  )
    .trim()
    .replace(/\/$/, '')
  if (envUrl.startsWith('http://') || envUrl.startsWith('https://')) {
    return envUrl
  }
  return 'https://watcher-production-9060bc5b.up.railway.app'
})()

export function hexToBase64Url(input: string): string {
  const trimmed = input.trim()
  if (/^[A-Za-z0-9_-]{43}$/.test(trimmed)) {
    return trimmed
  }
  if (!/^[0-9a-fA-F]{64}$/.test(trimmed)) {
    return trimmed
  }
  const bytes = new Uint8Array(32)
  for (let i = 0; i < 32; i++) {
    bytes[i] = parseInt(trimmed.slice(i * 2, i * 2 + 2), 16)
  }
  let binary = ''
  for (let i = 0; i < bytes.length; i++) {
    binary += String.fromCharCode(bytes[i])
  }
  return btoa(binary).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '')
}

export function EnrollmentPage() {
  const qc = useQueryClient()
  const { handleError } = useReauth()

  const [groupId, setGroupId] = useState('')
  const [label, setLabel] = useState('')
  const [maxUses, setMaxUses] = useState(5)
  const [ttlHours, setTtlHours] = useState(24)
  const [rawToken, setRawToken] = useState('')
  const [wifiSsid, setWifiSsid] = useState('')
  const [wifiPassword, setWifiPassword] = useState('')
  const [wifiSecurity, setWifiSecurity] = useState('WPA')
  const [serverUrl, setServerUrl] = useState(DEFAULT_BACKEND_URL)
  const [qrDataUrl, setQrDataUrl] = useState('')
  const [feedback, setFeedback] = useState<string | null>(null)

  const { data: groups = [] } = useQuery({
    queryKey: ['groups'],
    queryFn: listGroups,
  })

  useEffect(() => {
    if (!groupId && groups.length > 0) setGroupId(groups[0].id)
  }, [groups, groupId])

  const { data: tokens = [], isLoading } = useQuery({
    queryKey: ['enrollment-tokens'],
    queryFn: listEnrollmentTokens,
  })

  const { data: latest, isLoading: isLatestLoading } = useQuery({
    queryKey: ['watcher-latest'],
    queryFn: getWatcherLatest,
  })

  const createMutation = useMutation({
    mutationFn: () =>
      createEnrollmentToken({
        groupId,
        label: label.trim() || undefined,
        maxUses,
        ttlHours,
      }),
    onSuccess: (res) => {
      setRawToken(res.token)
      setLabel('')
      setFeedback('Token generado. El código QR ya está listo para escanear.')
      qc.invalidateQueries({ queryKey: ['enrollment-tokens'] })
    },
    onError: (err) => {
      if (!handleError(err, () => createMutation.mutate())) {
        setFeedback(`Error creando token: ${(err as Error).message}`)
      }
    },
  })

  const revokeMutation = useMutation({
    mutationFn: (hash: string) => revokeEnrollmentToken(hash),
    onSuccess: () => {
      setFeedback('Token revocado.')
      qc.invalidateQueries({ queryKey: ['enrollment-tokens'] })
    },
    onError: (err, hash) => {
      if (!handleError(err, () => revokeMutation.mutate(hash))) {
        setFeedback(`Error revocando token: ${(err as Error).message}`)
      }
    },
  })

  const normalizedServerUrl =
    serverUrl.trim().replace(/\/$/, '') || DEFAULT_BACKEND_URL

  const { compactJson: provisioningCompactJson, prettyJson: provisioningPrettyJson } =
    useMemo(() => {
      const downloadUrl = latest?.url
        ? latest.url.startsWith('http')
          ? latest.url
          : `${normalizedServerUrl}${latest.url.startsWith('/') ? '' : '/'}${latest.url}`
        : `${normalizedServerUrl}/public/watcher-latest.apk`

      const payload: Record<string, unknown> = {
        'android.app.extra.PROVISIONING_DEVICE_ADMIN_COMPONENT_NAME':
          'com.tercia.watchermdm/com.tercia.watchermdm.admin.MdmDeviceAdminReceiver',
        'android.app.extra.PROVISIONING_DEVICE_ADMIN_PACKAGE_DOWNLOAD_LOCATION': downloadUrl,
        'android.app.extra.PROVISIONING_LEAVE_ALL_SYSTEM_APPS_ENABLED': true,
        'android.app.extra.PROVISIONING_ADMIN_EXTRAS_BUNDLE': {
          serverUrl: normalizedServerUrl,
          ...(rawToken ? { enrollmentToken: rawToken } : {}),
        },
      }
      if (latest?.sha256) {
        payload['android.app.extra.PROVISIONING_DEVICE_ADMIN_PACKAGE_CHECKSUM'] =
          hexToBase64Url(latest.sha256)
      }
      if (wifiSsid.trim()) {
        payload['android.app.extra.PROVISIONING_WIFI_SSID'] = wifiSsid.trim()
        payload['android.app.extra.PROVISIONING_WIFI_SECURITY_TYPE'] = wifiSecurity
        if (wifiPassword) {
          payload['android.app.extra.PROVISIONING_WIFI_PASSWORD'] = wifiPassword
        }
      }
      return {
        compactJson: JSON.stringify(payload),
        prettyJson: JSON.stringify(payload, null, 2),
      }
    }, [latest, normalizedServerUrl, rawToken, wifiSsid, wifiPassword, wifiSecurity])

  const isQrReady = Boolean(rawToken && latest?.sha256)

  useEffect(() => {
    if (!isQrReady) {
      setQrDataUrl('')
      return
    }
    QRCode.toDataURL(provisioningCompactJson, {
      width: 320,
      margin: 2,
      color: { dark: '#06121b', light: '#fafaf7' },
    })
      .then(setQrDataUrl)
      .catch(() => setQrDataUrl(''))
  }, [isQrReady, provisioningCompactJson])

  return (
    <div className="space-y-6">
      <div>
        <h1 className="text-2xl font-bold flex items-center gap-2">
          <QrCode className="w-6 h-6 text-primary" />
          Enrolamiento QR (Device Owner)
        </h1>
        <p className="text-muted-foreground text-sm">
          Genera tokens de enrolamiento y códigos QR oficiales de Android Provisioning.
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

      <div className="grid grid-cols-1 lg:grid-cols-12 gap-6">
        <div className="lg:col-span-7 space-y-6">
          <Card>
            <CardHeader>
              <CardTitle className="text-base">Nuevo token de enrolamiento</CardTitle>
              <CardDescription>
                El token se incrusta automáticamente en el código QR al generarse.
              </CardDescription>
            </CardHeader>
            <CardContent>
              <form
                onSubmit={(e) => {
                  e.preventDefault()
                  createMutation.mutate()
                }}
                className="grid grid-cols-1 sm:grid-cols-2 gap-4"
              >
                <div>
                  <label className="text-xs text-muted-foreground">Grupo / Carpeta destino</label>
                  <select
                    value={groupId}
                    onChange={(e) => setGroupId(e.target.value)}
                    className="w-full bg-card border border-input rounded-md px-3 py-2 text-sm"
                  >
                    {groups.map((g) => (
                      <option key={g.id} value={g.id}>
                        {g.name}
                      </option>
                    ))}
                  </select>
                </div>
                <div>
                  <label className="text-xs text-muted-foreground">Etiqueta</label>
                  <Input
                    value={label}
                    onChange={(e) => setLabel(e.target.value)}
                    placeholder="Ej. Lote Tablets Enero"
                  />
                </div>
                <div>
                  <label className="text-xs text-muted-foreground">Usos máximos</label>
                  <Input
                    type="number"
                    min={1}
                    value={maxUses}
                    onChange={(e) => setMaxUses(Number(e.target.value) || 1)}
                  />
                </div>
                <div>
                  <label className="text-xs text-muted-foreground">Vigencia (horas)</label>
                  <Input
                    type="number"
                    min={1}
                    value={ttlHours}
                    onChange={(e) => setTtlHours(Number(e.target.value) || 24)}
                  />
                </div>
                <div className="sm:col-span-2 flex justify-end">
                  <Button type="submit" disabled={createMutation.isPending || !groupId} className="inline-flex items-center gap-2">
                    <Plus className="w-4 h-4" />
                    {createMutation.isPending ? 'Generando…' : 'Generar token y QR'}
                  </Button>
                </div>
              </form>
            </CardContent>
          </Card>

          <Card>
            <CardHeader>
              <CardTitle className="text-base flex items-center gap-2">
                <Wifi className="w-4 h-4 text-primary" />
                Wi-Fi opcional en QR
              </CardTitle>
              <CardDescription>
                Configura credenciales Wi-Fi para que el equipo se conecte automáticamente al escanear.
              </CardDescription>
            </CardHeader>
            <CardContent className="grid grid-cols-1 sm:grid-cols-3 gap-3">
              <Input
                value={wifiSsid}
                onChange={(e) => setWifiSsid(e.target.value)}
                placeholder="SSID Wi-Fi"
              />
              <Input
                type="password"
                value={wifiPassword}
                onChange={(e) => setWifiPassword(e.target.value)}
                placeholder="Contraseña Wi-Fi"
              />
              <select
                value={wifiSecurity}
                onChange={(e) => setWifiSecurity(e.target.value)}
                className="bg-card border border-input rounded-md px-3 py-2 text-sm"
              >
                <option value="WPA">WPA / WPA2</option>
                <option value="WEP">WEP</option>
                <option value="NONE">Abierta</option>
              </select>
            </CardContent>
          </Card>
        </div>

        <Card className="lg:col-span-5">
          <CardHeader>
            <CardTitle className="text-base">Código QR de aprovisionamiento</CardTitle>
            <CardDescription>
              Enciende el teléfono nuevo (6 toques en la pantalla de bienvenida) y escanea este QR.
            </CardDescription>
          </CardHeader>
          <CardContent className="flex flex-col items-center gap-4">
            {!latest?.sha256 && (
              <div className="w-full rounded-lg border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-xs text-amber-800 dark:text-amber-200 flex items-start gap-2">
                <AlertTriangle className="w-4 h-4 shrink-0 mt-0.5 text-amber-600 dark:text-amber-400" />
                <span>
                  {isLatestLoading
                    ? 'Cargando checksum SHA-256 desde /public/watcher-latest.json… Espera antes de escanear el QR.'
                    : 'Falta el checksum SHA-256 de /public/watcher-latest.json. El QR está incompleto y Android rechazará el aprovisionamiento.'}
                </span>
              </div>
            )}
            {!rawToken ? (
              <div className="w-[320px] h-[320px] max-w-full rounded-xl border border-dashed border-border bg-muted/40 flex flex-col items-center justify-center gap-3 p-6 text-center">
                <QrCode className="w-10 h-10 text-muted-foreground" />
                <p className="text-sm font-medium text-foreground">
                  Genera un token para habilitar el código QR
                </p>
                <p className="text-xs text-muted-foreground">
                  El código QR solo se muestra cuando incluye un token de enrolamiento válido.
                </p>
              </div>
            ) : (
              isQrReady &&
              qrDataUrl && (
                <img
                  src={qrDataUrl}
                  alt="QR de enrolamiento WatcherMDM"
                  className="rounded-xl border border-border bg-white p-2"
                />
              )
            )}
            {rawToken && (
              <div className="w-full p-2.5 rounded-lg bg-muted text-xs flex items-center justify-between gap-2">
                <span className="font-mono truncate">Token: {rawToken}</span>
                <button
                  onClick={() => navigator.clipboard.writeText(rawToken)}
                  className="text-primary hover:underline inline-flex items-center gap-1 shrink-0"
                >
                  <Copy className="w-3.5 h-3.5" />
                  Copiar
                </button>
              </div>
            )}
            <details className="w-full text-xs" open={normalizedServerUrl !== DEFAULT_BACKEND_URL}>
              <summary className="cursor-pointer text-muted-foreground hover:text-foreground flex items-center justify-between">
                <span>Servidor backend en QR</span>
                {normalizedServerUrl !== DEFAULT_BACKEND_URL && (
                  <span className="font-mono text-[11px] text-amber-600 dark:text-amber-400 truncate max-w-[180px]">
                    {normalizedServerUrl}
                  </span>
                )}
              </summary>
              <div className="mt-2 space-y-1.5">
                <div className="flex gap-2">
                  <Input
                    value={serverUrl}
                    onChange={(e) => setServerUrl(e.target.value)}
                    placeholder={DEFAULT_BACKEND_URL}
                    className="h-8 text-xs font-mono"
                  />
                  {normalizedServerUrl !== DEFAULT_BACKEND_URL && (
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      onClick={() => setServerUrl(DEFAULT_BACKEND_URL)}
                      className="h-8 px-2 text-xs shrink-0"
                    >
                      Restablecer
                    </Button>
                  )}
                </div>
                <p className="text-[11px] text-muted-foreground">
                  Por defecto apunta directo al backend de Railway ({DEFAULT_BACKEND_URL}).
                </p>
              </div>
            </details>
            <details className="w-full text-xs">
              <summary className="cursor-pointer text-muted-foreground hover:text-foreground">
                Ver payload JSON del QR
              </summary>
              <pre className="mt-2 p-2 rounded bg-background border border-border overflow-x-auto text-[11px]">
                {provisioningPrettyJson}
              </pre>
            </details>
          </CardContent>
        </Card>
      </div>

      <Card>
        <CardHeader>
          <CardTitle className="text-base">Tokens emitidos</CardTitle>
        </CardHeader>
        <CardContent className="p-0">
          {isLoading ? (
            <p className="p-6 text-sm text-muted-foreground">Cargando tokens…</p>
          ) : tokens.length === 0 ? (
            <div className="p-6">
              <EmptyState title="Sin tokens" description="Crea tu primer token de enrolamiento arriba." />
            </div>
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full text-left text-sm">
                <thead>
                  <tr className="bg-muted/50 text-muted-foreground text-xs">
                    <th className="px-4 py-2 font-medium">Etiqueta</th>
                    <th className="px-4 py-2 font-medium">Grupo</th>
                    <th className="px-4 py-2 font-medium">Usos</th>
                    <th className="px-4 py-2 font-medium">Expira</th>
                    <th className="px-4 py-2 font-medium">Estado</th>
                    <th className="px-4 py-2 font-medium text-right">Acciones</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-border">
                  {tokens.map((t) => {
                    const uses = (t.usesCount as number | undefined) ?? t.uses ?? 0
                    const revoked = !!t.revokedAt
                    return (
                      <tr key={String(t.tokenHash || t.id)} className="hover:bg-muted/20">
                        <td className="px-4 py-2 font-medium">{t.label || '—'}</td>
                        <td className="px-4 py-2 text-xs">{t.groupName || t.groupId}</td>
                        <td className="px-4 py-2 text-xs">
                          {uses} / {t.maxUses ?? '∞'}
                        </td>
                        <td className="px-4 py-2 text-xs text-muted-foreground">
                          {t.expiresAt ? formatLaPaz(t.expiresAt) : '—'}
                        </td>
                        <td className="px-4 py-2 text-xs">
                          {revoked ? (
                            <span className="text-destructive">Revocado</span>
                          ) : (
                            <span className="text-green-700">Activo</span>
                          )}
                        </td>
                        <td className="px-4 py-2 text-right">
                          {!revoked && (
                            <Button
                              size="sm"
                              variant="outline"
                              onClick={() => revokeMutation.mutate(String(t.tokenHash || t.id))}
                              disabled={revokeMutation.isPending}
                              className="inline-flex items-center gap-1 text-xs"
                            >
                              <Ban className="w-3.5 h-3.5" />
                              Revocar
                            </Button>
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
    </div>
  )
}
