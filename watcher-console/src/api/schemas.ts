import { z } from 'zod'

// ── Permisos y alcances ────────────────────────────────────────────

export type Permission = string

export interface SessionGrant {
  permission: string
  groupId: string
}

export interface AdminUser {
  id: string
  username: string
  displayName: string
  email?: string | null
  authProvider: 'local' | 'ad'
  isSuperAdmin: boolean
  isActive: boolean
}

export interface AdminSession {
  user: AdminUser
  grants: SessionGrant[]
  reauthAt?: string | null
  expiresAt: string
  reauthActive: boolean
  /** Paquetes protegidos que PolicyEngine.kt nunca permite tocar.
   *  El backend los envía en GET /api/v1/admin/me (y en el login). */
  protectedPackages?: string[]
}

// ── Dispositivos ───────────────────────────────────────────────────

export interface DeviceSummary {
  id: string
  groupId: string
  groupName: string
  displayName?: string | null
  hardwareId?: string | null
  manufacturer?: string | null
  model?: string | null
  sdk?: number | null
  abis: string[]
  watcherVersion?: string | null
  isDeviceOwner: boolean
  mode: 'managed' | 'public' | 'emergency'
  batteryLevel?: number | null
  appliedPolicyHash: string
  policyInSync: boolean
  onlineNow: boolean
  streamConnectedAt?: string | null
  lastDisconnectAt?: string | null
  lastDisconnectReason?: string | null
  enrolledAt: string
  lastSeenAt?: string | null
}

export interface DeviceApp {
  package: string
  versionCode: number
  versionName?: string | null
}

export interface DeviceCommand {
  id: string
  deviceId: string
  type: string
  payload: unknown
  status: string
  attempts: number
  expiresAt?: string | null
  createdAt: string
  deliveredAt?: string | null
  finishedAt?: string | null
  result?: unknown
}

export interface DeviceLocation {
  lat: number
  lon: number
  accuracy?: number | null
  battery?: number | null
  recordedAt: string
  receivedAt?: string | null
}

export interface DeviceDetail extends DeviceSummary {
  apps: DeviceApp[]
  recentCommands: DeviceCommand[]
  latestLocation?: DeviceLocation | null
}

// ── Grupos y políticas ─────────────────────────────────────────────

export interface GroupSummary {
  id: string
  name: string
  description?: string | null
  policyHash: string
  policyVersion: number
  syncContacts: boolean
  deviceCount: number
  updatedAt: string
}

// ── Contactos ──────────────────────────────────────────────────────

export interface CorporateContact {
  id: string
  externalId: string
  fullName: string
  phone: string
  email: string
  department: string
  jobTitle: string
  active: boolean
  updatedAt: string
}

// ── Esquemas Zod (preservan campos desconocidos) ───────────────────

export const MeResponseSchema = z.object({
  user: z.object({
    id: z.string(),
    username: z.string(),
    displayName: z.string(),
    email: z.string().nullable().optional(),
    authProvider: z.string(),
    isSuperAdmin: z.boolean(),
    isActive: z.boolean(),
  }),
  permissions: z.array(
    z.object({ permission: z.string(), groupId: z.string().optional() })
  ),
  reauthActive: z.boolean().optional(),
  expiresAt: z.string(),
  protectedPackages: z.array(z.string()).optional(),
})

export const DeviceSummarySchema = z.object({
  id: z.string(),
  groupId: z.string(),
  groupName: z.string(),
  displayName: z.string().nullable().optional(),
  hardwareId: z.string().nullable().optional(),
  manufacturer: z.string().nullable().optional(),
  model: z.string().nullable().optional(),
  sdk: z.number().nullable().optional(),
  abis: z.array(z.string()).default([]),
  watcherVersion: z.string().nullable().optional(),
  isDeviceOwner: z.boolean(),
  mode: z.string(),
  batteryLevel: z.number().nullable().optional(),
  appliedPolicyHash: z.string(),
  policyInSync: z.boolean(),
  onlineNow: z.boolean(),
  streamConnectedAt: z.string().nullable().optional(),
  lastDisconnectAt: z.string().nullable().optional(),
  lastDisconnectReason: z.string().nullable().optional(),
  enrolledAt: z.string(),
  lastSeenAt: z.string().nullable().optional(),
})

export const DevicesListSchema = z.array(DeviceSummarySchema)

export const DeviceDetailSchema = DeviceSummarySchema.extend({
  apps: z.array(
    z.object({ package: z.string(), versionCode: z.number(), versionName: z.string().nullable().optional() })
  ),
  recentCommands: z.array(
    z.object({
      id: z.string(),
      deviceId: z.string(),
      type: z.string(),
      payload: z.any(),
      status: z.string(),
      attempts: z.number(),
      expiresAt: z.string().nullable().optional(),
      createdAt: z.string(),
      deliveredAt: z.string().nullable().optional(),
      finishedAt: z.string().nullable().optional(),
      result: z.any().optional(),
    })
  ),
  latestLocation: z
    .object({
      lat: z.number(),
      lon: z.number(),
      accuracy: z.number().nullable().optional(),
      battery: z.number().nullable().optional(),
      recordedAt: z.string(),
      receivedAt: z.string().nullable().optional(),
    })
    .nullable()
    .optional(),
})

export const GroupSummarySchema = z.object({
  id: z.string(),
  name: z.string(),
  description: z.string().nullable().optional(),
  policyHash: z.string(),
  policyVersion: z.number(),
  syncContacts: z.boolean(),
  deviceCount: z.number(),
  updatedAt: z.string(),
})

export const GroupsListSchema = z.array(GroupSummarySchema)

export const CorporateContactSchema = z.object({
  id: z.string(),
  externalId: z.string(),
  fullName: z.string(),
  phone: z.string(),
  email: z.string(),
  department: z.string(),
  jobTitle: z.string(),
  active: z.boolean(),
  updatedAt: z.string(),
})

export const ContactsListSchema = z.array(CorporateContactSchema)

// ── Login ──────────────────────────────────────────────────────────

export const LoginRequestSchema = z.object({
  username: z.string().min(1, 'Usuario requerido'),
  password: z.string().min(1, 'Contraseña requerida'),
})

export type LoginRequest = z.infer<typeof LoginRequestSchema>

// ── Utilidad de tipo ───────────────────────────────────────────────

export type InferSuccess<T extends z.ZodTypeAny> = z.infer<T>
