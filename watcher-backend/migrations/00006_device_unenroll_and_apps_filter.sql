-- +goose Up
-- Desvinculación de equipos (unenroll) y metadatos de apps visibles en launcher.

INSERT INTO permissions (code, category, description, dangerous, sensitive) VALUES
  ('devices.unenroll', 'Equipos', 'Desvincular equipos y liberar políticas del dispositivo', true, false)
ON CONFLICT (code) DO NOTHING;

-- Hereda el permiso en roles que ya administran el ciclo de vida de equipos.
INSERT INTO role_permissions (role_id, permission)
SELECT DISTINCT rp.role_id, 'devices.unenroll'
FROM role_permissions rp
WHERE rp.permission IN ('devices.release_owner', 'devices.delete')
ON CONFLICT (role_id, permission) DO NOTHING;

ALTER TABLE devices
  ADD COLUMN IF NOT EXISTS enrollment_status text NOT NULL DEFAULT 'enrolled',
  ADD COLUMN IF NOT EXISTS unenrolled_at timestamptz;

ALTER TABLE devices DROP CONSTRAINT IF EXISTS devices_enrollment_status_check;
ALTER TABLE devices
  ADD CONSTRAINT devices_enrollment_status_check
  CHECK (enrollment_status IN ('enrolled', 'unenrolling', 'unenrolled'));

-- Permite revocar device_token dejando token_hash en NULL (UNIQUE en PostgreSQL admite múltiples NULL).
ALTER TABLE devices
  ALTER COLUMN token_hash DROP NOT NULL;

CREATE INDEX IF NOT EXISTS idx_devices_enrollment_status ON devices (enrollment_status);

ALTER TABLE device_apps
  ADD COLUMN IF NOT EXISTS is_launchable boolean,
  ADD COLUMN IF NOT EXISTS is_hidden boolean;

-- +goose Down
ALTER TABLE device_apps
  DROP COLUMN IF EXISTS is_hidden,
  DROP COLUMN IF EXISTS is_launchable;
DROP INDEX IF EXISTS idx_devices_enrollment_status;
ALTER TABLE devices DROP CONSTRAINT IF EXISTS devices_enrollment_status_check;
ALTER TABLE devices
  DROP COLUMN IF EXISTS unenrolled_at,
  DROP COLUMN IF EXISTS enrollment_status;
DELETE FROM role_permissions WHERE permission = 'devices.unenroll';
DELETE FROM permissions WHERE code = 'devices.unenroll';
