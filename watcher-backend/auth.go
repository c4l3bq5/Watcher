package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

type ctxKey string

const (
	ctxDeviceID ctxKey = "device_id"
	ctxGroupID  ctxKey = "group_id"
	ctxAdmin    ctxKey = "admin_user"
)

type AdminContext struct {
	UserID   string
	Username string
	Role     string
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

func (s *Server) withAdminAuth(next http.HandlerFunc, allowedRoles ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		raw := extractBearer(r)
		if raw == "" {
			writeError(w, http.StatusUnauthorized, "falta Bearer token de sesión")
			return
		}
		var adm AdminContext
		err := s.db.QueryRow(r.Context(), `
			SELECT u.id::text, u.username, u.role
			FROM admin_sessions s
			JOIN admin_users u ON u.id = s.user_id
			WHERE s.token_hash = $1
			  AND s.revoked_at IS NULL
			  AND s.expires_at > now()
			  AND u.is_active = true
		`, hashToken(raw)).Scan(&adm.UserID, &adm.Username, &adm.Role)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "sesión inválida o expirada")
			return
		}
		if len(allowedRoles) > 0 && !slices.Contains(allowedRoles, adm.Role) {
			writeError(w, http.StatusForbidden, "no tienes permisos para esta acción")
			return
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

	var userID, role, provider string
	var passHash *string
	var active bool
	err := s.db.QueryRow(r.Context(), `
		SELECT id::text, role, auth_provider, password_hash, is_active
		FROM admin_users
		WHERE username = $1
	`, req.Username).Scan(&userID, &role, &provider, &passHash, &active)
	if err != nil || !active {
		writeError(w, http.StatusUnauthorized, "credenciales inválidas")
		return
	}
	if provider != "local" || passHash == nil {
		writeError(w, http.StatusUnauthorized, "usuario configurado para Active Directory (aún no conectado)")
		return
	}
	if err := bcrypt.CompareHashAndPassword([]byte(*passHash), []byte(req.Password)); err != nil {
		writeError(w, http.StatusUnauthorized, "credenciales inválidas")
		return
	}

	rawTok, tokHash, err := generateToken()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "error generando sesión")
		return
	}

	expires := time.Now().UTC().Add(12 * time.Hour)
	_, err = s.db.Exec(r.Context(), `
		INSERT INTO admin_sessions (token_hash, user_id, ip_address, user_agent, expires_at)
		VALUES ($1, $2::uuid, $3, $4, $5)
	`, tokHash, userID, r.RemoteAddr, r.UserAgent(), expires)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "error guardando sesión")
		return
	}

	_, _ = s.db.Exec(r.Context(), "UPDATE admin_users SET last_login_at = now() WHERE id = $1::uuid", userID)

	writeJSON(w, http.StatusOK, map[string]any{
		"token":     rawTok,
		"username":  req.Username,
		"role":      role,
		"expiresAt": expires.Format(time.RFC3339),
	})
}

func (s *Server) handleAdminMe(w http.ResponseWriter, r *http.Request) {
	adm := r.Context().Value(ctxAdmin).(AdminContext)
	writeJSON(w, http.StatusOK, map[string]string{
		"userId":   adm.UserID,
		"username": adm.Username,
		"role":     adm.Role,
	})
}

func (s *Server) logAudit(ctx context.Context, adm AdminContext, action, target string, detail any) {
	b, _ := json.Marshal(detail)
	_, _ = s.db.Exec(ctx, `
		INSERT INTO audit_log (actor_user_id, actor_username, actor_role, action, target, detail)
		VALUES ($1::uuid, $2, $3, $4, $5, $6::jsonb)
	`, adm.UserID, adm.Username, adm.Role, action, target, string(b))
}