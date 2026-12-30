-- +goose Up
CREATE INDEX IF NOT EXISTS idx_corporate_contacts_active
  ON corporate_contacts (active, display_name);

-- +goose Down
DROP INDEX IF EXISTS idx_corporate_contacts_active;
