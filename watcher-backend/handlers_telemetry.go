package main

import (
	"encoding/json"
	"net/http"
	"time"
)

// GET /api/v1/admin/devices/{id}/locations
func (s *Server) handleDeviceLocations(w http.ResponseWriter, r *http.Request) {
	adm := r.Context().Value(ctxAdmin).(AdminContext)
	deviceID := r.PathValue("id")

	type locRow struct {
		Lat        float64   `json:"lat"`
		Lon        float64   `json:"lon"`
		Accuracy   *float32  `json:"accuracy"`
		Battery    *int16    `json:"battery"`
		RecordedAt time.Time `json:"recordedAt"`
	}

	var latest locRow
	var latestPtr *locRow
	if s.db.QueryRow(r.Context(), `
		SELECT lat, lon, accuracy, battery, recorded_at
		FROM device_locations_latest WHERE device_id = $1::uuid
	`, deviceID).Scan(&latest.Lat, &latest.Lon, &latest.Accuracy, &latest.Battery, &latest.RecordedAt) == nil {
		latestPtr = &latest
	}

	history := []locRow{}
	if rows, err := s.db.Query(r.Context(), `
		SELECT lat, lon, accuracy, battery, recorded_at
		FROM device_locations_history
		WHERE device_id = $1::uuid
		ORDER BY recorded_at DESC LIMIT 100
	`, deviceID); err == nil {
		defer rows.Close()
		for rows.Next() {
			var h locRow
			if rows.Scan(&h.Lat, &h.Lon, &h.Accuracy, &h.Battery, &h.RecordedAt) == nil {
				history = append(history, h)
			}
		}
	}

	s.logAudit(r.Context(), adm, "view_device_locations", deviceID, map[string]int{"historyCount": len(history)})
	writeJSON(w, http.StatusOK, map[string]any{"latest": latestPtr, "history": history})
}

// GET /api/v1/admin/devices/{id}/domains
func (s *Server) handleDeviceDomains(w http.ResponseWriter, r *http.Request) {
	adm := r.Context().Value(ctxAdmin).(AdminContext)
	deviceID := r.PathValue("id")

	rows, err := s.db.Query(r.Context(), `
		SELECT domain,
		       SUM(hits)::bigint AS total_hits,
		       SUM(blocked_hits)::bigint AS total_blocked,
		       SUM(bytes_tx)::bigint AS total_tx,
		       SUM(bytes_rx)::bigint AS total_rx,
		       MAX(bucket_start) AS last_seen
		FROM device_domain_usage
		WHERE device_id = $1::uuid
		  AND bucket_start >= now() - interval '30 days'
		GROUP BY domain
		ORDER BY (SUM(bytes_tx) + SUM(bytes_rx)) DESC, SUM(hits) DESC
		LIMIT 100
	`, deviceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "error consultando dominios")
		return
	}
	defer rows.Close()

	type domRow struct {
		Domain      string    `json:"domain"`
		Hits        int64     `json:"hits"`
		BlockedHits int64     `json:"blockedHits"`
		BytesTx     int64     `json:"bytesTx"`
		BytesRx     int64     `json:"bytesRx"`
		LastSeen    time.Time `json:"lastSeen"`
	}
	list := []domRow{}
	for rows.Next() {
		var d domRow
		if rows.Scan(&d.Domain, &d.Hits, &d.BlockedHits, &d.BytesTx, &d.BytesRx, &d.LastSeen) == nil {
			list = append(list, d)
		}
	}

	s.logAudit(r.Context(), adm, "view_device_domains", deviceID, map[string]int{"domainsCount": len(list)})
	writeJSON(w, http.StatusOK, map[string]any{"domains": list})
}

// GET /api/v1/admin/devices/{id}/events
func (s *Server) handleDeviceEvents(w http.ResponseWriter, r *http.Request) {
	deviceID := r.PathValue("id")
	rows, err := s.db.Query(r.Context(), `
		SELECT id, event_type, detail, occurred_at
		FROM device_telemetry_events
		WHERE device_id = $1::uuid
		ORDER BY occurred_at DESC LIMIT 100
	`, deviceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "error consultando eventos")
		return
	}
	defer rows.Close()

	type evRow struct {
		ID         int64           `json:"id"`
		EventType  string          `json:"eventType"`
		Detail     json.RawMessage `json:"detail"`
		OccurredAt time.Time       `json:"occurredAt"`
	}
	list := []evRow{}
	for rows.Next() {
		var e evRow
		if rows.Scan(&e.ID, &e.EventType, &e.Detail, &e.OccurredAt) == nil {
			list = append(list, e)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": list})
}