package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

type ctxKey string

const (
	ctxDeviceID ctxKey = "device_id"
	ctxGroupID  ctxKey = "group_id"
	ctxAdmin    ctxKey = "admin_user"
)

type AdminContext struct {
	UserID       string
	Username     string
	DisplayName  string
	IsSuperAdmin bool
	ReauthAt     *time.Time
	IPAddress    string
	// permissionCode -> []groupID ("" significa acceso global a todos los grupos)
	Permissions map[string][]string
}

func (a AdminContext) HasPermission(perm, groupID string) bool {
	if a.IsSuperAdmin {
		return true
	}
	scopes, ok := a.Permissions[perm]
	if !ok || len(scopes) == 0 {
		return false
	}
	if groupID == "" {
		return true
	}
	return slices.Contains(scopes, "") || slices.Contains(scopes, groupID)
}

func (a AdminContext) RoleLabel() string {
	if a.IsSuperAdmin {
		return "super_admin"
	}
	return "rbac"
}

type AuthProvider interface {
	Authenticate(ctx context.Context, username, password string) (AdminContext, error)
}

type LocalAuthProvider struct {
	db *pgxpool.Pool
}

func (p *LocalAuthProvider) Authenticate(ctx context.Context, username, password string) (AdminContext, error) {
	var adm AdminContext
	var provider string
	var passHash *string
	var active bool

	err := p.db.QueryRow(ctx, `
		SELECT id::text, username, display_name, is_super_admin, auth_provider, password_hash, is_active
		FROM admin_users
		WHERE lower(username) = lower($1)
	`, username).Scan(&adm.UserID, &adm.Username, &adm.DisplayName, &adm.IsSuperAdmin, &provider, &passHash, &active)
	if err != nil || !active {
		return AdminContext{}, errors.New("credenciales inválidas")
	}
	if provider != "local" {
		return AdminContext{}, errors.New("usuario configurado para Active Directory (aún no conectado)")
	}
	if passHash == nil || bcrypt.CompareHashAndPassword([]byte(*passHash), []byte(password)) != nil {
		return AdminContext{}, errors.New("credenciales inválidas")
	}
	return adm, nil
}

// ADAuthProvider queda listo para bind LDAPS + ad_role_mappings.
type ADAuthProvider struct {
	db *pgxpool.Pool
}

func (p *ADAuthProvider) Authenticate(ctx context.Context, username, password string) (AdminContext, error) {
	return AdminContext{}, errors.New("proveedor Active Directory (LDAPS) aún no configurado")
}

func generateToken() (raw string, hash []byte, err error) {
	buf := make([]byte, 32)
	if _, err = rand.Read(buf); err != nil {
		return "", nil, err
	}
	raw = base64.RawURLEncoding.EncodeToString(buf)
	sum := sha256.Sum256([]byte(raw))
	return raw, sum[:], nil
}

func hashToken(raw string) []byte {
	sum := sha256.Sum256([]byte(raw))
	return sum[:]
}

func extractBearer(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if len(h) > 7 && strings.EqualFold(h[:7], "Bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return ""
}

func (s *Server) withDeviceAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		raw := extractBearer(r)
		if raw == "" {
			writeError(w, http.StatusUnauthorized, "falta Bearer token del dispositivo")
			return
		}
		var deviceID, groupID string
		err := s.db.QueryRow(r.Context(), `
			SELECT id::text, group_id::text
			FROM devices
			WHERE token_hash = $1
		`, hashToken(raw)).Scan(&deviceID, &groupID)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "token de dispositivo inválido")
			return
		}
		ctx := context.WithValue(r.Context(), ctxDeviceID, deviceID)
		ctx = context.WithValue(ctx, ctxGroupID, groupID)
		next(w, r.WithContext(ctx))
	}
}

