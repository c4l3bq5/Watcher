-- +goose Up
ALTER TABLE device_apps
  ADD COLUMN IF NOT EXISTS app_label text,
  ADD COLUMN IF NOT EXISTS is_system boolean;

ALTER TABLE applications
  ADD COLUMN IF NOT EXISTS object_key text,
  ADD COLUMN IF NOT EXISTS storage_provider text NOT NULL DEFAULT 'external';

ALTER TABLE applications DROP CONSTRAINT IF EXISTS applications_storage_provider_check;
ALTER TABLE applications
  ADD CONSTRAINT applications_storage_provider_check
  CHECK (storage_provider IN ('external', 'r2'));

CREATE TABLE IF NOT EXISTS wallpapers (
  id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  filename         text NOT NULL UNIQUE,
  object_key       text,
  storage_provider text NOT NULL DEFAULT 'local' CHECK (storage_provider IN ('local', 'r2')),
  url              text NOT NULL DEFAULT '',
  sha256           text NOT NULL,
  content_type     text NOT NULL,
  size_bytes       bigint NOT NULL DEFAULT 0,
  created_at       timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE IF EXISTS wallpapers;
ALTER TABLE applications DROP CONSTRAINT IF EXISTS applications_storage_provider_check;
ALTER TABLE applications
  DROP COLUMN IF EXISTS storage_provider,
  DROP COLUMN IF EXISTS object_key;
ALTER TABLE device_apps
  DROP COLUMN IF EXISTS is_system,
  DROP COLUMN IF EXISTS app_label;
