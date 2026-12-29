-- +goose Up
CREATE TABLE IF NOT EXISTS corporate_contacts (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  external_id text UNIQUE NOT NULL,
  full_name   text NOT NULL,
  phone       text,
  email       text,
  department  text,
  job_title   text,
  active      boolean NOT NULL DEFAULT true,
  updated_at  timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_corporate_contacts_active
  ON corporate_contacts (active, full_name);

-- +goose Down
DROP TABLE IF EXISTS corporate_contacts;