func (s *Server) loadUserPermissions(ctx context.Context, userID string) (map[string][]string, error) {
	perms := map[string][]string{}
	rows, err := s.db.Query(ctx, `
		SELECT rp.permission, COALESCE(ur.group_id::text, '')
		FROM user_roles ur
		JOIN role_permissions rp ON rp.role_id = ur.role_id
		WHERE ur.user_id = $1::uuid
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var code, grp string
		if rows.Scan(&code, &grp) == nil {
			if !slices.Contains(perms[code], grp) {
				perms[code] = append(perms[code], grp)
			}
		}
	}
	return perms, nil
}

func (s *Server) checkDangerousReauth(ctx context.Context, adm AdminContext, perm string) bool {
	if perm == "" {
		return true
	}
	var dangerous bool
	if err := s.db.QueryRow(ctx, `SELECT dangerous FROM permissions WHERE code = $1`, perm).Scan(&dangerous); err != nil || !dangerous {
		return true
	}
	return adm.ReauthAt != nil && time.Since(*adm.ReauthAt) <= 15*time.Minute
}

func (s *Server) withPermission(next http.HandlerFunc, requiredPerm string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		raw := extractBearer(r)
		if raw == "" {
			writeError(w, http.StatusUnauthorized, "falta Bearer token de sesión")
			return
		}
		var adm AdminContext
		err := s.db.QueryRow(r.Context(), `
			SELECT u.id::text, u.username, u.display_name, u.is_super_admin, s.reauth_at
			FROM admin_sessions s
			JOIN admin_users u ON u.id = s.user_id
			WHERE s.token_hash = $1
			  AND s.revoked_at IS NULL
			  AND s.expires_at > now()
			  AND u.is_active = true
		`, hashToken(raw)).Scan(&adm.UserID, &adm.Username, &adm.DisplayName, &adm.IsSuperAdmin, &adm.ReauthAt)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "sesión inválida o expirada")
			return
		}
		adm.IPAddress = r.RemoteAddr

		if !adm.IsSuperAdmin {
			perms, err := s.loadUserPermissions(r.Context(), adm.UserID)
			if err != nil {
				writeError(w, http.StatusInternalServerError, "error cargando permisos")
				return
			}
			adm.Permissions = perms
		}

		if requiredPerm != "" {
			if !adm.HasPermission(requiredPerm, "") {
				writeError(w, http.StatusForbidden, "permiso insuficiente: "+requiredPerm)
				return
			}
			if !s.checkDangerousReauth(r.Context(), adm, requiredPerm) {
				writeJSON(w, http.StatusForbidden, map[string]string{
					"error": "esta acción requiere reautenticación reciente",
					"code":  "reauth_required",
				})
				return
			}
		}

		ctx := context.WithValue(r.Context(), ctxAdmin, adm)
		next(w, r.WithContext(ctx))
	}
}

func (s *Server) handleAdminLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "json inválido")
		return
	}

	var provider string
	_ = s.db.QueryRow(r.Context(), `SELECT auth_provider FROM admin_users WHERE lower(username) = lower($1)`, req.Username).Scan(&provider)

	auth := s.localAuth
	if provider == "ad" {
		auth = s.adAuth
	}

	adm, err := auth.Authenticate(r.Context(), req.Username, req.Password)
	if err != nil {
		writeError(w, http.StatusUnauthorized, err.Error())
		return
	}
	adm.IPAddress = r.RemoteAddr

	rawTok, tokHash, err := generateToken()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "error generando sesión")
		return
	}

	now := time.Now().UTC()
	expires := now.Add(12 * time.Hour)
	_, err = s.db.Exec(r.Context(), `
		INSERT INTO admin_sessions (token_hash, user_id, ip_address, user_agent, reauth_at, expires_at)
		VALUES ($1, $2::uuid, $3, $4, $5, $6)
	`, tokHash, adm.UserID, r.RemoteAddr, r.UserAgent(), now, expires)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "error guardando sesión")
		return
	}

	_, _ = s.db.Exec(r.Context(), "UPDATE admin_users SET last_login_at = now() WHERE id = $1::uuid", adm.UserID)

	perms := map[string][]string{}
	if !adm.IsSuperAdmin {
		perms, _ = s.loadUserPermissions(r.Context(), adm.UserID)
	}
	s.logAudit(r.Context(), adm, "admin_login", adm.Username, map[string]string{"provider": provider})

	writeJSON(w, http.StatusOK, map[string]any{
		"token":        rawTok,
		"username":     adm.Username,
		"displayName":  adm.DisplayName,
		"isSuperAdmin": adm.IsSuperAdmin,
		"permissions":  perms,
		"expiresAt":    expires.Format(time.RFC3339),
	})
}

func (s *Server) handleAdminReauth(w http.ResponseWriter, r *http.Request) {
	adm := r.Context().Value(ctxAdmin).(AdminContext)
	var req struct {
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Password == "" {
		writeError(w, http.StatusBadRequest, "password requerido")
		return
	}

	if _, err := s.localAuth.Authenticate(r.Context(), adm.Username, req.Password); err != nil {
		writeError(w, http.StatusUnauthorized, "contraseña incorrecta")
		return
	}

	raw := extractBearer(r)
	_, err := s.db.Exec(r.Context(), `
		UPDATE admin_sessions SET reauth_at = now()
		WHERE token_hash = $1 AND revoked_at IS NULL
	`, hashToken(raw))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "error actualizando reautenticación")
		return
	}
	s.logAudit(r.Context(), adm, "admin_reauth", adm.Username, nil)
	writeJSON(w, http.StatusOK, map[string]string{"status": "reauthenticated"})
}

func (s *Server) handleAdminLogout(w http.ResponseWriter, r *http.Request) {
	adm := r.Context().Value(ctxAdmin).(AdminContext)
	raw := extractBearer(r)
	_, _ = s.db.Exec(r.Context(), `
		UPDATE admin_sessions SET revoked_at = now()
		WHERE token_hash = $1 AND revoked_at IS NULL
	`, hashToken(raw))
	s.logAudit(r.Context(), adm, "admin_logout", adm.Username, nil)
	writeJSON(w, http.StatusOK, map[string]string{"status": "revoked"})
}

func (s *Server) handleAdminMe(w http.ResponseWriter, r *http.Request) {
	adm := r.Context().Value(ctxAdmin).(AdminContext)
	writeJSON(w, http.StatusOK, map[string]any{
		"userId":       adm.UserID,
		"username":     adm.Username,
		"displayName":  adm.DisplayName,
		"isSuperAdmin": adm.IsSuperAdmin,
		"permissions":  adm.Permissions,
	})
}

func (s *Server) logAudit(ctx context.Context, adm AdminContext, action, target string, detail any) {
	b, _ := json.Marshal(detail)
	_, _ = s.db.Exec(ctx, `
		INSERT INTO audit_log (actor_type, actor_user_id, actor_username, actor_role, action, target, ip_address, detail)
		VALUES ('admin', $1::uuid, $2, $3, $4, $5, $6, $7::jsonb)
	`, adm.UserID, adm.Username, adm.RoleLabel(), action, target, adm.IPAddress, string(b))
}