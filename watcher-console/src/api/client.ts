import { ApiError } from '@/lib/errors'
import {
  MeResponseSchema,
  DevicesResponseSchema,
  DeviceDetailSchema,
  DeviceSummarySchema,
  GroupsResponseSchema,
  GroupDetailSchema,
  ContactsResponseSchema,
  TokensResponseSchema,
  LocationsResponseSchema,
  DiagnosticsResponseSchema,
  ReleasesStatusResponseSchema,
  CatalogAppsResponseSchema,
  CatalogAppSchema,
  PlayStoreSearchResponseSchema,
  WallpapersResponseSchema,
  WallpaperItemSchema,
  type InferSuccess,
  type WatcherLatestInfo,
} from './schemas'

// ── Configuración ────────────────────────────────────────────────

const rawBase = (import.meta.env.VITE_API_BASE || '').replace(/\/$/, '')
const API_BASE = rawBase === '/api' ? '' : rawBase
const CSRF_HEADER = 'X-Watcher-Request'
const CSRF_VALUE = '1'

// ── Cliente HTTP único ───────────────────────────────────────────

// Usa credenciales (cookie HttpOnly) y rutas relativas.
// No guarda tokens en localStorage/sessionStorage.
class ApiClient {
  private base: string

  constructor(base = API_BASE) {
    this.base = base
  }

  private async request<T>(
    path: string,
    opts: RequestInit & { mutate?: boolean }
  ): Promise<T> {
    const isMutate = opts.mutate ?? ['POST', 'PUT', 'PATCH', 'DELETE'].includes(
      (opts.method || 'GET').toUpperCase()
    )

    // Separar mutate de los headers de fetch
    const { mutate: unusedMutate, ...fetchOpts } = opts
    void unusedMutate

    const headers: HeadersInit = {
      'Content-Type': 'application/json',
      ...(isMutate ? { [CSRF_HEADER]: CSRF_VALUE } : {}),
      ...(fetchOpts.headers || {}),
    }

    const res = await fetch(`${this.base}${path}`, {
      ...fetchOpts,
      headers,
      credentials: 'include',
    })

    if (!res.ok) {
      let body: { error?: string }
      try {
        body = await res.json()
      } catch {
        body = { error: res.statusText }
      }
      throw new ApiError(
        body?.error || `Error ${res.status} en ${path}`,
        res.status
      )
    }

    if (res.status === 204 || res.headers.get('content-length') === '0') {
      return undefined as T
    }

    return res.json() as Promise<T>
  }

  async upload<T>(path: string, formData: FormData): Promise<T> {
    const res = await fetch(`${this.base}${path}`, {
      method: 'POST',
      headers: {
        [CSRF_HEADER]: CSRF_VALUE,
      },
      body: formData,
      credentials: 'include',
    })
    if (!res.ok) {
      let body: { error?: string }
      try {
        body = await res.json()
      } catch {
        body = { error: res.statusText }
      }
      throw new ApiError(
        body?.error || `Error ${res.status} en ${path}`,
        res.status
      )
    }
    return res.json() as Promise<T>
  }

  get<T>(path: string, headers?: HeadersInit) {
    return this.request<T>(path, { method: 'GET', headers })
  }

  post<T>(path: string, body?: unknown, mutate = true) {
    return this.request<T>(
      path,
      {
        method: 'POST',
        mutate,
        body: body ? JSON.stringify(body) : undefined,
      }
    )
  }

  put<T>(path: string, body?: unknown, mutate = true) {
    return this.request<T>(
      path,
      {
        method: 'PUT',
        mutate,
        body: body ? JSON.stringify(body) : undefined,
      }
    )
  }

  patch<T>(path: string, body?: unknown, mutate = true) {
    return this.request<T>(
      path,
      {
        method: 'PATCH',
        mutate,
        body: body ? JSON.stringify(body) : undefined,
      }
    )
  }

  del<T>(path: string, mutate = true) {
    return this.request<T>(path, { method: 'DELETE', mutate })
  }
}

export const api = new ApiClient()

// ── Endpoints de autenticación ───────────────────────────────────

export async function login(username: string, password: string) {
  const res = await api.post<InferSuccess<typeof MeResponseSchema>>(
    '/api/v1/admin/login',
    { username, password },
    true
  )
  return MeResponseSchema.parse(res)
}

export async function me() {
  const res = await api.get<InferSuccess<typeof MeResponseSchema>>(
    '/api/v1/admin/me'
  )
  return MeResponseSchema.parse(res)
}

export async function reauth(password: string) {
  return api.post<{ reauthActive: boolean; validUntil: string }>(
    '/api/v1/admin/reauth',
    { password },
    true
  )
}

export async function verifyAdminPassword(password: string) {
  return api.post<{ verified: boolean }>(
    '/api/v1/admin/auth/verify-password',
    { password },
    true
  )
}

