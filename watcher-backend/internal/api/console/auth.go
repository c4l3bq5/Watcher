package console

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/tercia/watcher-backend/internal/api/middleware"
	"github.com/tercia/watcher-backend/internal/domain"
	"github.com/tercia/watcher-backend/internal/service"
)

// protectedPackages replica la lista fija de paquetes que PolicyEngine.kt del
// agente Android nunca permite tocar (desinstalar/desactivar). Se devuelve en
// GET /api/v1/admin/me (y en el login) para que la consola muestre el mismo
// alcance que aplica el dispositivo.
var protectedPackages = []string{
	"com.tercia.watchermdm",
	"android",
	"com.android.systemui",
	"com.android.settings",
	"com.android.phone",
	"com.android.providers.telephony",
	"com.android.packageinstaller",
	"com.google.android.packageinstaller",
	"com.samsung.android.packageinstaller",
}

// AuthOptions agrupa la configuración del handler de login/sesión.
type AuthOptions struct {
	// CookieSecure controla el atributo Secure de la cookie watcher_session.
	CookieSecure bool
	// LoginLimiter limita POST /api/v1/admin/login por IP + usuario.
	LoginLimiter *middleware.RateLimiterLogin
	// CSRF protege las rutas mutables de este handler (login/reauth/logout).
	// Debe ser middleware.CSRF(ALLOWED_ORIGINS): solo actúa bajo
	// /api/v1/admin/, nunca sobre agentes/CD.
	CSRF func(http.Handler) http.Handler
}

type AuthHandler struct {
	svc          *service.AdminAuthService
	cookieSecure bool
	limiter      *middleware.RateLimiterLogin
	csrf         func(http.Handler) http.Handler
}

func NewAuthHandler(svc *service.AdminAuthService, opts AuthOptions) *AuthHandler {
	return &AuthHandler{
		svc:          svc,
		cookieSecure: opts.CookieSecure,
		limiter:      opts.LoginLimiter,
		csrf:         opts.CSRF,
	}
}

func (h *AuthHandler) RegisterRoutes(mux *http.ServeMux, adminAuth func(http.HandlerFunc) http.HandlerFunc) {
	// login: sin sesión aún, pero sí con CSRF (cabecera + Origin) y rate limit.
	mux.HandleFunc("POST /api/v1/admin/login", h.wrapCSRF(h.handleLogin))
	mux.HandleFunc("GET /api/v1/admin/me", adminAuth(h.handleMe))
	mux.HandleFunc("POST /api/v1/admin/reauth", adminAuth(h.handleReauth))
	mux.HandleFunc("POST /api/v1/admin/auth/verify-password", adminAuth(h.handleVerifyPassword))
	mux.HandleFunc("POST /api/v1/admin/logout", adminAuth(h.handleLogout))
}

// wrapCSRF aplica el middleware CSRF a un handler; si no se inyectó ninguno
// el handler queda tal cual (no debería ocurrir en main.go).
func (h *AuthHandler) wrapCSRF(next http.HandlerFunc) http.HandlerFunc {
	if h.csrf == nil {
		return next
	}
	wrapped := h.csrf(next)
	return wrapped.ServeHTTP
}

func (h *AuthHandler) handleLogin(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	var in domain.LoginInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		middleware.WriteError(w, http.StatusBadRequest, "json inválido")
		return
	}

	ip := middleware.ClientIP(r)
	in.IPAddress = ip
	in.UserAgent = r.UserAgent()

	// Rate limit por IP + usuario (normalizado en minúsculas): así una oficina
	// con NAT no bloquea a todos sus usuarios por los intentos de uno solo.
	// Se aplica ANTES de verificar credenciales para cortar la fuerza bruta.
	key := middleware.LoginKey(ip, in.Username)
	if h.limiter != nil && !h.limiter.Allow(key) {
		middleware.WriteError(w, http.StatusTooManyRequests, "demasiados intentos de inicio de sesión; inténtelo de nuevo más tarde")
		return
	}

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

	// Login correcto: el contador vuelve a cero para no castigar al usuario.
	if h.limiter != nil {
		h.limiter.Reset(key)
	}

	// Establecer cookie de sesión HttpOnly en lugar de devolver el token en el body.
	middleware.SetSessionCookie(w, h.cookieSecure, res.Token, res.ExpiresAt)

	middleware.WriteJSON(w, http.StatusOK, map[string]any{
		"user":              res.User,
		"permissions":       res.Permissions,
		"expiresAt":         res.ExpiresAt,
		"reauthActive":      false,
		"protectedPackages": protectedPackages,
	})
}

func (h *AuthHandler) handleMe(w http.ResponseWriter, r *http.Request) {
	sess, ok := middleware.AdminFromContext(r.Context())
	if !ok {
		middleware.WriteError(w, http.StatusUnauthorized, "sesión requerida")
		return
	}

	middleware.WriteJSON(w, http.StatusOK, map[string]any{
		"user":              sess.User,
		"permissions":       sess.Grants,
		"reauthActive":      sess.HasRecentReauth(service.ReauthWindow),
		"expiresAt":         sess.ExpiresAt,
		"protectedPackages": protectedPackages,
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

	// La cookie watcher_session NO se toca: reauth solo marca reauth_at en la
	// sesión vigente (la caducidad sigue siendo la de la cookie original).
	middleware.WriteJSON(w, http.StatusOK, map[string]any{
		"reauthActive": true,
		"validUntil":   validUntil,
	})
}

func (h *AuthHandler) handleVerifyPassword(w http.ResponseWriter, r *http.Request) {
	sess, ok := middleware.AdminFromContext(r.Context())
	if !ok {
		middleware.WriteError(w, http.StatusUnauthorized, "sesión requerida")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	var body struct {
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Password == "" {
		middleware.WriteError(w, http.StatusBadRequest, "password requerido")
		return
	}

	ip := middleware.ClientIP(r)
	key := middleware.LoginKey(ip, "verify:"+sess.User.Username)
	if h.limiter != nil && !h.limiter.Allow(key) {
		middleware.WriteError(w, http.StatusTooManyRequests, "demasiados intentos; inténtelo de nuevo más tarde")
		return
	}

	if err := h.svc.VerifyAdvancedAccess(r.Context(), sess, body.Password, ip); err != nil {
		switch {
		case errors.Is(err, domain.ErrForbidden):
			middleware.WriteError(w, http.StatusForbidden, "no tienes permiso para ver la configuración avanzada")
		case errors.Is(err, domain.ErrUnauthorized):
			middleware.WriteError(w, http.StatusUnauthorized, "contraseña incorrecta")
		default:
			middleware.WriteError(w, http.StatusInternalServerError, "error verificando contraseña")
		}
		return
	}

	if h.limiter != nil {
		h.limiter.Reset(key)
	}
	middleware.WriteJSON(w, http.StatusOK, map[string]bool{"verified": true})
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
	middleware.ClearSessionCookie(w, h.cookieSecure)
	middleware.WriteJSON(w, http.StatusOK, map[string]string{"status": "logged_out"})
}

// clientIP unifica la extracción de IP de toda la consola en
// middleware.ClientIP (documenta el supuesto de proxy de confianza).
func clientIP(r *http.Request) string {
	return middleware.ClientIP(r)
}
