package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/tercia/watcher-backend/internal/domain"
)

func normalizeCatalogSource(raw string) string {
	switch raw {
	case "play", "play_store":
		return "play_store"
	case "pack", "custom_apk":
		return "custom_apk"
	default:
		return raw
	}
}

type catalogFileEntry struct {
	URL    string `json:"url"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

func (s *Store) ListCatalogApps(ctx context.Context) ([]domain.CatalogApp, error) {
	rows, err := s.q.Query(ctx, `
		SELECT a.id::text, a.package, a.title, a.source, a.icon_url, a.developer,
		       a.short_description, a.external_url, a.object_key, a.storage_provider,
		       a.created_at, a.updated_at,
		       v.version_code, v.version_name, v.files
		FROM applications a
		LEFT JOIN LATERAL (
			SELECT version_code, version_name, files
			FROM application_versions av
			WHERE av.app_id = a.id
			ORDER BY av.version_code DESC
			LIMIT 1
		) v ON true
		ORDER BY a.updated_at DESC, a.title ASC
	`)
	if err != nil {
		return nil, fmt.Errorf("listando catálogo: %w", err)
	}
	defer rows.Close()

	out := []domain.CatalogApp{}
	for rows.Next() {
		var item domain.CatalogApp
		var rawSource string
		var filesRaw json.RawMessage
		if err := rows.Scan(
			&item.ID, &item.PackageName, &item.Title, &rawSource, &item.IconURL,
			&item.Developer, &item.ShortDescription, &item.ExternalURL,
			&item.ObjectKey, &item.StorageProvider,
			&item.CreatedAt, &item.UpdatedAt, &item.VersionCode, &item.VersionName, &filesRaw,
		); err != nil {
			return nil, err
		}
		item.Source = normalizeCatalogSource(rawSource)
		item.DisplayName = item.Title
		if len(filesRaw) > 0 {
			var files []catalogFileEntry
			if json.Unmarshal(filesRaw, &files) == nil && len(files) > 0 {
				if files[0].URL != "" {
					u := files[0].URL
					item.DownloadURL = &u
				}
				if files[0].SHA256 != "" {
					sh := files[0].SHA256
					item.SHA256 = &sh
				}
				if files[0].Size > 0 {
					sz := files[0].Size
					item.SizeBytes = &sz
				}
			}
		}
		if item.DownloadURL == nil && item.ExternalURL != nil {
			item.DownloadURL = item.ExternalURL
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *Store) GetCatalogApp(ctx context.Context, id string) (domain.CatalogApp, error) {
	var item domain.CatalogApp
	var rawSource string
	var filesRaw json.RawMessage
	err := s.q.QueryRow(ctx, `
		SELECT a.id::text, a.package, a.title, a.source, a.icon_url, a.developer,
		       a.short_description, a.external_url, a.object_key, a.storage_provider,
		       a.created_at, a.updated_at,
		       v.version_code, v.version_name, v.files
		FROM applications a
		LEFT JOIN LATERAL (
			SELECT version_code, version_name, files
			FROM application_versions av
			WHERE av.app_id = a.id
			ORDER BY av.version_code DESC
			LIMIT 1
		) v ON true
		WHERE a.id::text = $1
	`, id).Scan(
		&item.ID, &item.PackageName, &item.Title, &rawSource, &item.IconURL,
		&item.Developer, &item.ShortDescription, &item.ExternalURL,
		&item.ObjectKey, &item.StorageProvider,
		&item.CreatedAt, &item.UpdatedAt, &item.VersionCode, &item.VersionName, &filesRaw,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.CatalogApp{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.CatalogApp{}, fmt.Errorf("consultando app %s: %w", id, err)
	}
	item.Source = normalizeCatalogSource(rawSource)
	item.DisplayName = item.Title
	if len(filesRaw) > 0 {
		var files []catalogFileEntry
		if json.Unmarshal(filesRaw, &files) == nil && len(files) > 0 {
			if files[0].URL != "" {
				u := files[0].URL
				item.DownloadURL = &u
			}
			if files[0].SHA256 != "" {
				sh := files[0].SHA256
				item.SHA256 = &sh
			}
			if files[0].Size > 0 {
				sz := files[0].Size
				item.SizeBytes = &sz
			}
		}
	}
	if item.DownloadURL == nil && item.ExternalURL != nil {
		item.DownloadURL = item.ExternalURL
	}
	return item, nil
}

func (s *Store) UpsertPlayStoreApp(ctx context.Context, in domain.CreatePlayStoreAppInput, createdBy string) (string, error) {
	var id string
	err := s.q.QueryRow(ctx, `
		INSERT INTO applications (package, title, source, icon_url, developer, short_description, created_by, updated_at)
		VALUES ($1, $2, 'play_store', NULLIF($3, ''), NULLIF($4, ''), NULLIF($5, ''), NULLIF($6, '')::uuid, now())
		ON CONFLICT (package) DO UPDATE SET
			title             = EXCLUDED.title,
			source            = 'play_store',
			icon_url          = COALESCE(EXCLUDED.icon_url, applications.icon_url),
			developer         = COALESCE(EXCLUDED.developer, applications.developer),
			short_description = COALESCE(EXCLUDED.short_description, applications.short_description),
			updated_at        = now()
		RETURNING id::text
	`, in.PackageName, in.Title, in.IconURL, in.Developer, in.ShortDescription, createdBy).Scan(&id)
	if err != nil {
		return "", fmt.Errorf("guardando app de Play Store %s: %w", in.PackageName, err)
	}
	return id, nil
}

func (s *Store) UpsertCustomAPKApp(ctx context.Context, in domain.CreateCustomAPKInput, createdBy string) (string, error) {
	provider := in.StorageProvider
	if provider != "r2" {
		provider = "external"
	}
	var id string
	err := s.InTx(ctx, func(tx *Store) error {
		err := tx.q.QueryRow(ctx, `
			INSERT INTO applications (package, title, source, external_url, object_key, storage_provider, created_by, updated_at)
			VALUES ($1, $2, 'custom_apk', NULLIF($3, ''), NULLIF($4, ''), $5, NULLIF($6, '')::uuid, now())
			ON CONFLICT (package) DO UPDATE SET
				title            = EXCLUDED.title,
				source           = 'custom_apk',
				external_url     = COALESCE(EXCLUDED.external_url, applications.external_url),
				object_key       = COALESCE(EXCLUDED.object_key, applications.object_key),
				storage_provider = EXCLUDED.storage_provider,
				updated_at       = now()
			RETURNING id::text
		`, in.PackageName, in.Title, in.ExternalURL, in.ObjectKey, provider, createdBy).Scan(&id)
		if err != nil {
			return err
		}
		vc := in.VersionCode
		if vc <= 0 {
			vc = 1
		}
		files, _ := json.Marshal([]catalogFileEntry{{
			URL:    in.ExternalURL,
			SHA256: in.SHA256,
			Size:   in.SizeBytes,
		}})
		_, err = tx.UpsertApplicationVersion(ctx, id, vc, in.VersionName, 26, files)
		return err
	})
	if err != nil {
		return "", fmt.Errorf("guardando APK propio %s: %w", in.PackageName, err)
	}
	return id, nil
}

func (s *Store) UpdateCatalogApp(ctx context.Context, id string, in domain.UpdateCatalogAppInput) error {
	title := in.DisplayName
	if title == nil || *title == "" {
		title = in.Title
	}
	tag, err := s.q.Exec(ctx, `
		UPDATE applications
		SET title        = COALESCE(NULLIF($2, ''), title),
		    package      = COALESCE(NULLIF($3, ''), package),
		    external_url = COALESCE(NULLIF($4, ''), external_url),
		    updated_at   = now()
		WHERE id::text = $1
	`, id, derefStr(title), derefStr(in.PackageName), derefStr(in.ExternalURL))
	if err != nil {
		return fmt.Errorf("actualizando app %s: %w", id, err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) DeleteCatalogApp(ctx context.Context, id string) error {
	tag, err := s.q.Exec(ctx, `DELETE FROM applications WHERE id::text = $1`, id)
	if err != nil {
		return fmt.Errorf("eliminando app %s: %w", id, err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) ListGroupDeviceIDs(ctx context.Context, groupID string) ([]string, error) {
	rows, err := s.q.Query(ctx, `SELECT id::text FROM devices WHERE group_id::text = $1`, groupID)
	if err != nil {
		return nil, fmt.Errorf("listando equipos del grupo %s: %w", groupID, err)
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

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
		  AND COALESCE(d.enrollment_status, 'enrolled') = 'enrolled'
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

// GetLatestWatcherCatalogVersion devuelve la última versión registrada de WatcherMDM en application_versions.
func (s *Store) GetLatestWatcherCatalogVersion(ctx context.Context) (int64, string, string, error) {
	var (
		vc       int64
		vn       *string
		filesRaw json.RawMessage
	)
	err := s.q.QueryRow(ctx, `
		SELECT av.version_code, av.version_name, av.files
		FROM application_versions av
		JOIN applications a ON a.id = av.app_id
		WHERE a.package = 'com.tercia.watchermdm'
		ORDER BY av.version_code DESC
		LIMIT 1
	`).Scan(&vc, &vn, &filesRaw)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, "", "", domain.ErrNotFound
	}
	if err != nil {
		return 0, "", "", err
	}
	var sha string
	var files []catalogFileEntry
	if len(filesRaw) > 0 && json.Unmarshal(filesRaw, &files) == nil && len(files) > 0 {
		sha = files[0].SHA256
	}
	vName := ""
	if vn != nil {
		vName = *vn
	}
	return vc, vName, sha, nil
}

// UpdatePilotTargetAgentVersion actualiza la versión objetivo únicamente para grupos en canal 'pilot'.
func (s *Store) UpdatePilotTargetAgentVersion(ctx context.Context, versionCode int64, versionName, sha256 string) error {
	_, err := s.q.Exec(ctx, `
		UPDATE groups
		SET target_agent_version_code = $1,
		    target_agent_version_name = $2,
		    target_agent_sha256       = $3,
		    updated_at                = now()
		WHERE release_channel = 'pilot'
	`, versionCode, versionName, sha256)
	if err != nil {
		return fmt.Errorf("actualizando versión objetivo del canal piloto: %w", err)
	}
	return nil
}
