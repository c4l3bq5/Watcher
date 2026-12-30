-- +goose Up
-- Permisos propios, estado deseado de versión del agente, resultados de política y diagnóstico remoto.

INSERT INTO permissions (code, category, description, dangerous, sensitive) VALUES
  ('devices.update_agent', 'Equipos', 'Enviar o promover actualización del agente WatcherMDM', false, false),
  ('devices.diagnostics',  'Equipos', 'Solicitar y ver diagnóstico remoto del equipo', false, true)
ON CONFLICT (code) DO NOTHING;

ALTER TABLE groups
  ADD COLUMN IF NOT EXISTS release_channel text NOT NULL DEFAULT 'stable',
  ADD COLUMN IF NOT EXISTS target_agent_version_code bigint NOT NULL DEFAULT 0,
  ADD COLUMN IF NOT EXISTS target_agent_version_name text NOT NULL DEFAULT '',
  ADD COLUMN IF NOT EXISTS target_agent_sha256 text NOT NULL DEFAULT '';

ALTER TABLE groups DROP CONSTRAINT IF EXISTS groups_release_channel_check;
ALTER TABLE groups
  ADD CONSTRAINT groups_release_channel_check
  CHECK (release_channel IN ('pilot', 'stable'));

UPDATE groups SET release_channel = 'pilot' WHERE name = 'Piloto';

ALTER TABLE devices
  ADD COLUMN IF NOT EXISTS watcher_version_code bigint NOT NULL DEFAULT 0,
  ADD COLUMN IF NOT EXISTS agent_update_status text NOT NULL DEFAULT 'idle',
  ADD COLUMN IF NOT EXISTS agent_update_target_code bigint NOT NULL DEFAULT 0,
  ADD COLUMN IF NOT EXISTS agent_update_attempts int NOT NULL DEFAULT 0,
  ADD COLUMN IF NOT EXISTS agent_update_next_attempt_at timestamptz,
  ADD COLUMN IF NOT EXISTS agent_update_last_error text;

ALTER TABLE devices DROP CONSTRAINT IF EXISTS devices_agent_update_status_check;
ALTER TABLE devices
  ADD CONSTRAINT devices_agent_update_status_check
  CHECK (agent_update_status IN ('idle', 'pending', 'updating', 'up_to_date', 'failed'));

CREATE TABLE IF NOT EXISTS device_policy_outcomes (
  device_id     uuid NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
  rule_key      text NOT NULL,
  status        text NOT NULL CHECK (status IN ('ok', 'failed', 'skipped')),
  error_class   text NOT NULL DEFAULT '',
  error_message text NOT NULL DEFAULT '',
  policy_hash   text NOT NULL DEFAULT '',
  updated_at    timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (device_id, rule_key)
);

CREATE TABLE IF NOT EXISTS device_diagnostics (
  id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  device_id  uuid NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
  payload    jsonb NOT NULL,
  size_bytes int NOT NULL DEFAULT 0,
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_device_diagnostics_dev_time
  ON device_diagnostics (device_id, created_at DESC);

-- +goose Down
DROP TABLE IF EXISTS device_diagnostics;
DROP TABLE IF EXISTS device_policy_outcomes;
ALTER TABLE devices DROP CONSTRAINT IF EXISTS devices_agent_update_status_check;
ALTER TABLE devices
  DROP COLUMN IF EXISTS agent_update_last_error,
  DROP COLUMN IF EXISTS agent_update_next_attempt_at,
  DROP COLUMN IF EXISTS agent_update_attempts,
  DROP COLUMN IF EXISTS agent_update_target_code,
  DROP COLUMN IF EXISTS agent_update_status,
  DROP COLUMN IF EXISTS watcher_version_code;
ALTER TABLE groups DROP CONSTRAINT IF EXISTS groups_release_channel_check;
ALTER TABLE groups
  DROP COLUMN IF EXISTS target_agent_sha256,
  DROP COLUMN IF EXISTS target_agent_version_name,
  DROP COLUMN IF EXISTS target_agent_version_code,
  DROP COLUMN IF EXISTS release_channel;
DELETE FROM permissions WHERE code IN ('devices.update_agent', 'devices.diagnostics');
