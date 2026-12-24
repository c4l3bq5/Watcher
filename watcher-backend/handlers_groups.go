package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

func computePolicyHash(policy map[string]any) (canonicalJSON string, hashHex string, err error) {
	b, err := json.Marshal(policy)
	if err != nil {
		return "", "", err
	}
	sum := sha256.Sum256(b)
	return string(b), hex.EncodeToString(sum[:]), nil
}

func kasperskyPolicyWarnings(policy map[string]any) []string {
	var warnings []string
	if v, ok := policy["vpn_filter_enabled"].(bool); ok && v {
		warnings = append(warnings,
			"CONFLICTO VPN ÚNICA: vpn_filter_enabled=true activa el VpnService Always-On de WatcherMDM. Desactiva el módulo Web Protection / VPN de Kaspersky Endpoint Security en este grupo.")
	}
	if v, ok := policy["kaspersky_coexistence_mode"].(bool); ok && v {
		warnings = append(warnings,
			"Convivencia Kaspersky activa: evita duplicar políticas de contraseña/bloqueo de apps y usa build release firmado de WatcherMDM como único Device Owner.")
	}
	return warnings
}

// GET /api/v1/admin/groups
func (s *Server) handleListGroups(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.Query(r.Context(), `
		SELECT id::text, name, description, policy, policy_hash, policy_version, maintenance_window, sync_contacts, created_at
		FROM groups ORDER BY name ASC
	`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "error listando grupos")
		return
	}
	defer rows.Close()

	type grpItem struct {
		ID                string          `json:"id"`
		Name              string          `json:"name"`
		Description       *string         `json:"description"`
		Policy            json.RawMessage `json:"policy"`
		PolicyHash        string          `json:"policyHash"`
		PolicyVersion     int             `json:"policyVersion"`
		MaintenanceWindow json.RawMessage `json:"maintenanceWindow"`
		SyncContacts      bool            `json:"syncContacts"`
		CreatedAt         time.Time       `json:"createdAt"`
	}
	list := []grpItem{}
	for rows.Next() {
		var g grpItem
		if rows.Scan(&g.ID, &g.Name, &g.Description, &g.Policy, &g.PolicyHash, &g.PolicyVersion, &g.MaintenanceWindow, &g.SyncContacts, &g.CreatedAt) == nil {
			list = append(list, g)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"groups": list})
}

// POST /api/v1/admin/groups
func (s *Server) handleCreateGroup(w http.ResponseWriter, r *http.Request) {
	adm := r.Context().Value(ctxAdmin).(AdminContext)
	var req struct {
		Name              string          `json:"name"`
		Description       string          `json:"description"`
		Policy            map[string]any  `json:"policy"`
		MaintenanceWindow json.RawMessage `json:"maintenanceWindow"`
		SyncContacts      *bool           `json:"syncContacts"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Name) == "" {
		writeError(w, http.StatusBadRequest, "name requerido")
		return
	}
	if req.Policy == nil {
		req.Policy = map[string]any{
			"hide_play_store":            false,
			"disable_camera":             false,
			"checkin_interval_sec":       300,
			"blocked_domains":            []string{},
			"vpn_filter_enabled":         false,
			"kaspersky_coexistence_mode": true,
		}
	}
	if len(req.MaintenanceWindow) == 0 {
		req.MaintenanceWindow = json.RawMessage(`{}`)
	}
	syncContacts := true
	if req.SyncContacts != nil {
		syncContacts = *req.SyncContacts
	}

	canonical, pHash, err := computePolicyHash(req.Policy)
	if err != nil {
		writeError(w, http.StatusBadRequest, "política inválida")
		return
	}

	tx, err := s.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "error de transacción")
		return
	}
	defer tx.Rollback(r.Context())

	var id string
	err = tx.QueryRow(r.Context(), `
		INSERT INTO groups (name, description, policy, policy_hash, policy_version, maintenance_window, sync_contacts, created_by, updated_by)
		VALUES ($1, NULLIF($2, ''), $3::jsonb, $4, 1, $5::jsonb, $6, $7::uuid, $7::uuid)
		RETURNING id::text
	`, strings.TrimSpace(req.Name), req.Description, canonical, pHash, string(req.MaintenanceWindow), syncContacts, adm.UserID).Scan(&id)
	if err != nil {
		writeError(w, http.StatusBadRequest, "error creando grupo: "+err.Error())
		return
	}

	_, err = tx.Exec(r.Context(), `
		INSERT INTO policy_versions (group_id, version, policy, policy_hash, is_last_known_good, created_by)
		VALUES ($1::uuid, 1, $2::jsonb, $3, true, $4::uuid)
	`, id, canonical, pHash, adm.UserID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "error creando versión inicial de política")
		return
	}

	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "error confirmando grupo")
		return
	}

	s.logAudit(r.Context(), adm, "create_group", req.Name, map[string]any{"groupId": id, "policyHash": pHash})
	writeJSON(w, http.StatusCreated, map[string]any{
		"id":            id,
		"name":          strings.TrimSpace(req.Name),
		"policyVersion": 1,
		"policyHash":    pHash,
		"policy":        req.Policy,
		"warnings":      kasperskyPolicyWarnings(req.Policy),
	})
}

// PUT /api/v1/admin/groups/{id}/policy
func (s *Server) handleUpdateGroupPolicy(w http.ResponseWriter, r *http.Request) {
	adm := r.Context().Value(ctxAdmin).(AdminContext)
	groupID := r.PathValue("id")
	if !adm.HasPermission("policies.write", groupID) {
		writeError(w, http.StatusForbidden, "sin permiso policies.write sobre este grupo")
		return
	}

	var req struct {
		Policy          map[string]any `json:"policy"`
		IsLastKnownGood bool           `json:"isLastKnownGood"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Policy == nil {
		writeError(w, http.StatusBadRequest, "policy requerido")
		return
	}

	canonical, pHash, err := computePolicyHash(req.Policy)
	if err != nil {
		writeError(w, http.StatusBadRequest, "política inválida")
		return
	}

	tx, err := s.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "error de transacción")
		return
	}
	defer tx.Rollback(r.Context())

	var groupName string
	var newVersion int
	err = tx.QueryRow(r.Context(), `
		UPDATE groups
		SET policy = $1::jsonb,
		    policy_hash = $2,
		    policy_version = policy_version + 1,
		    updated_by = $3::uuid,
		    updated_at = now()
		WHERE id = $4::uuid
		RETURNING name, policy_version
	`, canonical, pHash, adm.UserID, groupID).Scan(&groupName, &newVersion)
	if err != nil {
		writeError(w, http.StatusNotFound, "grupo no encontrado")
		return
	}

	if req.IsLastKnownGood {
		_, _ = tx.Exec(r.Context(), `UPDATE policy_versions SET is_last_known_good = false WHERE group_id = $1::uuid`, groupID)
	}

	_, err = tx.Exec(r.Context(), `
		INSERT INTO policy_versions (group_id, version, policy, policy_hash, is_last_known_good, created_by)
		VALUES ($1::uuid, $2, $3::jsonb, $4, $5, $6::uuid)
	`, groupID, newVersion, canonical, pHash, req.IsLastKnownGood, adm.UserID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "error guardando historial de política")
		return
	}

	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "error confirmando política")
		return
	}

	s.logAudit(r.Context(), adm, "update_group_policy", groupName, map[string]any{
		"groupId": groupID, "version": newVersion, "policyHash": pHash,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"id":            groupID,
		"name":          groupName,
		"policyVersion": newVersion,
		"policyHash":    pHash,
		"policy":        req.Policy,
		"warnings":      kasperskyPolicyWarnings(req.Policy),
	})
}

