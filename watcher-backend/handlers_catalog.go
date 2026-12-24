package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type apkFileMeta struct {
	ABI      string `json:"abi"`
	Filename string `json:"filename"`
	URL      string `json:"url"`
	SHA256   string `json:"sha256"`
	Size     int64  `json:"size"`
}

// GET /api/v1/admin/applications
func (s *Server) handleListApplications(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.Query(r.Context(), `
		SELECT id::text, package, title, source, icon_url, config, created_at
		FROM applications ORDER BY title ASC
	`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "error listando aplicaciones")
		return
	}
	defer rows.Close()

	type verOut struct {
		ID          string          `json:"id"`
		VersionCode int64           `json:"versionCode"`
		VersionName *string         `json:"versionName"`
		MinSDK      int             `json:"minSdk"`
		Source      string          `json:"source"`
		Files       json.RawMessage `json:"files"`
		CreatedAt   time.Time       `json:"createdAt"`
	}
	type appOut struct {
		ID        string          `json:"id"`
		Package   string          `json:"package"`
		Title     string          `json:"title"`
		Source    string          `json:"source"`
		IconURL   *string         `json:"iconUrl"`
		Config    json.RawMessage `json:"config"`
		CreatedAt time.Time       `json:"createdAt"`
		Versions  []verOut        `json:"versions"`
	}

	apps := []appOut{}
	idx := map[string]int{}
	for rows.Next() {
		var a appOut
		a.Versions = []verOut{}
		if rows.Scan(&a.ID, &a.Package, &a.Title, &a.Source, &a.IconURL, &a.Config, &a.CreatedAt) == nil {
			idx[a.ID] = len(apps)
			apps = append(apps, a)
		}
	}

	if vRows, err := s.db.Query(r.Context(), `
		SELECT id::text, app_id::text, version_code, version_name, min_sdk, source, files, created_at
		FROM application_versions ORDER BY version_code DESC
	`); err == nil {
		defer vRows.Close()
		for vRows.Next() {
			var appID string
			var v verOut
			if vRows.Scan(&v.ID, &appID, &v.VersionCode, &v.VersionName, &v.MinSDK, &v.Source, &v.Files, &v.CreatedAt) == nil {
				if pos, ok := idx[appID]; ok {
					apps[pos].Versions = append(apps[pos].Versions, v)
				}
			}
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{"applications": apps})
}

