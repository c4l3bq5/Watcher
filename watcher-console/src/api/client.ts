import {
  MeResponseSchema,
  DevicesListSchema,
  DeviceDetailSchema,
  GroupsListSchema,
  ContactsListSchema,
  type InferSuccess,
} from './schemas'

// ── Configuración ────────────────────────────────────────────────

const API_BASE = (import.meta.env.VITE_API_BASE || '').replace(/\/$/, '')
const CSRF_HEADER = 'X-Watcher-Request'
const CSRF_VALUE = '1'

// ── Tipos ────────────────────────────────────────────────────────

export interface ApiError extends Error {
  status?: number
  message: string
}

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
    const { mutate, ...fetchOpts } = opts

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
      let body: any
      try {
        body = await res.json()
      } catch {
        body = { error: res.statusText }
      }
      const err: ApiError = new Error(
        body?.error || `Error ${res.status} en ${path}`
      )
      err.status = res.status
      err.message = body?.error || err.message
      throw err
    }

    if (res.status === 204 || res.headers.get('content-length') === '0') {
      return undefined as T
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
  const res = await api.get<InferSuccess<typeof DevicesListSchema>>(path)
  return DevicesListSchema.parse(res)
}

export async function getDeviceDetail(deviceId: string) {
  const res = await api.get<InferSuccess<typeof DeviceDetailSchema>>(
    `/api/v1/admin/devices/${deviceId}`
  )
  return DeviceDetailSchema.parse(res)
}

// ── Endpoints de grupos (solo lectura, Rebanada 1) ───────────────

export async function listGroups() {
  const res = await api.get<InferSuccess<typeof GroupsListSchema>>(
    '/api/v1/admin/groups'
  )
  return GroupsListSchema.parse(res)
}

// ── Endpoints de contactos (placeholder Rebanada 2+) ─────────────

export async function listContacts() {
  const res = await api.get<InferSuccess<typeof ContactsListSchema>>(
    '/api/v1/admin/contacts'
  )
  return ContactsListSchema.parse(res)
}
