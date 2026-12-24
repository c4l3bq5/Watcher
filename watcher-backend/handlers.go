package main

import (
	"encoding/json"
	"net/http"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// POST /api/v1/enroll
func (s *Server) handleEnroll(w http.ResponseWriter, r *http.Request) {
	var req struct {
		EnrollmentToken string          `json:"enrollmentToken"`
		HardwareID      string          `json:"hardwareId"`
		WatcherVersion  string          `json:"watcherVersion"`
		IsDeviceOwner   bool            `json:"isDeviceOwner"`
		Profile         json.RawMessage `json:"profile"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.EnrollmentToken == "" {
		writeError(w, http.StatusBadRequest, "enrollmentToken requerido")
		return
	}
	if len(req.Profile) == 0 {
		req.Profile = json.RawMessage(`{}`)
	}

	var meta struct {
		Manufacturer string   `json:"manufacturer"`
		Model        string   `json:"model"`
		SDK          int      `json:"sdk"`
		ABIs         []string `json:"abis"`
	}
	_ = json.Unmarshal(req.Profile, &meta)
	if meta.ABIs == nil {
		meta.ABIs = []string{}
	}

	tx, err := s.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "error iniciando transacción")
		return
	}
	defer tx.Rollback(r.Context())

	var groupID string
	err = tx.QueryRow(r.Context(), `
		UPDATE enrollment_tokens
		SET uses_count = uses_count + 1, last_used_at = now()
		WHERE token_hash = $1
		  AND revoked_at IS NULL
		  AND expires_at > now()
		  AND uses_count < max_uses
		RETURNING group_id::text
	`, hashToken(req.EnrollmentToken)).Scan(&groupID)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "token de enrolamiento inválido, revocado, expirado o agotado")
		return
	}

	rawDevTok, devTokHash, err := generateToken()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "error generando token")
		return
	}

	var hwID *string
	if req.HardwareID != "" {
		hwID = &req.HardwareID
	}

	var deviceID string
	if hwID != nil {
		err = tx.QueryRow(r.Context(), `
			INSERT INTO devices (group_id, hardware_id, token_hash, manufacturer, model, sdk, abis, watcher_version, is_device_owner, profile, last_seen_at)
			VALUES ($1::uuid, $2, $3, $4, $5, $6, $7, $8, $9, $10::jsonb, now())
			ON CONFLICT (hardware_id) DO UPDATE SET
			  group_id = EXCLUDED.group_id,
			  token_hash = EXCLUDED.token_hash,
			  manufacturer = EXCLUDED.manufacturer,
			  model = EXCLUDED.model,
			  sdk = EXCLUDED.sdk,
			  abis = EXCLUDED.abis,
			  watcher_version = EXCLUDED.watcher_version,
			  is_device_owner = EXCLUDED.is_device_owner,
			  profile = EXCLUDED.profile,
			  last_seen_at = now()
			RETURNING id::text
		`, groupID, hwID, devTokHash, meta.Manufacturer, meta.Model, meta.SDK, meta.ABIs, req.WatcherVersion, req.IsDeviceOwner, string(req.Profile)).Scan(&deviceID)
	} else {
		err = tx.QueryRow(r.Context(), `
			INSERT INTO devices (group_id, token_hash, manufacturer, model, sdk, abis, watcher_version, is_device_owner, profile, last_seen_at)
			VALUES ($1::uuid, $2, $3, $4, $5, $6, $7, $8, $9::jsonb, now())
			RETURNING id::text
		`, groupID, devTokHash, meta.Manufacturer, meta.Model, meta.SDK, meta.ABIs, req.WatcherVersion, req.IsDeviceOwner, string(req.Profile)).Scan(&deviceID)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "error guardando dispositivo: "+err.Error())
		return
	}

	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "error confirmando enrolamiento")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"deviceId":           deviceID,
		"deviceToken":        rawDevTok,
		"checkinIntervalSec": 300,
	})
}

// POST /api/v1/checkin
func (s *Server) handleCheckin(w http.ResponseWriter, r *http.Request) {
	deviceID := r.Context().Value(ctxDeviceID).(string)
	groupID := r.Context().Value(ctxGroupID).(string)

	var req struct {
		BatteryLevel      *int16 `json:"batteryLevel"`
		IsDeviceOwner     *bool  `json:"isDeviceOwner"`
		WatcherVersion    string `json:"watcherVersion"`
		AppsHash          string `json:"appsHash"`
		ContactsHash      string `json:"contactsHash"`
		AppliedPolicyHash string `json:"appliedPolicyHash"`
		Apps              []struct {
			Pkg         string `json:"pkg"`
			VersionCode int64  `json:"versionCode"`
			VersionName string `json:"versionName"`
		} `json:"apps"`
		Results []struct {
			CommandID string `json:"commandId"`
			Status    string `json:"status"`
			Reason    string `json:"reason"`
			Detail    string `json:"detail"`
			At        string `json:"at"`
		} `json:"results"`
		Locations []struct {
			Lat        float64  `json:"lat"`
			Lon        float64  `json:"lon"`
			Accuracy   *float32 `json:"accuracy"`
			Battery    *int16   `json:"battery"`
			RecordedAt string   `json:"at"`
		} `json:"locations"`
		NetworkSummary []struct {
			Domain      string `json:"domain"`
			BucketStart string `json:"bucketStart"`
			Hits        int    `json:"hits"`
			BlockedHits int    `json:"blockedHits"`
			BytesTx     int64  `json:"bytesTx"`
			BytesRx     int64  `json:"bytesRx"`
		} `json:"networkSummary"`
		TelemetryEvents []struct {
			EventType  string          `json:"eventType"`
			Detail     json.RawMessage `json:"detail"`
			OccurredAt string          `json:"at"`
		} `json:"telemetryEvents"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "json inválido")
		return
	}

	tx, err := s.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "error de transacción")
		return
	}
	defer tx.Rollback(r.Context())

	_, err = tx.Exec(r.Context(), `
		UPDATE devices SET
		  last_seen_at = now(),
		  battery_level = COALESCE($2, battery_level),
		  is_device_owner = COALESCE($3, is_device_owner),
		  watcher_version = COALESCE(NULLIF($4, ''), watcher_version),
		  apps_hash = COALESCE(NULLIF($5, ''), apps_hash),
		  contacts_hash = COALESCE(NULLIF($6, ''), contacts_hash),
		  applied_policy_hash = COALESCE(NULLIF($7, ''), applied_policy_hash)
		WHERE id = $1::uuid
	`, deviceID, req.BatteryLevel, req.IsDeviceOwner, req.WatcherVersion, req.AppsHash, req.ContactsHash, req.AppliedPolicyHash)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "error actualizando dispositivo")
		return
	}

	for _, app := range req.Apps {
		_, _ = tx.Exec(r.Context(), `
			INSERT INTO device_apps (device_id, package, version_code, version_name, updated_at)
			VALUES ($1::uuid, $2, $3, $4, now())
			ON CONFLICT (device_id, package) DO UPDATE SET
			  version_code = EXCLUDED.version_code,
			  version_name = EXCLUDED.version_name,
			  updated_at = now()
		`, deviceID, app.Pkg, app.VersionCode, app.VersionName)
	}

	for _, res := range req.Results {
		status := res.Status
		reason := res.Reason
		if status == "incompatible_device" {
			status = "failed"
			if reason == "" {
				reason = "incompatible_device"
			}
		}
		if status != "ok" && status != "failed" {
			continue
		}
		resJSON, _ := json.Marshal(map[string]string{
			"reason": reason,
			"detail": res.Detail,
			"at":     res.At,
		})
		_, _ = tx.Exec(r.Context(), `
			UPDATE commands
			SET status = $1, finished_at = now(), result = $2::jsonb
			WHERE id = $3::uuid AND device_id = $4::uuid AND status IN ('pending', 'delivered')
		`, status, string(resJSON), res.CommandID, deviceID)
	}

	for _, loc := range req.Locations {
		t, err := time.Parse(time.RFC3339, loc.RecordedAt)
		if err != nil {
			t = time.Now().UTC()
		}
		_, _ = tx.Exec(r.Context(), `
			INSERT INTO device_locations_history (device_id, lat, lon, accuracy, battery, recorded_at)
			VALUES ($1::uuid, $2, $3, $4, $5, $6)
		`, deviceID, loc.Lat, loc.Lon, loc.Accuracy, loc.Battery, t)

		_, _ = tx.Exec(r.Context(), `
			INSERT INTO device_locations_latest (device_id, lat, lon, accuracy, battery, recorded_at, received_at)
			VALUES ($1::uuid, $2, $3, $4, $5, $6, now())
			ON CONFLICT (device_id) DO UPDATE SET
			  lat = EXCLUDED.lat, lon = EXCLUDED.lon, accuracy = EXCLUDED.accuracy,
			  battery = EXCLUDED.battery, recorded_at = EXCLUDED.recorded_at, received_at = now()
			WHERE device_locations_latest.recorded_at <= EXCLUDED.recorded_at
		`, deviceID, loc.Lat, loc.Lon, loc.Accuracy, loc.Battery, t)
	}

	for _, net := range req.NetworkSummary {
		bStart, err := time.Parse(time.RFC3339, net.BucketStart)
		if err != nil {
			continue
		}
		_, _ = tx.Exec(r.Context(), `
			INSERT INTO device_domain_usage (device_id, bucket_start, domain, hits, blocked_hits, bytes_tx, bytes_rx)
			VALUES ($1::uuid, $2, $3, $4, $5, $6, $7)
			ON CONFLICT (device_id, bucket_start, domain) DO UPDATE SET
			  hits = EXCLUDED.hits,
			  blocked_hits = EXCLUDED.blocked_hits,
			  bytes_tx = EXCLUDED.bytes_tx,
			  bytes_rx = EXCLUDED.bytes_rx
		`, deviceID, bStart, net.Domain, net.Hits, net.BlockedHits, net.BytesTx, net.BytesRx)
	}

	for _, ev := range req.TelemetryEvents {
		if ev.EventType == "" {
			continue
		}
		t, err := time.Parse(time.RFC3339, ev.OccurredAt)
		if err != nil {
			t = time.Now().UTC()
		}
		det := ev.Detail
		if len(det) == 0 {
			det = json.RawMessage(`{}`)
		}
		_, _ = tx.Exec(r.Context(), `
			INSERT INTO device_telemetry_events (device_id, event_type, detail, occurred_at)
			VALUES ($1::uuid, $2, $3::jsonb, $4)
		`, deviceID, ev.EventType, string(det), t)
	}

	_, _ = tx.Exec(r.Context(), `
		UPDATE commands SET status = 'expired'
		WHERE device_id = $1::uuid AND status IN ('pending', 'delivered')
		  AND expires_at IS NOT NULL AND expires_at <= now()
	`, deviceID)

	rows, err := tx.Query(r.Context(), `
		UPDATE commands SET status = 'delivered', attempts = attempts + 1, delivered_at = COALESCE(delivered_at, now())
		WHERE id IN (
			SELECT id FROM commands
			WHERE device_id = $1::uuid
			  AND status IN ('pending', 'delivered')
			  AND (not_before IS NULL OR not_before <= now())
			  AND (expires_at IS NULL OR expires_at > now())
			ORDER BY created_at ASC
			LIMIT 20
		)
		RETURNING id::text, type, payload, not_before
	`, deviceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "error leyendo órdenes")
		return
	}
	defer rows.Close()

	type cmdOut struct {
		ID        string          `json:"id"`
		Type      string          `json:"type"`
		NotBefore *time.Time      `json:"notBefore,omitempty"`
		Payload   json.RawMessage `json:"payload"`
	}
	cmds := []cmdOut{}
	for rows.Next() {
		var c cmdOut
		if err := rows.Scan(&c.ID, &c.Type, &c.Payload, &c.NotBefore); err == nil {
			cmds = append(cmds, c)
		}
	}

	var policy json.RawMessage
	var policyHash string
	var syncContacts bool
	_ = tx.QueryRow(r.Context(), `
		SELECT policy, policy_hash, sync_contacts FROM groups WHERE id = $1::uuid
	`, groupID).Scan(&policy, &policyHash, &syncContacts)

	var latestContactsHash string
	_ = tx.QueryRow(r.Context(), `
		SELECT contacts_hash FROM contacts_sync_meta ORDER BY id DESC LIMIT 1
	`).Scan(&latestContactsHash)

	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "error confirmando checkin")
		return
	}

	resp := map[string]any{
		"serverTime":         time.Now().UTC().Format(time.RFC3339),
		"nextCheckinSec":     300,
		"policyHash":         policyHash,
		"contactsSyncNeeded": syncContacts && latestContactsHash != "" && req.ContactsHash != latestContactsHash,
		"commands":           cmds,
	}
	if req.AppliedPolicyHash == "" || req.AppliedPolicyHash != policyHash {
		resp["policy"] = policy
	}
	writeJSON(w, http.StatusOK, resp)
}