// POST /api/v1/admin/applications
func (s *Server) handleCreateApplication(w http.ResponseWriter, r *http.Request) {
	adm := r.Context().Value(ctxAdmin).(AdminContext)
	var req struct {
		Package string          `json:"package"`
		Title   string          `json:"title"`
		Source  string          `json:"source"` // play | pack | web_shortcut
		IconURL string          `json:"iconUrl"`
		Config  json.RawMessage `json:"config"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Package == "" || req.Title == "" {
		writeError(w, http.StatusBadRequest, "package y title requeridos")
		return
	}
	if req.Source != "play" && req.Source != "pack" && req.Source != "web_shortcut" {
		writeError(w, http.StatusBadRequest, "source debe ser play, pack o web_shortcut")
		return
	}
	if len(req.Config) == 0 {
		req.Config = json.RawMessage(`{}`)
	}

	var id string
	err := s.db.QueryRow(r.Context(), `
		INSERT INTO applications (package, title, source, icon_url, config, created_by)
		VALUES ($1, $2, $3, NULLIF($4, ''), $5::jsonb, $6::uuid)
		RETURNING id::text
	`, strings.TrimSpace(req.Package), strings.TrimSpace(req.Title), req.Source, req.IconURL, string(req.Config), adm.UserID).Scan(&id)
	if err != nil {
		writeError(w, http.StatusBadRequest, "error creando aplicación: "+err.Error())
		return
	}

	s.logAudit(r.Context(), adm, "create_application", req.Package, map[string]string{"appId": id, "source": req.Source})
	writeJSON(w, http.StatusCreated, map[string]any{
		"id": id, "package": req.Package, "title": req.Title, "source": req.Source,
	})
}

// POST /api/v1/admin/applications/{id}/versions
// Soporta JSON (para registrar versión 'play') o multipart/form-data (para subir .apk 'pack' a disco).
func (s *Server) handleCreateApplicationVersion(w http.ResponseWriter, r *http.Request) {
	adm := r.Context().Value(ctxAdmin).(AdminContext)
	appID := r.PathValue("id")

	var pkg string
	if err := s.db.QueryRow(r.Context(), `SELECT package FROM applications WHERE id = $1::uuid`, appID).Scan(&pkg); err != nil {
		writeError(w, http.StatusNotFound, "aplicación no encontrada")
		return
	}

	ct := r.Header.Get("Content-Type")
	if strings.HasPrefix(ct, "application/json") {
		var req struct {
			VersionCode int64  `json:"versionCode"`
			VersionName string `json:"versionName"`
			MinSDK      int    `json:"minSdk"`
			Source      string `json:"source"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.VersionCode <= 0 {
			writeError(w, http.StatusBadRequest, "versionCode > 0 requerido")
			return
		}
		if req.MinSDK <= 0 {
			req.MinSDK = 26
		}
		if req.Source == "" {
			req.Source = "play"
		}

		var verID string
		err := s.db.QueryRow(r.Context(), `
			INSERT INTO application_versions (app_id, version_code, version_name, min_sdk, source, files, uploaded_by)
			VALUES ($1::uuid, $2, NULLIF($3, ''), $4, $5, '[]'::jsonb, $6::uuid)
			RETURNING id::text
		`, appID, req.VersionCode, req.VersionName, req.MinSDK, req.Source, adm.UserID).Scan(&verID)
		if err != nil {
			writeError(w, http.StatusBadRequest, "error guardando versión: "+err.Error())
			return
		}
		s.logAudit(r.Context(), adm, "create_app_version", pkg, map[string]any{"versionId": verID, "source": req.Source, "minSdk": req.MinSDK})
		writeJSON(w, http.StatusCreated, map[string]any{"id": verID, "versionCode": req.VersionCode, "minSdk": req.MinSDK, "source": req.Source})
		return
	}

	// Flujo multipart/form-data para APKs 'pack' (hasta 512 MB en streaming)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "error leyendo multipart: "+err.Error())
		return
	}
	vCode, err := strconv.ParseInt(r.FormValue("versionCode"), 10, 64)
	if err != nil || vCode <= 0 {
		writeError(w, http.StatusBadRequest, "versionCode numérico > 0 requerido")
		return
	}
	vName := strings.TrimSpace(r.FormValue("versionName"))
	minSDK, _ := strconv.Atoi(r.FormValue("minSdk"))
	if minSDK <= 0 {
		minSDK = 26
	}
	abi := strings.TrimSpace(r.FormValue("abi"))
	if abi == "" {
		abi = "universal"
	}

	fileHeaders := r.MultipartForm.File["files"]
	if len(fileHeaders) == 0 {
		fileHeaders = r.MultipartForm.File["apk"]
	}
	if len(fileHeaders) == 0 {
		writeError(w, http.StatusBadRequest, "debe adjuntar al menos un archivo .apk en el campo 'files' o 'apk'")
		return
	}

	tx, err := s.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "error de transacción")
		return
	}
	defer tx.Rollback(r.Context())

	var verID string
	err = tx.QueryRow(r.Context(), `
		INSERT INTO application_versions (app_id, version_code, version_name, min_sdk, source, files, uploaded_by)
		VALUES ($1::uuid, $2, NULLIF($3, ''), $4, 'pack', '[]'::jsonb, $5::uuid)
		RETURNING id::text
	`, appID, vCode, vName, minSDK, adm.UserID).Scan(&verID)
	if err != nil {
		writeError(w, http.StatusBadRequest, "error creando versión: "+err.Error())
		return
	}

	destDir := filepath.Join(s.apkStorageDir, verID)
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		writeError(w, http.StatusInternalServerError, "no se pudo crear directorio de APKs")
		return
	}

	savedFiles := []apkFileMeta{}
	for _, fh := range fileHeaders {
		safeName := filepath.Base(fh.Filename)
		if safeName == "." || safeName == ".." || !strings.HasSuffix(strings.ToLower(safeName), ".apk") {
			writeError(w, http.StatusBadRequest, "archivo inválido (solo .apk): "+fh.Filename)
			return
		}
		src, err := fh.Open()
		if err != nil {
			writeError(w, http.StatusInternalServerError, "error leyendo archivo subido")
			return
		}

		dstPath := filepath.Join(destDir, safeName)
		dst, err := os.Create(dstPath)
		if err != nil {
			src.Close()
			writeError(w, http.StatusInternalServerError, "error creando archivo en disco")
			return
		}

		hasher := sha256.New()
		written, copyErr := io.Copy(io.MultiWriter(dst, hasher), src)
		src.Close()
		dst.Close()
		if copyErr != nil {
			_ = os.RemoveAll(destDir)
			writeError(w, http.StatusInternalServerError, "error guardando APK en disco")
			return
		}

		savedFiles = append(savedFiles, apkFileMeta{
			ABI:      abi,
			Filename: safeName,
			URL:      fmt.Sprintf("/api/v1/files/%s/%s", verID, safeName),
			SHA256:   hex.EncodeToString(hasher.Sum(nil)),
			Size:     written,
		})
	}

	filesJSON, _ := json.Marshal(savedFiles)
	if _, err := tx.Exec(r.Context(), `UPDATE application_versions SET files = $1::jsonb WHERE id = $2::uuid`, string(filesJSON), verID); err != nil {
		_ = os.RemoveAll(destDir)
		writeError(w, http.StatusInternalServerError, "error actualizando metadatos de archivos")
		return
	}

	if err := tx.Commit(r.Context()); err != nil {
		_ = os.RemoveAll(destDir)
		writeError(w, http.StatusInternalServerError, "error confirmando versión")
		return
	}

	s.logAudit(r.Context(), adm, "upload_apk_version", pkg, map[string]any{"versionId": verID, "versionCode": vCode, "minSdk": minSDK, "files": len(savedFiles)})
	writeJSON(w, http.StatusCreated, map[string]any{
		"id": verID, "versionCode": vCode, "versionName": vName, "minSdk": minSDK, "source": "pack", "files": savedFiles,
	})
}

