package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"strings"
)

type contactIn struct {
	ADObjectGUID string `json:"adObjectGuid"`
	DisplayName  string `json:"displayName"`
	PhoneMobile  string `json:"phoneMobile"`
	PhoneWork    string `json:"phoneWork"`
	Email        string `json:"email"`
	Department   string `json:"department"`
	Title        string `json:"title"`
}

// POST /api/v1/admin/contacts/import
func (s *Server) handleImportContacts(w http.ResponseWriter, r *http.Request) {
	adm := r.Context().Value(ctxAdmin).(AdminContext)
	var req struct {
		FullSync bool        `json:"fullSync"` // si true, los GUID ausentes se marcan active=false (lápida)
		Contacts []contactIn `json:"contacts"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "json inválido")
		return
	}

	// Hash determinista del directorio recibido
	sorted := make([]contactIn, len(req.Contacts))
	copy(sorted, req.Contacts)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].ADObjectGUID != sorted[j].ADObjectGUID {
			return sorted[i].ADObjectGUID < sorted[j].ADObjectGUID
		}
		return sorted[i].DisplayName < sorted[j].DisplayName
	})
	rawHashBytes, _ := json.Marshal(sorted)
	sum := sha256.Sum256(rawHashBytes)
	cHash := hex.EncodeToString(sum[:])

	tx, err := s.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "error de transacción")
		return
	}
	defer tx.Rollback(r.Context())

	var syncID int64
	err = tx.QueryRow(r.Context(), `
		INSERT INTO contacts_sync_meta (contacts_hash, total_contacts, triggered_by)
		VALUES ($1, 0, $2::uuid)
		RETURNING id
	`, cHash, adm.UserID).Scan(&syncID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "error creando lote de sincronización")
		return
	}

	seenGUIDs := make([]string, 0, len(req.Contacts))
	for _, c := range req.Contacts {
		if strings.TrimSpace(c.DisplayName) == "" {
			continue
		}
		guid := strings.TrimSpace(c.ADObjectGUID)
		if guid != "" {
			seenGUIDs = append(seenGUIDs, guid)
		}

		// Solo actualiza last_sync_id si el contacto es nuevo o cambió algún campo
		_, err = tx.Exec(r.Context(), `
			INSERT INTO corporate_contacts (ad_object_guid, display_name, phone_mobile, phone_work, email, department, title, active, last_sync_id, updated_by, updated_at)
			VALUES (NULLIF($1, ''), $2, NULLIF($3, ''), NULLIF($4, ''), NULLIF($5, ''), NULLIF($6, ''), NULLIF($7, ''), true, $8, $9::uuid, now())
			ON CONFLICT (ad_object_guid) DO UPDATE SET
			  display_name = EXCLUDED.display_name,
			  phone_mobile = EXCLUDED.phone_mobile,
			  phone_work = EXCLUDED.phone_work,
			  email = EXCLUDED.email,
			  department = EXCLUDED.department,
			  title = EXCLUDED.title,
			  active = true,
			  last_sync_id = CASE
			    WHEN corporate_contacts.display_name IS DISTINCT FROM EXCLUDED.display_name
			      OR corporate_contacts.phone_mobile IS DISTINCT FROM EXCLUDED.phone_mobile
			      OR corporate_contacts.phone_work IS DISTINCT FROM EXCLUDED.phone_work
			      OR corporate_contacts.email IS DISTINCT FROM EXCLUDED.email
			      OR corporate_contacts.department IS DISTINCT FROM EXCLUDED.department
			      OR corporate_contacts.title IS DISTINCT FROM EXCLUDED.title
			      OR corporate_contacts.active = false
			    THEN EXCLUDED.last_sync_id
			    ELSE corporate_contacts.last_sync_id
			  END,
			  updated_by = EXCLUDED.updated_by,
			  updated_at = now()
		`, guid, strings.TrimSpace(c.DisplayName), c.PhoneMobile, c.PhoneWork, c.Email, c.Department, c.Title, syncID, adm.UserID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "error importando contacto: "+err.Error())
			return
		}
	}

	if req.FullSync && len(seenGUIDs) > 0 {
		_, _ = tx.Exec(r.Context(), `
			UPDATE corporate_contacts
			SET active = false, last_sync_id = $1, updated_by = $2::uuid, updated_at = now()
			WHERE active = true
			  AND ad_object_guid IS NOT NULL
			  AND NOT (ad_object_guid = ANY($3))
		`, syncID, adm.UserID, seenGUIDs)
	}

	var totalActive int
	_ = tx.QueryRow(r.Context(), `SELECT COUNT(*) FROM corporate_contacts WHERE active = true`).Scan(&totalActive)
	_, _ = tx.Exec(r.Context(), `UPDATE contacts_sync_meta SET total_contacts = $1 WHERE id = $2`, totalActive, syncID)

	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "error confirmando importación")
		return
	}

	s.logAudit(r.Context(), adm, "import_contacts", "corporate_contacts", map[string]any{
		"syncId": syncID, "received": len(req.Contacts), "totalActive": totalActive, "fullSync": req.FullSync,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"syncId":        syncID,
		"contactsHash":  cHash,
		"totalContacts": totalActive,
	})
}

// GET /api/v1/admin/contacts
func (s *Server) handleListAdminContacts(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.Query(r.Context(), `
		SELECT id::text, ad_object_guid, display_name, phone_mobile, phone_work, email, department, title, active, last_sync_id
		FROM corporate_contacts
		WHERE active = true
		ORDER BY display_name ASC LIMIT 500
	`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "error listando contactos")
		return
	}
	defer rows.Close()

	type cOut struct {
		ID           string  `json:"id"`
		ADObjectGUID *string `json:"adObjectGuid"`
		DisplayName  string  `json:"displayName"`
		PhoneMobile  *string `json:"phoneMobile"`
		PhoneWork    *string `json:"phoneWork"`
		Email        *string `json:"email"`
		Department   *string `json:"department"`
		Title        *string `json:"title"`
		Active       bool    `json:"active"`
		LastSyncID   *int64  `json:"lastSyncId"`
	}
	list := []cOut{}
	for rows.Next() {
		var c cOut
		if rows.Scan(&c.ID, &c.ADObjectGUID, &c.DisplayName, &c.PhoneMobile, &c.PhoneWork, &c.Email, &c.Department, &c.Title, &c.Active, &c.LastSyncID) == nil {
			list = append(list, c)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"contacts": list})
}

// GET /api/v1/contacts?sinceSyncId=0 (withDeviceAuth)
func (s *Server) handleDeviceGetContacts(w http.ResponseWriter, r *http.Request) {
	deviceID := r.Context().Value(ctxDeviceID).(string)
	groupID := r.Context().Value(ctxGroupID).(string)

	var syncEnabled bool
	_ = s.db.QueryRow(r.Context(), `SELECT sync_contacts FROM groups WHERE id = $1::uuid`, groupID).Scan(&syncEnabled)
	if !syncEnabled {
		writeJSON(w, http.StatusOK, map[string]any{"syncEnabled": false, "contacts": []any{}})
		return
	}

	var latestSyncID int64
	var latestHash string
	_ = s.db.QueryRow(r.Context(), `SELECT id, contacts_hash FROM contacts_sync_meta ORDER BY id DESC LIMIT 1`).Scan(&latestSyncID, &latestHash)

	sinceID, _ := strconv.ParseInt(r.URL.Query().Get("sinceSyncId"), 10, 64)

	var query string
	var args []any
	if sinceID > 0 {
		// Delta: incluye bajas (active=false) para que el agente elimine solo de 'Directorio Empresa'
		query = `
			SELECT id::text, ad_object_guid, display_name, phone_mobile, phone_work, email, department, title, active
			FROM corporate_contacts
			WHERE last_sync_id > $1
			ORDER BY display_name ASC
		`
		args = []any{sinceID}
	} else {
		query = `
			SELECT id::text, ad_object_guid, display_name, phone_mobile, phone_work, email, department, title, active
			FROM corporate_contacts
			WHERE active = true
			ORDER BY display_name ASC
		`
	}

	rows, err := s.db.Query(r.Context(), query, args...)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "error consultando contactos")
		return
	}
	defer rows.Close()

	type cDev struct {
		ID           string  `json:"id"`
		ADObjectGUID *string `json:"adObjectGuid"`
		DisplayName  string  `json:"displayName"`
		PhoneMobile  *string `json:"phoneMobile"`
		PhoneWork    *string `json:"phoneWork"`
		Email        *string `json:"email"`
		Department   *string `json:"department"`
		Title        *string `json:"title"`
		Active       bool    `json:"active"`
	}
	list := []cDev{}
	for rows.Next() {
		var c cDev
		if rows.Scan(&c.ID, &c.ADObjectGUID, &c.DisplayName, &c.PhoneMobile, &c.PhoneWork, &c.Email, &c.Department, &c.Title, &c.Active) == nil {
			list = append(list, c)
		}
	}

	_, _ = s.db.Exec(r.Context(), `
		UPDATE devices SET contacts_hash = $1, last_contacts_sync_id = $2 WHERE id = $3::uuid
	`, latestHash, latestSyncID, deviceID)

	writeJSON(w, http.StatusOK, map[string]any{
		"syncEnabled":  true,
		"syncId":       latestSyncID,
		"contactsHash": latestHash,
		"delta":        sinceID > 0,
		"contacts":     list,
	})
}