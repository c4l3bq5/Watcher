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

type locateCommandResultPayload struct {
	Lat        *float64 `json:"lat"`
	Lon        *float64 `json:"lon"`
	Accuracy   *float64 `json:"accuracy"`
	Battery    *int16   `json:"battery"`
	RecordedAt string   `json:"recordedAt"`
}

func (s *Store) SaveDeviceLocation(ctx context.Context, deviceID string, loc domain.DeviceLocation) error {
	recordedAt := loc.RecordedAt
	if recordedAt.IsZero() {
		recordedAt = time.Now().UTC()
	}

	_, err := s.q.Exec(ctx, `
		INSERT INTO device_locations_latest (device_id, lat, lon, accuracy, battery, recorded_at, received_at)
		VALUES ($1::uuid, $2, $3, $4, $5, $6, now())
		ON CONFLICT (device_id) DO UPDATE SET
			lat         = EXCLUDED.lat,
			lon         = EXCLUDED.lon,
			accuracy    = EXCLUDED.accuracy,
			battery     = EXCLUDED.battery,
			recorded_at = EXCLUDED.recorded_at,
			received_at = now()
	`, deviceID, loc.Lat, loc.Lon, loc.Accuracy, loc.Battery, recordedAt)
	if err != nil {
		return fmt.Errorf("guardando última ubicación: %w", err)
	}

	_, err = s.q.Exec(ctx, `
		INSERT INTO device_locations_history (device_id, lat, lon, accuracy, battery, recorded_at)
		VALUES ($1::uuid, $2, $3, $4, $5, $6)
	`, deviceID, loc.Lat, loc.Lon, loc.Accuracy, loc.Battery, recordedAt)
	if err != nil {
		return fmt.Errorf("guardando historial de ubicación: %w", err)
	}
	return nil
}

func (s *Store) PersistLocateCommandResults(ctx context.Context, deviceID string, results []domain.CommandResult) error {
	for _, r := range results {
		if r.Status != "ok" || len(r.Result) == 0 {
			continue
		}
		var cmdType string
		err := s.q.QueryRow(ctx, `
			SELECT type FROM commands
			WHERE id = $1::uuid AND device_id = $2::uuid
		`, r.CommandID, deviceID).Scan(&cmdType)
		if err != nil || cmdType != "locate" {
			continue
		}

		var p locateCommandResultPayload
		if err := json.Unmarshal(r.Result, &p); err != nil || p.Lat == nil || p.Lon == nil {
			continue
		}

		recAt := time.Now().UTC()
		if p.RecordedAt != "" {
			if parsed, err := time.Parse(time.RFC3339, p.RecordedAt); err == nil {
				recAt = parsed.UTC()
			}
		}

		if err := s.SaveDeviceLocation(ctx, deviceID, domain.DeviceLocation{
			Lat:        *p.Lat,
			Lon:        *p.Lon,
			Accuracy:   p.Accuracy,
			Battery:    p.Battery,
			RecordedAt: recAt,
		}); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) GetLatestDeviceLocation(ctx context.Context, deviceID string) (*domain.DeviceLocation, error) {
	var loc domain.DeviceLocation
	err := s.q.QueryRow(ctx, `
		SELECT lat, lon, accuracy, battery, recorded_at, received_at
		FROM device_locations_latest
		WHERE device_id = $1::uuid
	`, deviceID).Scan(&loc.Lat, &loc.Lon, &loc.Accuracy, &loc.Battery, &loc.RecordedAt, &loc.ReceivedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("consultando última ubicación: %w", err)
	}
	return &loc, nil
}

func (s *Store) ListDeviceLocationHistory(ctx context.Context, deviceID string, limit int) ([]domain.DeviceLocation, error) {
	if limit <= 0 || limit > 500 {
		limit = 50
	}
	rows, err := s.q.Query(ctx, `
		SELECT lat, lon, accuracy, battery, recorded_at
		FROM device_locations_history
		WHERE device_id = $1::uuid
		ORDER BY recorded_at DESC
		LIMIT $2
	`, deviceID, limit)
	if err != nil {
		return nil, fmt.Errorf("listando historial de ubicaciones: %w", err)
	}
	defer rows.Close()

	out := []domain.DeviceLocation{}
	for rows.Next() {
		var loc domain.DeviceLocation
		if err := rows.Scan(&loc.Lat, &loc.Lon, &loc.Accuracy, &loc.Battery, &loc.RecordedAt); err != nil {
			return nil, err
		}
		out = append(out, loc)
	}
	return out, rows.Err()
}