// GET /api/v1/admin/groups/{id}/apps
func (s *Server) handleListGroupApps(w http.ResponseWriter, r *http.Request) {
	groupID := r.PathValue("id")
	rows, err := s.db.Query(r.Context(), `
		SELECT ga.app_id::text, a.package, a.title, a.source, ga.version_id::text, ga.action, ga.show_icon, ga.assigned_at
		FROM group_applications ga
		JOIN applications a ON a.id = ga.app_id
		WHERE ga.group_id = $1::uuid
		ORDER BY a.title ASC
	`, groupID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "error listando apps del grupo")
		return
	}
	defer rows.Close()

	type gaOut struct {
		AppID      string    `json:"appId"`
		Package    string    `json:"package"`
		Title      string    `json:"title"`
		Source     string    `json:"source"`
		VersionID  *string   `json:"versionId"`
		Action     string    `json:"action"`
		ShowIcon   bool      `json:"showIcon"`
		AssignedAt time.Time `json:"assignedAt"`
	}
	list := []gaOut{}
	for rows.Next() {
		var it gaOut
		if rows.Scan(&it.AppID, &it.Package, &it.Title, &it.Source, &it.VersionID, &it.Action, &it.ShowIcon, &it.AssignedAt) == nil {
			list = append(list, it)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"apps": list})
}

// PUT /api/v1/admin/groups/{id}/apps
func (s *Server) handleAssignGroupApp(w http.ResponseWriter, r *http.Request) {
	adm := r.Context().Value(ctxAdmin).(AdminContext)
	groupID := r.PathValue("id")
	if !adm.HasPermission("catalog.assign", groupID) {
		writeError(w, http.StatusForbidden, "sin permiso catalog.assign sobre este grupo")
		return
	}

	var req struct {
		AppID     string  `json:"appId"`
		VersionID *string `json:"versionId"`
		Action    string  `json:"action"` // install | optional | remove
		ShowIcon  *bool   `json:"showIcon"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.AppID == "" {
		writeError(w, http.StatusBadRequest, "appId requerido")
		return
	}
	if req.Action == "" {
		req.Action = "install"
	}
	if req.Action != "install" && req.Action != "optional" && req.Action != "remove" {
		writeError(w, http.StatusBadRequest, "action debe ser install, optional o remove")
		return
	}
	showIcon := true
	if req.ShowIcon != nil {
		showIcon = *req.ShowIcon
	}

	_, err := s.db.Exec(r.Context(), `
		INSERT INTO group_applications (group_id, app_id, version_id, action, show_icon, assigned_by)
		VALUES ($1::uuid, $2::uuid, $3::uuid, $4, $5, $6::uuid)
		ON CONFLICT (group_id, app_id) DO UPDATE SET
		  version_id = EXCLUDED.version_id,
		  action = EXCLUDED.action,
		  show_icon = EXCLUDED.show_icon,
		  assigned_by = EXCLUDED.assigned_by,
		  assigned_at = now()
	`, groupID, req.AppID, req.VersionID, req.Action, showIcon, adm.UserID)
	if err != nil {
		writeError(w, http.StatusBadRequest, "error asignando app al grupo: "+err.Error())
		return
	}

	s.logAudit(r.Context(), adm, "assign_group_app", groupID, map[string]any{"appId": req.AppID, "action": req.Action})
	writeJSON(w, http.StatusOK, map[string]string{"status": "assigned"})
}

// GET /api/v1/files/{versionId}/{filename} (withDeviceAuth)
func (s *Server) handleDownloadAPKFile(w http.ResponseWriter, r *http.Request) {
	versionID := r.PathValue("versionId")
	filename := filepath.Base(r.PathValue("filename"))
	if filename == "." || filename == ".." || strings.Contains(versionID, "/") || strings.Contains(versionID, "\\") {
		writeError(w, http.StatusBadRequest, "parámetros de archivo inválidos")
		return
	}

	var exists bool
	if err := s.db.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM application_versions WHERE id = $1::uuid)`, versionID).Scan(&exists); err != nil || !exists {
		writeError(w, http.StatusNotFound, "versión no encontrada")
		return
	}

	fullPath := filepath.Join(s.apkStorageDir, versionID, filename)
	if _, err := os.Stat(fullPath); err != nil {
		writeError(w, http.StatusNotFound, "archivo APK no encontrado en disco")
		return
	}
	w.Header().Set("Content-Type", "application/vnd.android.package-archive")
	http.ServeFile(w, r, fullPath)
}

