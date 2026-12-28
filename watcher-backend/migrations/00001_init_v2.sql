-- Watcher MDM — esquema inicial v2 (PostgreSQL / Neon)
-- Lo aplica goose al arrancar. Repetible: IF NOT EXISTS y ON CONFLICT DO NOTHING.
-- La purga de históricos vive en internal/jobs, no aquí.

-- +goose Up
-- ============================================================================
-- 1. USUARIOS DE CONSOLA, ROLES Y PERMISOS
-- ============================================================================

-- Catálogo CERRADO de permisos: lo define el código, el administrador solo los reparte.
--   dangerous = pide reautenticación al usarlo
--   sensitive = cada uso queda en auditoría (datos personales)
CREATE TABLE IF NOT EXISTS permissions (
  code        text PRIMARY KEY,
  category    text NOT NULL,
  description text NOT NULL,
  dangerous   boolean NOT NULL DEFAULT false,
  sensitive   boolean NOT NULL DEFAULT false
);

CREATE TABLE IF NOT EXISTS admin_users (
  id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  username        text NOT NULL,
  display_name    text NOT NULL,
  email           text UNIQUE,
  auth_provider   text NOT NULL DEFAULT 'local' CHECK (auth_provider IN ('local', 'ad')),
  password_hash   text,
  ad_dn           text,
  totp_secret_enc bytea,                               -- doble factor (opcional)
  is_super_admin  boolean NOT NULL DEFAULT false,      -- control total, no depende de roles
  is_active       boolean NOT NULL DEFAULT true,
  last_login_at   timestamptz,
  created_by      uuid REFERENCES admin_users(id) ON DELETE SET NULL,
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_at      timestamptz NOT NULL DEFAULT now(),
  CHECK (auth_provider <> 'local' OR password_hash IS NOT NULL)
);
CREATE UNIQUE INDEX IF NOT EXISTS admin_users_username_uniq ON admin_users (lower(username));

