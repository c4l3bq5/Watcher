package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// UpsertApplication registra (o actualiza) una aplicación del catálogo y devuelve su id.
// Único por `package`; el source 'pack' corresponde a los APKs subidos por CD.
func (s *Store) UpsertApplication(ctx context.Context, pkg, title, source string) (string, error) {
	var id string
	err := s.q.QueryRow(ctx, `
		INSERT INTO applications (package, title, source)
		VALUES ($1, $2, $3)
		ON CONFLICT (package) DO UPDATE SET title = EXCLUDED.title
		RETURNING id::text
	`, pkg, title, source).Scan(&id)
	if err != nil {
		return "", fmt.Errorf("registrando aplicación %s: %w", pkg, err)
	}
	return id, nil
}

// UpsertApplicationVersion crea (o actualiza) la versión de una aplicación.
// `files` debe ser un array JSON: [{"abi":"universal","url":"...","sha256":"...","size":N}].
func (s *Store) UpsertApplicationVersion(ctx context.Context, appID string, versionCode int64, versionName string, minSdk int, files json.RawMessage) (string, error) {
	if len(files) == 0 {
		files = json.RawMessage(`[]`)
	}
	var id string
	err := s.q.QueryRow(ctx, `
		INSERT INTO application_versions (app_id, version_code, version_name, min_sdk, files)
		VALUES ($1::uuid, $2, NULLIF($3, ''), $4, $5::jsonb)
		ON CONFLICT (app_id, version_code) DO UPDATE SET
			version_name = EXCLUDED.version_name,
			min_sdk      = EXCLUDED.min_sdk,
			files        = EXCLUDED.files
		RETURNING id::text
	`, appID, versionCode, versionName, minSdk, string(files)).Scan(&id)
	if err != nil {
		return "", fmt.Errorf("registrando versión %d de %s: %w", versionCode, appID, err)
	}
	return id, nil
}

// GroupExistsByName informa si existe un grupo con ese nombre exacto.
func (s *Store) GroupExistsByName(ctx context.Context, name string) (bool, error) {
	var exists bool
	err := s.q.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM groups WHERE name = $1)`, name).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("consultando grupo %q: %w", name, err)
	}
	return exists, nil
}

// UpdateCandidate es un dispositivo candidato a actualización del agente WatcherMDM.
type UpdateCandidate struct {
	DeviceID       string
	WatcherVersion string // versiónName reportada en el check-in (devices.watcher_version)
	VersionCode    int64  // versionCode instalado según device_apps (0 = no reportado)
}

// ListWatcherUpdateCandidates devuelve los dispositivos ACTIVOS (vistos en los últimos
// `activeWithin`) del grupo `groupName` junto a la versión del agente que reportaron.
func (s *Store) ListWatcherUpdateCandidates(ctx context.Context, groupName, pkg string, activeWithin time.Duration) ([]UpdateCandidate, error) {
	cutoff := time.Now().UTC().Add(-activeWithin)
	rows, err := s.q.Query(ctx, `
		SELECT d.id::text, COALESCE(d.watcher_version, ''), COALESCE(da.version_code, 0)
		FROM devices d
		JOIN groups g ON g.id = d.group_id
		LEFT JOIN device_apps da ON da.device_id = d.id AND da.package = $2
		WHERE g.name = $1
		  AND d.last_seen_at IS NOT NULL
		  AND d.last_seen_at >= $3
		ORDER BY d.id
	`, groupName, pkg, cutoff)
	if err != nil {
		return nil, fmt.Errorf("listando candidatos de actualización: %w", err)
	}
	defer rows.Close()

	out := []UpdateCandidate{}
	for rows.Next() {
		var c UpdateCandidate
		if err := rows.Scan(&c.DeviceID, &c.WatcherVersion, &c.VersionCode); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// EnqueueCommandBatch crea un lote (command_batches) con una orden por cada dispositivo
// y devuelve cuántas órdenes quedaron encoladas. created_by = NULL => orden automática.
func (s *Store) EnqueueCommandBatch(ctx context.Context, kind, label string, deviceIDs []string, payload json.RawMessage, ttl time.Duration) (int, error) {
	if len(deviceIDs) == 0 {
		return 0, nil
	}
	if len(payload) == 0 {
		payload = json.RawMessage(`{}`)
	}
	if ttl <= 0 {
		ttl = 72 * time.Hour
	}
	expiresAt := time.Now().UTC().Add(ttl)

	queued := 0
	err := s.InTx(ctx, func(tx *Store) error {
		var batchID string
		if err := tx.q.QueryRow(ctx, `
			INSERT INTO command_batches (kind, label)
			VALUES ($1, NULLIF($2, ''))
			RETURNING id::text
		`, kind, label).Scan(&batchID); err != nil {
			return fmt.Errorf("creando lote de comandos: %w", err)
		}

		tag, err := tx.q.Exec(ctx, `
			INSERT INTO commands (device_id, batch_id, type, payload, expires_at)
			SELECT d.id, $2::uuid, $3, $4::jsonb, $5
			FROM devices d
			WHERE d.id::text = ANY($1::text[])
		`, deviceIDs, batchID, kind, string(payload), expiresAt)
		if err != nil {
			return fmt.Errorf("encolando órdenes de %s: %w", kind, err)
		}
		queued = int(tag.RowsAffected())
		return nil
	})
	if err != nil {
		return 0, err
	}
	return queued, nil
}
