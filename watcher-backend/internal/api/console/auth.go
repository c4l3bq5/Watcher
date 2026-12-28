package console

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"

	"github.com/tercia/watcher-backend/internal/api/middleware"
	"github.com/tercia/watcher-backend/internal/domain"
	"github.com/tercia/watcher-backend/internal/service"
)

type AuthHandler struct {
	svc *service.AdminAuthService
}

func NewAuthHandler(svc *service.AdminAuthService) *AuthHandler {
	return &AuthHandler{svc: svc}
}

func (h *AuthHandler) RegisterRoutes(mux *http.ServeMux, adminAuth func(http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("POST /api/v1/admin/login", h.handleLogin)
	mux.HandleFunc("GET /api/v1/admin/me", adminAuth(h.handleMe))
	mux.HandleFunc("POST /api/v1/admin/reauth", adminAuth(h.handleReauth))
	mux.HandleFunc("POST /api/v1/admin/logout", adminAuth(h.handleLogout))
}

func (h *AuthHandler) handleLogin(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	var in domain.LoginInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		middleware.WriteError(w, http.StatusBadRequest, "json inválido")
		return
	}
	in.IPAddress = clientIP(r)
	in.UserAgent = r.UserAgent()

	res, err := h.svc.Login(r.Context(), in)
	if err != nil {
		switch {
		case errors.Is(err, domain.ErrUnauthorized):
			middleware.WriteError(w, http.StatusUnauthorized, "credenciales inválidas")
		case errors.Is(err, domain.ErrUserInactive):
			middleware.WriteError(w, http.StatusForbidden, err.Error())
		default:
			middleware.WriteError(w, http.StatusInternalServerError, "error al iniciar sesión")
		}
		return
	}

	middleware.WriteJSON(w, http.StatusOK, res)
}

func (h *AuthHandler) handleMe(w http.ResponseWriter, r *http.Request) {
	sess, ok := middleware.AdminFromContext(r.Context())
	if !ok {
		middleware.WriteError(w, http.StatusUnauthorized, "sesión requerida")
		return
	}

	middleware.WriteJSON(w, http.StatusOK, map[string]any{
		"user":         sess.User,
		"permissions":  sess.Grants,
		"reauthActive": sess.HasRecentReauth(service.ReauthWindow),
		"expiresAt":    sess.ExpiresAt,
	})
}

func (h *AuthHandler) handleReauth(w http.ResponseWriter, r *http.Request) {
	sess, ok := middleware.AdminFromContext(r.Context())
	if !ok {
		middleware.WriteError(w, http.StatusUnauthorized, "sesión requerida")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	var body struct {
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Password == "" {
		middleware.WriteError(w, http.StatusBadRequest, "password requerido")
		return
	}

	validUntil, err := h.svc.Reauth(r.Context(), sess, body.Password, clientIP(r))
	if err != nil {
		if errors.Is(err, domain.ErrUnauthorized) {
			middleware.WriteError(w, http.StatusUnauthorized, "contraseña incorrecta")
			return
		}
		middleware.WriteError(w, http.StatusInternalServerError, "error en reautenticación")
		return
	}

	middleware.WriteJSON(w, http.StatusOK, map[string]any{
		"reauthActive": true,
		"validUntil":   validUntil,
	})
}

func (h *AuthHandler) handleLogout(w http.ResponseWriter, r *http.Request) {
	sess, ok := middleware.AdminFromContext(r.Context())
	if !ok {
		middleware.WriteError(w, http.StatusUnauthorized, "sesión requerida")
		return
	}
	if err := h.svc.Logout(r.Context(), sess, clientIP(r)); err != nil {
		middleware.WriteError(w, http.StatusInternalServerError, "error cerrando sesión")
		return
	}
	middleware.WriteJSON(w, http.StatusOK, map[string]string{"status": "logged_out"})
}

func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		return xff
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}