export async function logout() {
  return api.post<{ status: string }>('/api/v1/admin/logout', undefined, true)
}

// ── Endpoints de dispositivos (Rebanada 1) ───────────────────────

export async function listDevices(params?: {
  groupId?: string
  q?: string
}) {
  const qs = new URLSearchParams()
  if (params?.groupId) qs.set('groupId', params.groupId)
  if (params?.q) qs.set('q', params.q)
  const path = `/api/v1/admin/devices${qs.toString() ? '?' + qs.toString() : ''}`
  const res = await api.get<unknown>(path)
  return DevicesResponseSchema.parse(res).devices
}

export async function getDeviceDetail(deviceId: string) {
  const res = await api.get<unknown>(`/api/v1/admin/devices/${deviceId}`)
  return DeviceDetailSchema.parse(res)
}

// ── Endpoints de grupos (solo lectura, Rebanada 1) ───────────────

export async function listGroups() {
  const res = await api.get<unknown>('/api/v1/admin/groups')
  return GroupsResponseSchema.parse(res).groups
}

// ── Endpoints de contactos (placeholder Rebanada 2+) ─────────────

export async function listContacts() {
  const res = await api.get<unknown>('/api/v1/admin/contacts')
  return ContactsResponseSchema.parse(res).contacts
}

export async function listEnrollmentTokens() {
  const res = await api.get<unknown>('/api/v1/admin/enrollment-tokens')
  return TokensResponseSchema.parse(res).tokens
}

export async function listDeviceLocations(deviceId: string) {
  const res = await api.get<unknown>(
    `/api/v1/admin/devices/${deviceId}/locations`
  )
  return LocationsResponseSchema.parse(res).locations
}

export async function listDeviceDiagnostics(deviceId: string) {
  const res = await api.get<unknown>(
    `/api/v1/admin/devices/${deviceId}/diagnostics`
  )
  return DiagnosticsResponseSchema.parse(res).diagnostics
}

export async function updateDevice(
  deviceId: string,
  input: {
    displayName?: string
    groupId?: string
    assignedUser?: string
    assignedEmail?: string
  }
) {
  const res = await api.patch<unknown>(`/api/v1/admin/devices/${deviceId}`, input)
  return DeviceSummarySchema.parse(res)
}

export async function sendDeviceCommand(
  deviceId: string,
  input: { type: string; payload?: unknown; ttlSeconds?: number }
) {
  return api.post<unknown>(`/api/v1/admin/devices/${deviceId}/commands`, input)
}

export async function deleteDevice(deviceId: string) {
  return api.del<{ status: string }>(`/api/v1/admin/devices/${deviceId}`)
}

export async function unenrollDevice(deviceId: string, force: boolean) {
  return api.post<{
    deviceId: string
    enrollmentStatus: string
    unenrolledAt?: string | null
    commandId?: string
    alreadyPending?: boolean
    mode: string
  }>(`/api/v1/admin/devices/${deviceId}/unenroll`, { force })
}

export async function updateDeviceAgent(deviceId: string) {
  return api.post<{
    deviceId: string
    commandId?: string
    alreadySent?: boolean
    versionCode: number
    versionName: string
  }>(`/api/v1/admin/devices/${deviceId}/update-agent`, {})
}

export async function updateGroupAgent(groupId: string) {
  return api.post<{
    groupId: string
    totalDevices: number
    queued: number
    skipped: number
    versionCode: number
    versionName: string
  }>(`/api/v1/admin/groups/${groupId}/update-agent`, {})
}

export async function getReleasesStatus() {
  const res = await api.get<unknown>('/api/v1/admin/releases/status')
  return ReleasesStatusResponseSchema.parse(res)
}

export async function promoteGroupRelease(groupId: string) {
  return api.post<{
    groupId: string
    totalDevices: number
    queued: number
    skipped: number
    versionCode: number
    versionName: string
  }>(`/api/v1/admin/groups/${groupId}/promote-release`, {})
}

// ── Grupos y políticas ───────────────────────────────────────────

export async function getGroupDetail(groupId: string) {
  const res = await api.get<unknown>(`/api/v1/admin/groups/${groupId}`)
  return GroupDetailSchema.parse(res)
}

export async function createGroup(input: {
  name: string
  description?: string
  parentId?: string | null
  kind?: string
  syncContacts?: boolean
  policy?: Record<string, unknown>
}) {
  const res = await api.post<unknown>('/api/v1/admin/groups', input)
  return GroupDetailSchema.parse(res)
}

export async function updateGroup(
  groupId: string,
  input: {
    name?: string
    description?: string
    parentId?: string | null
    clearParent?: boolean
    kind?: string
    syncContacts?: boolean
  }
) {
  const res = await api.patch<unknown>(`/api/v1/admin/groups/${groupId}`, input)
  return GroupDetailSchema.parse(res)
}

