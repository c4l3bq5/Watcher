package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/tercia/watcher-backend/internal/domain"
)

type WallpaperRecord struct {
	ID              string    `json:"id"`
	Filename        string    `json:"filename"`
	ObjectKey       *string   `json:"objectKey,omitempty"`
	StorageProvider string    `json:"storageProvider"`
	URL             string    `json:"url"`
	SHA256          string    `json:"sha256"`
	ContentType     string    `json:"contentType"`
	SizeBytes       int64     `json:"sizeBytes"`
	CreatedAt       time.Time `json:"createdAt"`
}

func (s *Store) UpsertWallpaper(ctx context.Context, w WallpaperRecord) error {
	provider := w.StorageProvider
	if provider != "r2" {
		provider = "local"
	}
	_, err := s.q.Exec(ctx, `
		INSERT INTO wallpapers (filename, object_key, storage_provider, url, sha256, content_type, size_bytes)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (filename) DO UPDATE SET
			object_key       = EXCLUDED.object_key,
			storage_provider = EXCLUDED.storage_provider,
			url              = EXCLUDED.url,
			sha256           = EXCLUDED.sha256,
			content_type     = EXCLUDED.content_type,
			size_bytes       = EXCLUDED.size_bytes
	`, w.Filename, w.ObjectKey, provider, w.URL, w.SHA256, w.ContentType, w.SizeBytes)
	if err != nil {
		return fmt.Errorf("guardando wallpaper %s: %w", w.Filename, err)
	}
	return nil
}

func (s *Store) ListWallpapersDB(ctx context.Context) ([]WallpaperRecord, error) {
	rows, err := s.q.Query(ctx, `
		SELECT id::text, filename, object_key, storage_provider, url, sha256, content_type, size_bytes, created_at
		FROM wallpapers
		ORDER BY created_at DESC
	`)
	if err != nil {
		return nil, fmt.Errorf("listando wallpapers: %w", err)
	}
	defer rows.Close()

	out := []WallpaperRecord{}
	for rows.Next() {
		var r WallpaperRecord
		if err := rows.Scan(&r.ID, &r.Filename, &r.ObjectKey, &r.StorageProvider, &r.URL, &r.SHA256, &r.ContentType, &r.SizeBytes, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) GetWallpaperDB(ctx context.Context, filename string) (WallpaperRecord, error) {
	var r WallpaperRecord
	err := s.q.QueryRow(ctx, `
		SELECT id::text, filename, object_key, storage_provider, url, sha256, content_type, size_bytes, created_at
		FROM wallpapers
		WHERE filename = $1
	`, filename).Scan(&r.ID, &r.Filename, &r.ObjectKey, &r.StorageProvider, &r.URL, &r.SHA256, &r.ContentType, &r.SizeBytes, &r.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return WallpaperRecord{}, domain.ErrNotFound
	}
	if err != nil {
		return WallpaperRecord{}, fmt.Errorf("consultando wallpaper %s: %w", filename, err)
	}
	return r, nil
}

func (s *Store) DeleteWallpaperDB(ctx context.Context, filename string) error {
	tag, err := s.q.Exec(ctx, `DELETE FROM wallpapers WHERE filename = $1`, filename)
	if err != nil {
		return fmt.Errorf("eliminando wallpaper %s: %w", filename, err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}
