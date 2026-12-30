-- +goose Up
-- Jerarquía tipo Active Directory en groups + campos de usuario asignado en devices + catálogo unificado.

ALTER TABLE groups
  ADD COLUMN IF NOT EXISTS parent_id uuid REFERENCES groups(id) ON DELETE SET NULL,
  ADD COLUMN IF NOT EXISTS kind text NOT NULL DEFAULT 'group';

CREATE INDEX IF NOT EXISTS idx_groups_parent ON groups (parent_id);

ALTER TABLE devices
  ADD COLUMN IF NOT EXISTS assigned_user text,
  ADD COLUMN IF NOT EXISTS assigned_email text;

ALTER TABLE applications DROP CONSTRAINT IF EXISTS applications_source_check;
ALTER TABLE applications
  ADD CONSTRAINT applications_source_check
  CHECK (source IN ('play', 'pack', 'web_shortcut', 'custom_apk', 'play_store'));

ALTER TABLE applications
  ADD COLUMN IF NOT EXISTS developer text,
  ADD COLUMN IF NOT EXISTS short_description text,
  ADD COLUMN IF NOT EXISTS external_url text,
  ADD COLUMN IF NOT EXISTS updated_at timestamptz NOT NULL DEFAULT now();

-- +goose Down
-- Migración aditiva idempotente; sin reversión destructiva.