// GET /api/v1/device/apps/resolve (withDeviceAuth)
// Resuelve las apps asignadas al grupo del dispositivo validando min_sdk y aplicando fallback automático a 'pack'.
func (s *Server) handleResolveDeviceApps(w http.ResponseWriter, r *http.Request) {
	deviceID := r.Context().Value(ctxDeviceID).(string)
	groupID := r.Context().Value(ctxGroupID).(string)

	var devSDK int
	_ = s.db.QueryRow(r.Context(), `SELECT COALESCE(sdk, 26) FROM devices WHERE id = $1::uuid`, deviceID).Scan(&devSDK)

	rows, err := s.db.Query(r.Context(), `
		SELECT a.id::text, a.package, a.title, a.source, a.config, ga.version_id::text, ga.action, ga.show_icon
		FROM group_applications ga
		JOIN applications a ON a.id = ga.app_id
		WHERE ga.group_id = $1::uuid
	`, groupID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "error resolviendo catálogo")
		return
	}
	defer rows.Close()

	type resolvedApp struct {
		Package     string          `json:"package"`
		Title       string          `json:"title"`
		Action      string          `json:"action"`
		ShowIcon    bool            `json:"showIcon"`
		Status      string          `json:"status"` // ready | incompatible_device
		Source      string          `json:"source"`
		VersionID   *string         `json:"versionId,omitempty"`
		VersionCode *int64          `json:"versionCode,omitempty"`
		MinSDK      *int            `json:"minSdk,omitempty"`
		Files       json.RawMessage `json:"files,omitempty"`
		Config      json.RawMessage `json:"config,omitempty"`
	}

	out := []resolvedApp{}
	for rows.Next() {
		var appID, pkg, title, appSource, action string
		var config json.RawMessage
		var assignedVerID *string
		var showIcon bool
		if rows.Scan(&appID, &pkg, &title, &appSource, &config, &assignedVerID, &action, &showIcon) != nil {
			continue
		}

		item := resolvedApp{Package: pkg, Title: title, Action: action, ShowIcon: showIcon, Source: appSource, Config: config, Status: "ready"}
		if appSource == "web_shortcut" || action == "remove" {
			out = append(out, item)
			continue
		}

		// 1) Si hay versión fijada y cumple min_sdk, usarla
		var vID, vSrc string
		var vCode int64
		var vMinSDK int
		var vFiles json.RawMessage
		found := false
		if assignedVerID != nil {
			if s.db.QueryRow(r.Context(), `
				SELECT id::text, version_code, min_sdk, source, files
				FROM application_versions
				WHERE id = $1::uuid AND min_sdk <= $2
			`, *assignedVerID, devSDK).Scan(&vID, &vCode, &vMinSDK, &vSrc, &vFiles) == nil {
				found = true
			}
		}

		// 2) Fallback automático: versión más reciente compatible con devSDK (priorizando pack si play no soporta este SDK)
		if !found {
			if s.db.QueryRow(r.Context(), `
				SELECT id::text, version_code, min_sdk, source, files
				FROM application_versions
				WHERE app_id = $1::uuid AND min_sdk <= $2
				ORDER BY (source = 'pack') DESC, version_code DESC
				LIMIT 1
			`, appID, devSDK).Scan(&vID, &vCode, &vMinSDK, &vSrc, &vFiles) == nil {
				found = true
			}
		}

		if found {
			item.VersionID = &vID
			item.VersionCode = &vCode
			item.MinSDK = &vMinSDK
			item.Source = vSrc
			item.Files = vFiles
		} else if appSource == "pack" || assignedVerID != nil {
			item.Status = "incompatible_device"
		}
		out = append(out, item)
	}

	writeJSON(w, http.StatusOK, map[string]any{"deviceSdk": devSDK, "apps": out})
}