export async function updateGroupPolicy(
  groupId: string,
  policy: Record<string, unknown>,
  markLastKnownGood = false
) {
  return api.put<{
    groupId: string
    policyVersion: number
    policyHash: string
    warnings: string[]
  }>(`/api/v1/admin/groups/${groupId}/policy`, { policy, markLastKnownGood })
}

export async function rollbackGroupPolicy(groupId: string, version: number) {
  return api.post<{
    groupId: string
    policyVersion: number
    policyHash: string
    warnings: string[]
  }>(`/api/v1/admin/groups/${groupId}/policy/rollback`, { version })
}

// ── Catálogo de aplicaciones ─────────────────────────────────────

export async function listCatalogApps() {
  const res = await api.get<unknown>('/api/v1/admin/catalog')
  return CatalogAppsResponseSchema.parse(res).apps
}

export async function uploadAPK(formData: FormData) {
  return api.upload<{
    path: string
    sha256: string
    size: number
    id?: string
  }>('/api/v1/admin/apks', formData)
}

export async function registerExternalAPK(input: {
  packageName: string
  title: string
  externalUrl: string
  objectKey?: string
  storageProvider?: 'external' | 'r2'
  sha256?: string
  sizeBytes?: number
  versionName?: string
  versionCode?: number
}) {
  const res = await api.post<unknown>('/api/v1/admin/catalog/apk', input)
  return CatalogAppSchema.parse(res)
}

export async function presignUpload(input: {
  kind: 'apk' | 'wallpaper'
  filename: string
  contentType: string
  sizeBytes: number
}) {
  return api.post<{
    uploadUrl: string
    objectKey: string
    contentType: string
    publicUrl?: string
  }>('/api/v1/admin/storage/presign-upload', input)
}

export async function addPlayStoreApp(input: {
  packageName: string
  title: string
  developer?: string
  iconUrl?: string
  shortDescription?: string
}) {
  const res = await api.post<unknown>('/api/v1/admin/catalog/playstore', input)
  return CatalogAppSchema.parse(res)
}

export async function searchPlayStore(q: string) {
  const res = await api.get<unknown>(
    `/api/v1/admin/playstore/search?q=${encodeURIComponent(q)}`
  )
  return PlayStoreSearchResponseSchema.parse(res).results
}

export async function updateCatalogApp(
  id: string,
  input: { displayName?: string; title?: string; externalUrl?: string }
) {
  const res = await api.patch<unknown>(`/api/v1/admin/apks/${id}`, input)
  return CatalogAppSchema.parse(res)
}

export async function deleteCatalogApp(id: string) {
  return api.del<{ status: string }>(`/api/v1/admin/apks/${id}`)
}

export async function deployCatalogApp(id: string, groupId: string) {
  return api.post<{ queued: number }>(`/api/v1/admin/catalog/${id}/deploy`, {
    groupId,
  })
}

// ── Enrolamiento QR ──────────────────────────────────────────────

export async function createEnrollmentToken(input: {
  groupId: string
  label?: string
  maxUses?: number
  ttlHours?: number
}) {
  return api.post<{
    token: string
    tokenHash: string
    groupId: string
    maxUses: number
    expiresAt: string
  }>('/api/v1/admin/enrollment-tokens', input)
}

export async function revokeEnrollmentToken(tokenHash: string) {
  return api.post<{ status: string }>(
    `/api/v1/admin/enrollment-tokens/${tokenHash}/revoke`
  )
}

// ── Fondos de pantalla ───────────────────────────────────────────

export async function listWallpapers() {
  const res = await api.get<unknown>('/api/v1/admin/wallpapers')
  return WallpapersResponseSchema.parse(res).wallpapers
}

export async function uploadWallpaper(file: File) {
  const fd = new FormData()
  fd.append('file', file)
  const res = await api.upload<unknown>('/api/v1/admin/wallpapers', fd)
  return WallpaperItemSchema.parse(res)
}

export async function registerR2Wallpaper(input: {
  filename: string
  objectKey: string
  sha256: string
  contentType: string
  sizeBytes: number
}) {
  const res = await api.post<unknown>('/api/v1/admin/wallpapers/r2', input)
  return WallpaperItemSchema.parse(res)
}

export async function deleteWallpaper(filename: string) {
  return api.del<{ status: string }>(
    `/api/v1/admin/wallpapers/${encodeURIComponent(filename)}`
  )
}

// ── Release ──────────────────────────────────────────────────────

export async function getWatcherLatest(): Promise<WatcherLatestInfo | null> {
  try {
    return await api.get<WatcherLatestInfo>('/public/watcher-latest.json')
  } catch {
    return null
  }
}