-- Roles con nombre libre, creados por el super admin.
CREATE TABLE IF NOT EXISTS roles (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  name        text NOT NULL UNIQUE,
  description text,
  position    int NOT NULL DEFAULT 0,                  -- jerarquía: mayor = más poder
  created_by  uuid REFERENCES admin_users(id) ON DELETE SET NULL,
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS role_permissions (
  role_id    uuid NOT NULL REFERENCES roles(id) ON DELETE CASCADE,
  permission text NOT NULL REFERENCES permissions(code) ON DELETE CASCADE,
  PRIMARY KEY (role_id, permission)
);

CREATE TABLE IF NOT EXISTS admin_sessions (
  token_hash bytea PRIMARY KEY,
  user_id    uuid NOT NULL REFERENCES admin_users(id) ON DELETE CASCADE,
  ip_address text,
  user_agent text,
  reauth_at  timestamptz,                              -- última reautenticación (permisos peligrosos)
  expires_at timestamptz NOT NULL,
  revoked_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_admin_sessions_user ON admin_sessions (user_id) WHERE revoked_at IS NULL;


-- ============================================================================
-- 2. GRUPOS, POLÍTICAS Y ENROLAMIENTO
-- ============================================================================

CREATE TABLE IF NOT EXISTS groups (
  id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  name               text NOT NULL UNIQUE,
  description        text,
  policy             jsonb NOT NULL DEFAULT '{}',      -- política vigente
  policy_hash        text NOT NULL DEFAULT '',
  policy_version     int NOT NULL DEFAULT 1,
  maintenance_window jsonb NOT NULL DEFAULT '{}',      -- ej. {"days":["fri","sat"],"start":"03:00","tz":"America/La_Paz"}
  sync_contacts      boolean NOT NULL DEFAULT true,    -- recibe el directorio AD
  created_by         uuid REFERENCES admin_users(id) ON DELETE SET NULL,
  updated_by         uuid REFERENCES admin_users(id) ON DELETE SET NULL,
  created_at         timestamptz NOT NULL DEFAULT now(),
  updated_at         timestamptz NOT NULL DEFAULT now()
);

-- Asignación de roles a usuarios. group_id NULL = vale para todos los grupos.
CREATE TABLE IF NOT EXISTS user_roles (
  user_id    uuid NOT NULL REFERENCES admin_users(id) ON DELETE CASCADE,
  role_id    uuid NOT NULL REFERENCES roles(id) ON DELETE RESTRICT,
  group_id   uuid REFERENCES groups(id) ON DELETE CASCADE,
  granted_by uuid REFERENCES admin_users(id) ON DELETE SET NULL,
  granted_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX IF NOT EXISTS user_roles_uniq
  ON user_roles (user_id, role_id, COALESCE(group_id, '00000000-0000-0000-0000-000000000000'::uuid));

-- Grupo de Active Directory -> rol (opcionalmente limitado a un grupo de equipos).
CREATE TABLE IF NOT EXISTS ad_role_mappings (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  ad_group_dn text NOT NULL,
  role_id     uuid NOT NULL REFERENCES roles(id) ON DELETE CASCADE,
  group_id    uuid REFERENCES groups(id) ON DELETE CASCADE,
  created_by  uuid REFERENCES admin_users(id) ON DELETE SET NULL,
  created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX IF NOT EXISTS ad_role_mappings_uniq
  ON ad_role_mappings (ad_group_dn, role_id, COALESCE(group_id, '00000000-0000-0000-0000-000000000000'::uuid));

-- Historial de políticas: permite volver a la última versión buena.
CREATE TABLE IF NOT EXISTS policy_versions (
  id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  group_id           uuid NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
  version            int NOT NULL,
  policy             jsonb NOT NULL,
  policy_hash        text NOT NULL,
  is_last_known_good boolean NOT NULL DEFAULT false,
  created_by         uuid REFERENCES admin_users(id) ON DELETE SET NULL,
  created_at         timestamptz NOT NULL DEFAULT now(),
  UNIQUE (group_id, version)
);

CREATE TABLE IF NOT EXISTS enrollment_tokens (
  token_hash   bytea PRIMARY KEY,
  group_id     uuid NOT NULL REFERENCES groups(id) ON DELETE RESTRICT,
  label        text,
  max_uses     int NOT NULL DEFAULT 1 CHECK (max_uses > 0),
  uses_count   int NOT NULL DEFAULT 0 CHECK (uses_count >= 0),
  expires_at   timestamptz NOT NULL,
  revoked_at   timestamptz,
  created_by   uuid REFERENCES admin_users(id) ON DELETE SET NULL,
  created_at   timestamptz NOT NULL DEFAULT now(),
  last_used_at timestamptz
);


-- ============================================================================
-- 3. AUDITORÍA
-- ============================================================================

CREATE TABLE IF NOT EXISTS audit_log (
  id             bigserial PRIMARY KEY,
  at             timestamptz NOT NULL DEFAULT now(),
  actor_type     text NOT NULL DEFAULT 'admin' CHECK (actor_type IN ('admin', 'device', 'system')),
  actor_user_id  uuid REFERENCES admin_users(id) ON DELETE SET NULL,
  actor_username text NOT NULL,                        -- 'device:<id>' o 'system' si no es un administrador
  actor_role     text,                                 -- nombre del rol en ese momento (sin FK)
  action         text NOT NULL,
  target         text,
  ip_address     text,
  detail         jsonb
);
CREATE INDEX IF NOT EXISTS idx_audit_log_at ON audit_log (at DESC);
CREATE INDEX IF NOT EXISTS idx_audit_log_actor ON audit_log (actor_username, at DESC);


-- ============================================================================
-- 4. DIRECTORIO CORPORATIVO (CONTACTOS AD)
-- ============================================================================

CREATE TABLE IF NOT EXISTS contacts_sync_meta (
  id             bigserial PRIMARY KEY,
  contacts_hash  text NOT NULL,
  total_contacts int NOT NULL DEFAULT 0,
  triggered_by   uuid REFERENCES admin_users(id) ON DELETE SET NULL,   -- NULL = automática
  created_at     timestamptz NOT NULL DEFAULT now()
);

-- last_sync_id = sincronización en la que el contacto CAMBIÓ por última vez
-- (no solo fue visto). Con eso se calcula el delta por equipo.
CREATE TABLE IF NOT EXISTS corporate_contacts (
  id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  ad_object_guid text UNIQUE,
  display_name   text NOT NULL,
  phone_mobile   text,
  phone_work     text,
  email          text,
  department     text,
  title          text,
  active         boolean NOT NULL DEFAULT true,        -- false = borrado (lápida para el delta)
  last_sync_id   bigint REFERENCES contacts_sync_meta(id) ON DELETE SET NULL,
  updated_by     uuid REFERENCES admin_users(id) ON DELETE SET NULL,
  updated_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_contacts_last_sync ON corporate_contacts (last_sync_id);


-- ============================================================================
-- 5. DISPOSITIVOS
-- ============================================================================

-- Los secretos de emergencia NO están aquí: viven en el servicio de emergencia.
CREATE TABLE IF NOT EXISTS devices (
  id                    uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  group_id              uuid NOT NULL REFERENCES groups(id) ON DELETE RESTRICT,
  display_name          text,
  hardware_id           text UNIQUE,                   -- el enrolamiento hace UPSERT por este campo
  token_hash            bytea NOT NULL UNIQUE,
  manufacturer          text,
  model                 text,
  sdk                   int,
  abis                  text[] NOT NULL DEFAULT '{}',
  watcher_version       text,
  is_device_owner       boolean NOT NULL DEFAULT false,
  mode                  text NOT NULL DEFAULT 'managed' CHECK (mode IN ('managed', 'public', 'emergency')),
  emergency_provisioned boolean NOT NULL DEFAULT false,
  battery_level         smallint,
  apps_hash             text NOT NULL DEFAULT '',
  contacts_hash         text NOT NULL DEFAULT '',
  last_contacts_sync_id bigint REFERENCES contacts_sync_meta(id) ON DELETE SET NULL,
  applied_policy_hash   text NOT NULL DEFAULT '',      -- política que el equipo dice tener aplicada
  clock_offset_sec      int,                           -- desajuste del reloj respecto al servidor
  profile               jsonb NOT NULL DEFAULT '{}',
  enrolled_at           timestamptz NOT NULL DEFAULT now(),
  last_seen_at          timestamptz
);
CREATE INDEX IF NOT EXISTS idx_devices_group ON devices (group_id);
CREATE INDEX IF NOT EXISTS idx_devices_last_seen ON devices (last_seen_at DESC);

-- Equipos fuera de su perfil de grupo, con vencimiento.
CREATE TABLE IF NOT EXISTS device_overrides (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  device_id   uuid NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
  mode        text NOT NULL CHECK (mode IN ('public', 'emergency_pin', 'emergency_token')),
  reason      text,
  granted_by  uuid REFERENCES admin_users(id) ON DELETE SET NULL,   -- NULL si fue offline
  detail      jsonb NOT NULL DEFAULT '{}',
  starts_at   timestamptz NOT NULL DEFAULT now(),
  expires_at  timestamptz NOT NULL,
  ended_at    timestamptz,
  reported_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_overrides_active ON device_overrides (device_id) WHERE ended_at IS NULL;


-- ============================================================================
-- 6. CATÁLOGO DE APPS Y CONTENIDO
-- ============================================================================

CREATE TABLE IF NOT EXISTS applications (
  id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  package    text NOT NULL UNIQUE,
  title      text NOT NULL,
  source     text NOT NULL CHECK (source IN ('play', 'pack', 'web_shortcut')),
  icon_url   text,
  config     jsonb NOT NULL DEFAULT '{}',
  created_by uuid REFERENCES admin_users(id) ON DELETE SET NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);

-- files: [{"abi":"armeabi-v7a","url":"...","sha256":"...","size":123}, ...]
CREATE TABLE IF NOT EXISTS application_versions (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  app_id       uuid NOT NULL REFERENCES applications(id) ON DELETE CASCADE,
  version_code bigint NOT NULL,
  version_name text,
  min_sdk      int NOT NULL DEFAULT 26,
  files        jsonb NOT NULL DEFAULT '[]',
  uploaded_by  uuid REFERENCES admin_users(id) ON DELETE SET NULL,
  created_at   timestamptz NOT NULL DEFAULT now(),
  UNIQUE (app_id, version_code)
);

CREATE TABLE IF NOT EXISTS group_applications (
  group_id    uuid NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
  app_id      uuid NOT NULL REFERENCES applications(id) ON DELETE CASCADE,
  version_id  uuid REFERENCES application_versions(id) ON DELETE SET NULL,
  action      text NOT NULL DEFAULT 'install' CHECK (action IN ('install', 'optional', 'remove')),
  show_icon   boolean NOT NULL DEFAULT true,
  assigned_by uuid REFERENCES admin_users(id) ON DELETE SET NULL,
  assigned_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (group_id, app_id)
);

CREATE TABLE IF NOT EXISTS device_apps (
  device_id    uuid NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
  package      text NOT NULL,
  version_code bigint NOT NULL,
  version_name text,
  updated_at   timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (device_id, package)
);

-- Catálogo de contenido: normativas en PDF o enlaces (SharePoint, etc.).
CREATE TABLE IF NOT EXISTS content_items (
  id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  title      text NOT NULL,
  kind       text NOT NULL CHECK (kind IN ('link', 'file')),
  url        text,
  file_key   text,
  sha256     text,
  version    int NOT NULL DEFAULT 1,
  created_by uuid REFERENCES admin_users(id) ON DELETE SET NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS group_content (
  group_id   uuid NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
  content_id uuid NOT NULL REFERENCES content_items(id) ON DELETE CASCADE,
  PRIMARY KEY (group_id, content_id)
);


-- ============================================================================
-- 7. ÓRDENES REMOTAS
-- ============================================================================

-- Un lote agrupa las órdenes de una misma acción (despliegue masivo, etc.):
-- sirve para seguir su avance y para cancelarlo o deshacerlo.
CREATE TABLE IF NOT EXISTS command_batches (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  kind         text NOT NULL,
  label        text,
  created_by   uuid REFERENCES admin_users(id) ON DELETE SET NULL,
  created_at   timestamptz NOT NULL DEFAULT now(),
  cancelled_at timestamptz,
  cancelled_by uuid REFERENCES admin_users(id) ON DELETE SET NULL
);

CREATE TABLE IF NOT EXISTS commands (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  device_id    uuid NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
  batch_id     uuid REFERENCES command_batches(id) ON DELETE SET NULL,
  created_by   uuid REFERENCES admin_users(id) ON DELETE SET NULL,   -- NULL = automática
  type         text NOT NULL,
  payload      jsonb NOT NULL DEFAULT '{}',
  status       text NOT NULL DEFAULT 'pending'
               CHECK (status IN ('pending', 'delivered', 'ok', 'failed', 'expired')),
  attempts     int NOT NULL DEFAULT 0,
  not_before   timestamptz,
  expires_at   timestamptz,
  created_at   timestamptz NOT NULL DEFAULT now(),
  delivered_at timestamptz,
  finished_at  timestamptz,
  result       jsonb
);
CREATE INDEX IF NOT EXISTS idx_commands_active
  ON commands (device_id, created_at) WHERE status IN ('pending', 'delivered');
CREATE INDEX IF NOT EXISTS idx_commands_batch ON commands (batch_id) WHERE batch_id IS NOT NULL;


-- ============================================================================
-- 8. TELEMETRÍA DE LOS EQUIPOS
-- ============================================================================
-- Datos personales sensibles: acceso con permisos propios y auditado.

CREATE TABLE IF NOT EXISTS device_locations_latest (
  device_id   uuid PRIMARY KEY REFERENCES devices(id) ON DELETE CASCADE,
  lat         double precision NOT NULL,
  lon         double precision NOT NULL,
  accuracy    real,
  battery     smallint,
  recorded_at timestamptz NOT NULL,
  received_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS device_locations_history (
  id          bigserial PRIMARY KEY,
  device_id   uuid NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
  lat         double precision NOT NULL,
  lon         double precision NOT NULL,
  accuracy    real,
  battery     smallint,
  recorded_at timestamptz NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_loc_hist_device_time ON device_locations_history (device_id, recorded_at DESC);

CREATE TABLE IF NOT EXISTS device_domain_usage (
  device_id    uuid NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
  bucket_start timestamptz NOT NULL,
  domain       text NOT NULL,
  hits         int NOT NULL DEFAULT 0,
  blocked_hits int NOT NULL DEFAULT 0,
  bytes_tx     bigint NOT NULL DEFAULT 0,
  bytes_rx     bigint NOT NULL DEFAULT 0,
  PRIMARY KEY (device_id, bucket_start, domain)
);
CREATE INDEX IF NOT EXISTS idx_domain_usage_time ON device_domain_usage (bucket_start DESC);
CREATE INDEX IF NOT EXISTS idx_domain_usage_domain ON device_domain_usage (domain, bucket_start DESC);

CREATE TABLE IF NOT EXISTS device_telemetry_events (
  id          bigserial PRIMARY KEY,
  device_id   uuid NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
  event_type  text NOT NULL,                           -- ej. 'emergency_unlock', 'policy_applied'
  detail      jsonb NOT NULL DEFAULT '{}',
  occurred_at timestamptz NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_telemetry_device_time ON device_telemetry_events (device_id, occurred_at DESC);


-- ============================================================================
-- 9. SEMILLAS INICIALES
-- ============================================================================

INSERT INTO permissions (code, category, description, dangerous, sensitive) VALUES
  -- Equipos
  ('devices.read',          'Equipos',      'Ver equipos, su estado y apps instaladas',                      false, false),
  ('devices.edit',          'Equipos',      'Editar nombre y datos de un equipo',                            false, false),
  ('devices.lock',          'Equipos',      'Bloquear la pantalla de un equipo',                             false, false),
  ('devices.command',       'Equipos',      'Enviar órdenes operativas (ubicar ahora, forzar check-in)',     false, false),
  ('devices.move',          'Equipos',      'Mover equipos entre grupos',                                    false, false),
  ('devices.override',      'Equipos',      'Sacar un equipo de su perfil de grupo (perfil público)',        true,  false),
  ('devices.release_owner', 'Equipos',      'Liberar el Device Owner de un equipo',                          true,  false),
  ('devices.delete',        'Equipos',      'Eliminar equipos de la consola',                                true,  false),
  ('devices.wipe',          'Equipos',      'Borrar de fábrica un equipo',                                   true,  false),
  -- Grupos y políticas
  ('groups.read',           'Grupos',       'Ver grupos',                                                    false, false),
  ('groups.write',          'Grupos',       'Crear y editar grupos',                                         false, false),
  ('groups.delete',         'Grupos',       'Eliminar grupos',                                               true,  false),
  ('policies.read',         'Políticas',    'Ver políticas e historial de versiones',                        false, false),
  ('policies.write',        'Políticas',    'Editar políticas de grupo',                                     false, false),
  ('policies.rollback',     'Políticas',    'Volver a una versión anterior de una política',                 false, false),
  -- Catálogo y despliegues
  ('catalog.read',          'Catálogo',     'Ver el catálogo de apps',                                       false, false),
  ('catalog.write',         'Catálogo',     'Crear y editar apps y versiones del catálogo',                  false, false),
  ('catalog.assign',        'Catálogo',     'Asignar apps a grupos',                                         false, false),
  ('catalog.delete',        'Catálogo',     'Eliminar apps del catálogo',                                    false, false),
  ('deployments.create',    'Despliegues',  'Crear despliegues y programarlos',                              false, false),
  ('deployments.cancel',    'Despliegues',  'Cancelar o deshacer despliegues',                               false, false),
  -- Contenido y contactos
  ('content.read',          'Contenido',    'Ver el catálogo de contenido',                                  false, false),
  ('content.write',         'Contenido',    'Subir y editar documentos y enlaces',                           false, false),
  ('content.delete',        'Contenido',    'Eliminar contenido',                                            false, false),
  ('contacts.read',         'Contactos',    'Ver el directorio corporativo',                                 false, false),
  ('contacts.sync',         'Contactos',    'Lanzar la sincronización con AD',                               false, false),
  -- Enrolamiento
  ('enrollment.create',     'Enrolamiento', 'Generar tokens y códigos QR de enrolamiento',                   false, false),
  ('enrollment.revoke',     'Enrolamiento', 'Revocar tokens de enrolamiento',                                false, false),
  -- Telemetría (datos personales)
  ('telemetry.read',        'Telemetría',   'Ver eventos y estado de telemetría',                            false, false),
  ('locations.read',        'Telemetría',   'Ver ubicaciones de los equipos',                                false, true),
  ('domains.read',          'Telemetría',   'Ver el consumo de dominios',                                    false, true),
  -- Administración
  ('users.read',            'Administración','Ver usuarios de la consola',                                   false, false),
  ('users.write',           'Administración','Crear y editar usuarios de la consola',                        false, false),
  ('users.delete',          'Administración','Eliminar usuarios de la consola',                              true,  false),
  ('roles.manage',          'Administración','Crear roles y asignar permisos',                               true,  false),
  ('ad_mappings.manage',    'Administración','Gestionar el mapeo de grupos de AD a roles',                   true,  false),
  -- Emergencia y auditoría
  ('emergency.generate_pin','Emergencia',   'Generar PIN de emergencia (servicio aparte)',                   true,  true),
  ('emergency.view_log',    'Emergencia',   'Ver el registro de usos de emergencia',                         false, true),
  ('audit.read',            'Auditoría',    'Ver el registro de auditoría',                                  false, true)
ON CONFLICT (code) DO NOTHING;

INSERT INTO groups (name, description, policy)
VALUES ('Piloto', 'Grupo inicial de pruebas',
        '{"hide_play_store": false, "disable_camera": false, "checkin_interval_sec": 300, "blocked_domains": [], "vpn_filter_enabled": false}')
ON CONFLICT (name) DO NOTHING;

INSERT INTO contacts_sync_meta (contacts_hash, total_contacts)
SELECT '', 0 WHERE NOT EXISTS (SELECT 1 FROM contacts_sync_meta);

-- El primer super administrador NO se crea aquí (la contraseña va con hash):
-- el backend lo creará al arrancar a partir de variables de entorno.

-- +goose Down
-- Intencionalmente vacío: el esquema inicial no se revierte.