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
   * El backend los envía en GET /api/v1/admin/me (y en el login). */
  protectedPackages?: string[]
}

// ── Dispositivos ───────────────────────────────────────────────────

export interface DeviceSummary {
  id: string
  groupId: string
  groupName: string
  displayName?: string | null
  assignedUser?: string | null
  assignedEmail?: string | null
  hardwareId?: string | null
  manufacturer?: string | null
  model?: string | null
  sdk?: number | null
  abis: string[]
  watcherVersion?: string | null
  watcherVersionCode?: number
  agentUpdateStatus?: string
  agentUpdateTargetCode?: number
  agentUpdateAttempts?: number
  agentUpdateLastError?: string | null
  isDeviceOwner: boolean
  enrollmentStatus?: 'enrolled' | 'unenrolling' | 'unenrolled' | string
  unenrolledAt?: string | null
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
  appLabel?: string | null
  isSystem?: boolean | null
  isLaunchable?: boolean | null
  isHidden?: boolean | null
}

export interface DeviceCommand {
  id: string
  deviceId: string
  type: string
  payload: unknown
  appName?: string | null
  packageName?: string | null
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

export interface PolicyRuleOutcome {
  ruleKey: string
  status: 'ok' | 'failed' | 'skipped' | string
  errorClass?: string
  errorMessage?: string
  policyHash?: string
  updatedAt?: string
}

export interface DeviceDiagnostic {
  id: string
  deviceId: string
  payload: Record<string, unknown>
  sizeBytes: number
  createdAt: string
}

export interface DeviceDetail extends DeviceSummary {
  apps: DeviceApp[]
  recentCommands: DeviceCommand[]
  latestLocation?: DeviceLocation | null
  policyOutcomes?: PolicyRuleOutcome[]
}

// ── Grupos y políticas ─────────────────────────────────────────────

export interface GroupSummary {
  id: string
  parentId?: string | null
  kind?: string
  name: string
  description?: string | null
  releaseChannel?: string
  targetAgentVersionCode?: number
  targetAgentVersionName?: string
  policyHash: string
  policyVersion: number
  syncContacts: boolean
  deviceCount: number
  updatedAt: string
}

export interface GroupReleaseStatus {
  groupId: string
  groupName: string
  releaseChannel: string
  targetVersionCode: number
  targetVersionName: string
  totalDevices: number
  upToDateCount: number
  pendingCount: number
  failedCount: number
  outdatedCount: number
}

export interface ReleasesStatusResponse {
  latest?: WatcherLatestInfo | null
  groups: GroupReleaseStatus[]
}

export interface PolicyVersion {
  id: string
  version: number
  policy: Record<string, unknown>
  policyHash: string
  isLastKnownGood: boolean
  createdAt: string
}

export interface GroupAncestor {
  id: string
  name: string
  kind: string
}

export interface InheritedCorporateLink {
  id: string
  name: string
  url: string
  sourceGroupId: string
  sourceGroupName: string
}

export interface GroupDetail extends GroupSummary {
  policy: Record<string, unknown>
  inheritedPolicy?: Record<string, unknown>
  effectivePolicy?: Record<string, unknown>
  ancestors?: GroupAncestor[]
  inheritedLinks?: InheritedCorporateLink[]
  maintenanceWindow?: Record<string, unknown>
  versions: PolicyVersion[]
}

export interface CatalogApp {
  id: string
  packageName: string
  title: string
  displayName: string
  source: 'custom_apk' | 'play_store' | string
  iconUrl?: string | null
  developer?: string | null
  shortDescription?: string | null
  externalUrl?: string | null
  downloadUrl?: string | null
  objectKey?: string | null
  storageProvider?: string
  sha256?: string | null
  sizeBytes?: number | null
  versionName?: string | null
  versionCode?: number | null
  createdAt: string
  updatedAt: string
}

export interface PlayStoreAppResult {
  packageName: string
  title: string
  developer: string
  iconUrl: string
  shortDescription: string
  playUrl: string
}

export interface WallpaperItem {
  filename: string
  url: string
  objectKey?: string
  storageProvider?: string
  sha256: string
  contentType: string
  sizeBytes: number
  updatedAt: string
}

export interface WatcherLatestInfo {
  versionName?: string
  versionCode?: number
  sha256?: string
  signatureChecksum?: string
  url?: string
  minSdk?: number
  publishedAt?: string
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

const stringArray = z
  .array(z.string())
  .nullable()
  .optional()
  .transform((v) => v ?? [])

export const MeResponseSchema = z
  .object({
    user: z
      .object({
        id: z.string(),
        username: z.string(),
        displayName: z.string(),
        email: z.string().nullable().optional(),
        authProvider: z.string(),
        isSuperAdmin: z.boolean(),
        isActive: z.boolean(),
      })
      .passthrough(),
    permissions: z
      .array(
        z
          .object({ permission: z.string(), groupId: z.string().optional() })
          .passthrough()
      )
      .nullable()
      .optional()
      .transform((v) => v ?? []),
    reauthActive: z.boolean().optional(),
    expiresAt: z.string(),
    protectedPackages: stringArray.optional(),
  })
  .passthrough()

export const DeviceSummarySchema = z
  .object({
    id: z.string(),
    groupId: z.string(),
    groupName: z.string(),
    displayName: z.string().nullable().optional(),
    assignedUser: z.string().nullable().optional(),
    assignedEmail: z.string().nullable().optional(),
    hardwareId: z.string().nullable().optional(),
    manufacturer: z.string().nullable().optional(),
    model: z.string().nullable().optional(),
    sdk: z.number().nullable().optional(),
    abis: stringArray,
    watcherVersion: z.string().nullable().optional(),
    watcherVersionCode: z.number().optional(),
    agentUpdateStatus: z.string().optional(),
    agentUpdateTargetCode: z.number().optional(),
    agentUpdateAttempts: z.number().optional(),
    agentUpdateLastError: z.string().nullable().optional(),
    isDeviceOwner: z.boolean(),
    enrollmentStatus: z.string().optional().default('enrolled'),
    unenrolledAt: z.string().nullable().optional(),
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
  .passthrough()

export const DevicesListSchema = z.array(DeviceSummarySchema)

export const DevicesResponseSchema = z
  .object({
    devices: z
      .array(DeviceSummarySchema)
      .nullable()
      .optional()
      .transform((v) => v ?? []),
  })
  .passthrough()

export const DeviceLocationSchema = z
  .object({
    lat: z.number(),
    lon: z.number(),
    accuracy: z.number().nullable().optional(),
    battery: z.number().nullable().optional(),
    recordedAt: z.string(),
    receivedAt: z.string().nullable().optional(),
  })
  .passthrough()

export const PolicyRuleOutcomeSchema = z
  .object({
    ruleKey: z.string(),
    status: z.string(),
    errorClass: z.string().optional(),
    errorMessage: z.string().optional(),
    policyHash: z.string().optional(),
    updatedAt: z.string().optional(),
  })
  .passthrough()

export const DeviceDiagnosticSchema = z
  .object({
    id: z.string(),
    deviceId: z.string(),
    payload: z.record(z.string(), z.unknown()).default({}),
    sizeBytes: z.number(),
    createdAt: z.string(),
  })
  .passthrough()

export const DiagnosticsResponseSchema = z
  .object({
    diagnostics: z
      .array(DeviceDiagnosticSchema)
      .nullable()
      .optional()
      .transform((v) => v ?? []),
  })
  .passthrough()

export const DeviceDetailSchema = DeviceSummarySchema.extend({
  apps: z
    .array(
      z
        .object({
          package: z.string(),
          versionCode: z.number(),
          versionName: z.string().nullable().optional(),
          appLabel: z.string().nullable().optional(),
          isSystem: z.boolean().nullable().optional(),
          isLaunchable: z.boolean().nullable().optional(),
          isHidden: z.boolean().nullable().optional(),
        })
        .passthrough()
    )
    .nullable()
    .optional()
    .transform((v) => v ?? []),
  recentCommands: z
    .array(
      z
        .object({
          id: z.string(),
          deviceId: z.string(),
          type: z.string(),
          payload: z.any(),
          appName: z.string().nullable().optional(),
          packageName: z.string().nullable().optional(),
          status: z.string(),
          attempts: z.number(),
          expiresAt: z.string().nullable().optional(),
          createdAt: z.string(),
          deliveredAt: z.string().nullable().optional(),
          finishedAt: z.string().nullable().optional(),
          result: z.any().optional(),
        })
        .passthrough()
    )
    .nullable()
    .optional()
    .transform((v) => v ?? []),
  latestLocation: DeviceLocationSchema.nullable().optional(),
  policyOutcomes: z
    .array(PolicyRuleOutcomeSchema)
    .nullable()
    .optional()
    .transform((v) => v ?? []),
}).passthrough()

export const LocationsResponseSchema = z
  .object({
    locations: z
      .array(DeviceLocationSchema)
      .nullable()
      .optional()
      .transform((v) => v ?? []),
  })
  .passthrough()

export const GroupSummarySchema = z
  .object({
    id: z.string(),
    parentId: z.string().nullable().optional(),
    kind: z.string().optional().default('group'),
    name: z.string(),
    description: z.string().nullable().optional(),
    releaseChannel: z.string().optional(),
    targetAgentVersionCode: z.number().optional(),
    targetAgentVersionName: z.string().optional(),
    policyHash: z.string(),
    policyVersion: z.number(),
    syncContacts: z.boolean(),
    deviceCount: z.number(),
    updatedAt: z.string(),
  })
  .passthrough()

export const GroupReleaseStatusSchema = z
  .object({
    groupId: z.string(),
    groupName: z.string(),
    releaseChannel: z.string(),
    targetVersionCode: z.number(),
    targetVersionName: z.string(),
    totalDevices: z.number(),
    upToDateCount: z.number(),
    pendingCount: z.number(),
    failedCount: z.number(),
    outdatedCount: z.number(),
  })
  .passthrough()

export const ReleasesStatusResponseSchema = z
  .object({
    latest: z
      .object({
        package: z.string().optional(),
        versionName: z.string().optional(),
        versionCode: z.number().optional(),
        sha256: z.string().optional(),
        signatureChecksum: z.string().optional(),
        url: z.string().optional(),
        minSdk: z.number().optional(),
        publishedAt: z.string().optional(),
      })
      .passthrough()
      .nullable()
      .optional(),
    groups: z
      .array(GroupReleaseStatusSchema)
      .nullable()
      .optional()
      .transform((v) => v ?? []),
  })
  .passthrough()

export const PolicyVersionSchema = z
  .object({
    id: z.string(),
    version: z.number(),
    policy: z.record(z.string(), z.unknown()).default({}),
    policyHash: z.string(),
    isLastKnownGood: z.boolean(),
    createdAt: z.string(),
  })
  .passthrough()

export const GroupAncestorSchema = z
  .object({
    id: z.string(),
    name: z.string(),
    kind: z.string(),
  })
  .passthrough()

export const InheritedCorporateLinkSchema = z
  .object({
    id: z.string(),
    name: z.string(),
    url: z.string(),
    sourceGroupId: z.string(),
    sourceGroupName: z.string(),
  })
  .passthrough()

export const GroupDetailSchema = GroupSummarySchema.extend({
  policy: z.record(z.string(), z.unknown()).default({}),
  inheritedPolicy: z.record(z.string(), z.unknown()).optional(),
  effectivePolicy: z.record(z.string(), z.unknown()).optional(),
  ancestors: z.array(GroupAncestorSchema).optional(),
  inheritedLinks: z.array(InheritedCorporateLinkSchema).optional(),
  maintenanceWindow: z.record(z.string(), z.unknown()).optional(),
  versions: z
    .array(PolicyVersionSchema)
    .nullable()
    .optional()
    .transform((v) => v ?? []),
}).passthrough()

export const CatalogAppSchema = z
  .object({
    id: z.string(),
    packageName: z.string(),
    title: z.string(),
    displayName: z.string(),
    source: z.string(),
    iconUrl: z.string().nullable().optional(),
    developer: z.string().nullable().optional(),
    shortDescription: z.string().nullable().optional(),
    externalUrl: z.string().nullable().optional(),
    downloadUrl: z.string().nullable().optional(),
    objectKey: z.string().nullable().optional(),
    storageProvider: z.string().optional(),
    sha256: z.string().nullable().optional(),
    sizeBytes: z.number().nullable().optional(),
    versionName: z.string().nullable().optional(),
    versionCode: z.number().nullable().optional(),
    createdAt: z.string(),
    updatedAt: z.string(),
  })
  .passthrough()

export const CatalogAppsResponseSchema = z
  .object({
    apps: z
      .array(CatalogAppSchema)
      .nullable()
      .optional()
      .transform((v) => v ?? []),
  })
  .passthrough()

export const PlayStoreResultSchema = z
  .object({
    packageName: z.string(),
    title: z.string(),
    developer: z.string().default(''),
    iconUrl: z.string().default(''),
    shortDescription: z.string().default(''),
    playUrl: z.string().default(''),
  })
  .passthrough()

export const PlayStoreSearchResponseSchema = z
  .object({
    results: z
      .array(PlayStoreResultSchema)
      .nullable()
      .optional()
      .transform((v) => v ?? []),
  })
  .passthrough()

export const WallpaperItemSchema = z
  .object({
    filename: z.string(),
    url: z.string(),
    objectKey: z.string().optional(),
    storageProvider: z.string().optional(),
    sha256: z.string(),
    contentType: z.string(),
    sizeBytes: z.number(),
    updatedAt: z.string(),
  })
  .passthrough()

export const WallpapersResponseSchema = z
  .object({
    wallpapers: z
      .array(WallpaperItemSchema)
      .nullable()
      .optional()
      .transform((v) => v ?? []),
  })
  .passthrough()

export const GroupsListSchema = z.array(GroupSummarySchema)

export const GroupsResponseSchema = z
  .object({
    groups: z
      .array(GroupSummarySchema)
      .nullable()
      .optional()
      .transform((v) => v ?? []),
  })
  .passthrough()

export const PolicySchema = z
  .object({
    checkin_interval_sec: z.number().optional(),
    disable_camera: z.boolean().optional(),
    hide_play_store: z.boolean().optional(),
    disallow_apps_control: z.boolean().optional(),
    custom_launcher_enabled: z.boolean().optional(),
    launcher_allowed_packages: stringArray.optional(),
    hidden_packages: stringArray.optional(),
    suspended_packages: stringArray.optional(),
    uninstall_blocked_packages: stringArray.optional(),
  })
  .passthrough()

export const CorporateContactSchema = z
  .object({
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
  .passthrough()

export const ContactsListSchema = z.array(CorporateContactSchema)

export const ContactsResponseSchema = z
  .object({
    contacts: z
      .array(CorporateContactSchema)
      .nullable()
      .optional()
      .transform((v) => v ?? []),
  })
  .passthrough()

export const EnrollmentTokenSchema = z
  .object({
    id: z.string(),
    groupId: z.string(),
    groupName: z.string().optional(),
    label: z.string().nullable().optional(),
    maxUses: z.number().nullable().optional(),
    uses: z.number().optional(),
    usedCount: z.number().optional(),
    expiresAt: z.string().nullable().optional(),
    revokedAt: z.string().nullable().optional(),
    createdAt: z.string(),
  })
  .passthrough()

export const TokensResponseSchema = z
  .object({
    tokens: z
      .array(EnrollmentTokenSchema)
      .nullable()
      .optional()
      .transform((v) => v ?? []),
  })
  .passthrough()

// ── Login ──────────────────────────────────────────────────────────

export const LoginRequestSchema = z.object({
  username: z.string().min(1, 'Usuario requerido'),
  password: z.string().min(1, 'Contraseña requerida'),
})

export type LoginRequest = z.infer<typeof LoginRequestSchema>

// ── Utilidad de tipo ───────────────────────────────────────────────

export type InferSuccess<T extends z.ZodTypeAny> = z.infer<T>