// GET /api/v1/admin/groups/{id}/policy/versions
func (s *Server) handleListPolicyVersions(w http.ResponseWriter, r *http.Request) {
	groupID := r.PathValue("id")
	rows, err := s.db.Query(r.Context(), `
		SELECT id::text, version, policy, policy_hash, is_last_known_good, created_at
		FROM policy_versions
		WHERE group_id = $1::uuid
		ORDER BY version DESC LIMIT 30
	`, groupID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "error listando versiones")
		return
	}
	defer rows.Close()

	type verItem struct {
		ID              string          `json:"id"`
		Version         int             `json:"version"`
		Policy          json.RawMessage `json:"policy"`
		PolicyHash      string          `json:"policyHash"`
		IsLastKnownGood bool            `json:"isLastKnownGood"`
		CreatedAt       time.Time       `json:"createdAt"`
	}
	list := []verItem{}
	for rows.Next() {
		var v verItem
		if rows.Scan(&v.ID, &v.Version, &v.Policy, &v.PolicyHash, &v.IsLastKnownGood, &v.CreatedAt) == nil {
			list = append(list, v)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"versions": list})
}

// POST /api/v1/admin/groups/{id}/policy/rollback
func (s *Server) handleRollbackGroupPolicy(w http.ResponseWriter, r *http.Request) {
	adm := r.Context().Value(ctxAdmin).(AdminContext)
	groupID := r.PathValue("id")
	if !adm.HasPermission("policies.rollback", groupID) {
		writeError(w, http.StatusForbidden, "sin permiso policies.rollback sobre este grupo")
		return
	}

	var req struct {
		TargetVersion int `json:"targetVersion"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.TargetVersion <= 0 {
		writeError(w, http.StatusBadRequest, "targetVersion requerido")
		return
	}

	tx, err := s.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "error de transacción")
		return
	}
	defer tx.Rollback(r.Context())

	var policy json.RawMessage
	var pHash string
	err = tx.QueryRow(r.Context(), `
		SELECT policy, policy_hash FROM policy_versions
		WHERE group_id = $1::uuid AND version = $2
	`, groupID, req.TargetVersion).Scan(&policy, &pHash)
	if err != nil {
		writeError(w, http.StatusNotFound, "versión de política no encontrada")
		return
	}

	var groupName string
	var newVersion int
	err = tx.QueryRow(r.Context(), `
		UPDATE groups
		SET policy = $1::jsonb, policy_hash = $2, policy_version = policy_version + 1, updated_by = $3::uuid, updated_at = now()
		WHERE id = $4::uuid
		RETURNING name, policy_version
	`, string(policy), pHash, adm.UserID, groupID).Scan(&groupName, &newVersion)
	if err != nil {
		writeError(w, http.StatusNotFound, "grupo no encontrado")
		return
	}

	_, _ = tx.Exec(r.Context(), `
		INSERT INTO policy_versions (group_id, version, policy, policy_hash, is_last_known_good, created_by)
		VALUES ($1::uuid, $2, $3::jsonb, $4, false, $5::uuid)
	`, groupID, newVersion, string(policy), pHash, adm.UserID)

	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "error confirmando rollback")
		return
	}

	s.logAudit(r.Context(), adm, "rollback_group_policy", groupName, map[string]any{
		"groupId": groupID, "fromVersion": req.TargetVersion, "newVersion": newVersion,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"id":            groupID,
		"name":          groupName,
		"policyVersion": newVersion,
		"policyHash":    pHash,
		"policy":        policy,
	})
}