// POST /api/v1/admin/enrollment-tokens
func (s *Server) handleCreateEnrollmentToken(w http.ResponseWriter, r *http.Request) {
	adm := r.Context().Value(ctxAdmin).(AdminContext)
	var req struct {
		GroupName  string `json:"groupName"`
		Label      string `json:"label"`
		MaxUses    int    `json:"maxUses"`
		ExpiresMin int    `json:"expiresMin"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if req.GroupName == "" {
		req.GroupName = "Piloto"
	}
	if req.MaxUses <= 0 {
		req.MaxUses = 1
	}
	if req.ExpiresMin <= 0 {
		req.ExpiresMin = 60
	}

	var groupID string
	if err := s.db.QueryRow(r.Context(), "SELECT id::text FROM groups WHERE name = $1", req.GroupName).Scan(&groupID); err != nil {
		writeError(w, http.StatusNotFound, "grupo no encontrado")
		return
	}
	if !adm.HasPermission("enrollment.create", groupID) {
		writeError(w, http.StatusForbidden, "sin permiso enrollment.create sobre este grupo")
		return
	}

	raw, hash, err := generateToken()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "error generando token")
		return
	}
	exp := time.Now().UTC().Add(time.Duration(req.ExpiresMin) * time.Minute)
	_, err = s.db.Exec(r.Context(), `
		INSERT INTO enrollment_tokens (token_hash, group_id, label, max_uses, expires_at, created_by)
		VALUES ($1, $2::uuid, NULLIF($3, ''), $4, $5, $6::uuid)
	`, hash, groupID, req.Label, req.MaxUses, exp, adm.UserID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "error guardando token")
		return
	}

	s.logAudit(r.Context(), adm, "create_enrollment_token", req.GroupName, map[string]any{"maxUses": req.MaxUses, "label": req.Label})
	writeJSON(w, http.StatusCreated, map[string]any{
		"enrollmentToken": raw,
		"groupName":       req.GroupName,
		"label":           req.Label,
		"maxUses":         req.MaxUses,
		"expiresAt":       exp.Format(time.RFC3339),
	})
}

// GET /api/v1/admin/devices
func (s *Server) handleListDevices(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.Query(r.Context(), `
		SELECT d.id::text, d.group_id::text, g.name, d.display_name, d.manufacturer, d.model, d.sdk,
		       d.is_device_owner, d.mode, d.battery_level, d.watcher_version, d.last_seen_at
		FROM devices d
		JOIN groups g ON g.id = d.group_id
		ORDER BY d.last_seen_at DESC NULLS LAST
	`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "error listando dispositivos")
		return
	}
	defer rows.Close()

	type devItem struct {
		ID             string     `json:"id"`
		GroupID        string     `json:"groupId"`
		Group          string     `json:"group"`
		DisplayName    *string    `json:"displayName"`
		Manufacturer   *string    `json:"manufacturer"`
		Model          *string    `json:"model"`
		SDK            *int       `json:"sdk"`
		IsDeviceOwner  bool       `json:"isDeviceOwner"`
		Mode           string     `json:"mode"`
		Battery        *int16     `json:"batteryLevel"`
		WatcherVersion *string    `json:"watcherVersion"`
		LastSeenAt     *time.Time `json:"lastSeenAt"`
	}
	list := []devItem{}
	for rows.Next() {
		var it devItem
		if rows.Scan(&it.ID, &it.GroupID, &it.Group, &it.DisplayName, &it.Manufacturer, &it.Model, &it.SDK, &it.IsDeviceOwner, &it.Mode, &it.Battery, &it.WatcherVersion, &it.LastSeenAt) == nil {
			list = append(list, it)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"devices": list})
}

// GET /api/v1/admin/devices/{id}
func (s *Server) handleGetDevice(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var groupID, groupName, mode string
	var displayName, manufacturer, model, watcherVer *string
	var sdk *int
	var battery *int16
	var isDO bool
	var lastSeen, enrolledAt *time.Time
	var profile json.RawMessage
	err := s.db.QueryRow(r.Context(), `
		SELECT d.group_id::text, g.name, d.display_name, d.manufacturer, d.model, d.sdk, d.watcher_version,
		       d.is_device_owner, d.mode, d.battery_level, d.last_seen_at, d.enrolled_at, d.profile
		FROM devices d
		JOIN groups g ON g.id = d.group_id
		WHERE d.id = $1::uuid
	`, id).Scan(&groupID, &groupName, &displayName, &manufacturer, &model, &sdk, &watcherVer, &isDO, &mode, &battery, &lastSeen, &enrolledAt, &profile)
	if err != nil {
		writeError(w, http.StatusNotFound, "dispositivo no encontrado")
		return
	}

	type appItem struct {
		Pkg         string    `json:"pkg"`
		VersionCode int64     `json:"versionCode"`
		VersionName *string   `json:"versionName"`
		UpdatedAt   time.Time `json:"updatedAt"`
	}
	apps := []appItem{}
	if rows, err := s.db.Query(r.Context(), `
		SELECT package, version_code, version_name, updated_at
		FROM device_apps WHERE device_id = $1::uuid ORDER BY package ASC
	`, id); err == nil {
		defer rows.Close()
		for rows.Next() {
			var a appItem
			if rows.Scan(&a.Pkg, &a.VersionCode, &a.VersionName, &a.UpdatedAt) == nil {
				apps = append(apps, a)
			}
		}
	}

	type cmdItem struct {
		ID         string          `json:"id"`
		Type       string          `json:"type"`
		Payload    json.RawMessage `json:"payload"`
		Status     string          `json:"status"`
		Attempts   int             `json:"attempts"`
		CreatedAt  time.Time       `json:"createdAt"`
		FinishedAt *time.Time      `json:"finishedAt"`
		Result     json.RawMessage `json:"result"`
	}
	cmds := []cmdItem{}
	if rows, err := s.db.Query(r.Context(), `
		SELECT id::text, type, payload, status, attempts, created_at, finished_at, COALESCE(result, '{}'::jsonb)
		FROM commands WHERE device_id = $1::uuid ORDER BY created_at DESC LIMIT 30
	`, id); err == nil {
		defer rows.Close()
		for rows.Next() {
			var c cmdItem
			if rows.Scan(&c.ID, &c.Type, &c.Payload, &c.Status, &c.Attempts, &c.CreatedAt, &c.FinishedAt, &c.Result) == nil {
				cmds = append(cmds, c)
			}
		}
	}

	type locOut struct {
		Lat        float64   `json:"lat"`
		Lon        float64   `json:"lon"`
		Accuracy   *float32  `json:"accuracy"`
		RecordedAt time.Time `json:"recordedAt"`
	}
	var loc locOut
	var locPtr *locOut
	if s.db.QueryRow(r.Context(), `
		SELECT lat, lon, accuracy, recorded_at FROM device_locations_latest WHERE device_id = $1::uuid
	`, id).Scan(&loc.Lat, &loc.Lon, &loc.Accuracy, &loc.RecordedAt) == nil {
		locPtr = &loc
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"id": id, "groupId": groupID, "group": groupName, "displayName": displayName,
		"manufacturer": manufacturer, "model": model, "sdk": sdk,
		"watcherVersion": watcherVer, "isDeviceOwner": isDO, "mode": mode,
		"batteryLevel": battery, "lastSeenAt": lastSeen, "enrolledAt": enrolledAt,
		"profile": profile, "apps": apps, "commands": cmds, "location": locPtr,
	})
}

// POST /api/v1/admin/commands
func (s *Server) handleCreateCommand(w http.ResponseWriter, r *http.Request) {
	adm := r.Context().Value(ctxAdmin).(AdminContext)
	var req struct {
		DeviceID string          `json:"deviceId"`
		Type     string          `json:"type"`
		Payload  json.RawMessage `json:"payload"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.DeviceID == "" || req.Type == "" {
		writeError(w, http.StatusBadRequest, "deviceId y type requeridos")
		return
	}
	if len(req.Payload) == 0 {
		req.Payload = json.RawMessage(`{}`)
	}

	var groupID string
	if err := s.db.QueryRow(r.Context(), `SELECT group_id::text FROM devices WHERE id = $1::uuid`, req.DeviceID).Scan(&groupID); err != nil {
		writeError(w, http.StatusNotFound, "dispositivo no encontrado")
		return
	}

	reqPerm := "devices.command"
	switch req.Type {
	case "lock", "lock_screen":
		reqPerm = "devices.lock"
	case "wipe", "wipe_data":
		reqPerm = "devices.wipe"
	case "release_owner", "release_device_owner":
		reqPerm = "devices.release_owner"
	}

	if !adm.HasPermission(reqPerm, groupID) {
		writeError(w, http.StatusForbidden, "permiso insuficiente: "+reqPerm)
		return
	}
	if !s.checkDangerousReauth(r.Context(), adm, reqPerm) {
		writeJSON(w, http.StatusForbidden, map[string]string{
			"error": "esta acción requiere reautenticación reciente",
			"code":  "reauth_required",
		})
		return
	}

	var cmdID string
	err := s.db.QueryRow(r.Context(), `
		INSERT INTO commands (device_id, created_by, type, payload, expires_at)
		VALUES ($1::uuid, $2::uuid, $3, $4::jsonb, now() + interval '24 hours')
		RETURNING id::text
	`, req.DeviceID, adm.UserID, req.Type, string(req.Payload)).Scan(&cmdID)
	if err != nil {
		writeError(w, http.StatusBadRequest, "error creando orden: "+err.Error())
		return
	}

	s.logAudit(r.Context(), adm, "create_command", req.DeviceID, map[string]any{"commandId": cmdID, "type": req.Type})
	writeJSON(w, http.StatusCreated, map[string]string{"commandId": cmdID, "status": "pending"})
}

// GET /api/v1/admin/users
func (s *Server) handleListAdminUsers(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.Query(r.Context(), `
		SELECT id::text, username, display_name, email, auth_provider, is_super_admin, is_active, last_login_at, created_at
		FROM admin_users ORDER BY created_at ASC
	`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "error listando usuarios")
		return
	}
	defer rows.Close()

	type usrItem struct {
		ID           string     `json:"id"`
		Username     string     `json:"username"`
		DisplayName  string     `json:"displayName"`
		Email        *string    `json:"email"`
		AuthProvider string     `json:"authProvider"`
		IsSuperAdmin bool       `json:"isSuperAdmin"`
		IsActive     bool       `json:"isActive"`
		LastLoginAt  *time.Time `json:"lastLoginAt"`
		CreatedAt    time.Time  `json:"createdAt"`
	}
	list := []usrItem{}
	for rows.Next() {
		var u usrItem
		if rows.Scan(&u.ID, &u.Username, &u.DisplayName, &u.Email, &u.AuthProvider, &u.IsSuperAdmin, &u.IsActive, &u.LastLoginAt, &u.CreatedAt) == nil {
			list = append(list, u)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": list})
}

// POST /api/v1/admin/users
func (s *Server) handleCreateAdminUser(w http.ResponseWriter, r *http.Request) {
	adm := r.Context().Value(ctxAdmin).(AdminContext)
	var req struct {
		Username     string `json:"username"`
		DisplayName  string `json:"displayName"`
		Email        string `json:"email"`
		Password     string `json:"password"`
		IsSuperAdmin bool   `json:"isSuperAdmin"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Username == "" || req.Password == "" {
		writeError(w, http.StatusBadRequest, "datos inválidos")
		return
	}
	if req.IsSuperAdmin && !adm.IsSuperAdmin {
		writeError(w, http.StatusForbidden, "solo un super_admin puede crear otro super_admin")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "error generando hash")
		return
	}
	var id string
	err = s.db.QueryRow(r.Context(), `
		INSERT INTO admin_users (username, display_name, email, auth_provider, password_hash, is_super_admin, created_by)
		VALUES ($1, $2, NULLIF($3, ''), 'local', $4, $5, $6::uuid)
		RETURNING id::text
	`, req.Username, req.DisplayName, req.Email, string(hash), req.IsSuperAdmin, adm.UserID).Scan(&id)
	if err != nil {
		writeError(w, http.StatusBadRequest, "error creando usuario: "+err.Error())
		return
	}
	s.logAudit(r.Context(), adm, "create_admin_user", req.Username, map[string]any{"isSuperAdmin": req.IsSuperAdmin})
	writeJSON(w, http.StatusCreated, map[string]any{"id": id, "username": req.Username, "isSuperAdmin": req.IsSuperAdmin})
}

// GET /api/v1/admin/audit
func (s *Server) handleListAudit(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.Query(r.Context(), `
		SELECT id, at, actor_type, actor_username, actor_role, action, target, ip_address, COALESCE(detail, '{}'::jsonb)
		FROM audit_log ORDER BY id DESC LIMIT 100
	`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "error leyendo bitácora")
		return
	}
	defer rows.Close()

	type auditItem struct {
		ID            int64           `json:"id"`
		At            time.Time       `json:"at"`
		ActorType     string          `json:"actorType"`
		ActorUsername string          `json:"actorUsername"`
		ActorRole     *string         `json:"actorRole"`
		Action        string          `json:"action"`
		Target        *string         `json:"target"`
		IPAddress     *string         `json:"ipAddress"`
		Detail        json.RawMessage `json:"detail"`
	}
	list := []auditItem{}
	for rows.Next() {
		var it auditItem
		if rows.Scan(&it.ID, &it.At, &it.ActorType, &it.ActorUsername, &it.ActorRole, &it.Action, &it.Target, &it.IPAddress, &it.Detail) == nil {
			list = append(list, it)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"audit": list})
}