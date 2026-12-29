

CREATE INDEX IF NOT EXISTS idx_corporate_contacts_active
  ON corporate_contacts (active, full_name);

-- +goose Down
DROP TABLE IF EXISTS corporate_contacts;
