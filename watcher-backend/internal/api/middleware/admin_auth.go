package middleware

import (
	"context"
	"net/http"
	"time"

	"github.com/tercia/watcher-backend/internal/auth"
	"github.com/tercia/watcher-backend/internal/domain"
	"github.com/tercia/watcher-backend/internal/store"
)

const (
	ctxAdminSession ctxKey = "admin_session"
	sessionCookie          = "watcher_session"
)

// AdminFromContext extrae la sesión de administrador del contexto.
func AdminFromContext(ctx context.Context) (domain.AdminSession, bool) {
	v, ok := ctx.Value(ctxAdminSession).(domain.AdminSession)
	return v, ok
}

// WithAdminSessionForTest inyecta una sesión en el contexto (uso en tests).
func WithAdminSessionForTest(ctx context.Context, sess domain.AdminSession) context.Context {
	return context.WithValue(ctx, ctxAdminSession, sess)
}

// AdminAuth valida la sesión de administrador mediante la cookie HttpOnly
// watcher_session (sustituye al antiguo header Authorization: Bearer).
func AdminAuth(st *store.Store) func(http.HandlerFunc) http.HandlerFunc {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			cookie, err := r.Cookie(sessionCookie)
			if err != nil || cookie.Value == "" {
				WriteError(w, http.StatusUnauthorized, "sesión requerida")
				return
			}
			sess, err := st.GetAdminSession(r.Context(), auth.HashToken(cookie.Value))
			if err != nil {
				WriteError(w, http.StatusUnauthorized, "sesión inválida o expirada")
				return
			}
			ctx := context.WithValue(r.Context(), ctxAdminSession, sess)
			next(w, r.WithContext(ctx))
		}
	}
}

// SetSessionCookie establece la cookie de sesión HttpOnly en la respuesta.
//
// `expiresAt` es un time.Time (antes se recibía una cadena RFC3339 y se
// parseaba con parseTime: un formato incorrecto dejaba la cookie con fecha
// 0001 y el navegador la borraba al instante). La caducidad AUTORITATIVA es
// la de la sesión en base de datos (AdminAuth la valida en cada petición);
// aquí solo se refleja en el navegador. Si llegara un tiempo cero se emite
// como cookie de sesión (sin Expires) en lugar de como caducada.
func SetSessionCookie(w http.ResponseWriter, secure bool, value string, expiresAt time.Time) {
	c := &http.Cookie{
		Name:     sessionCookie,
		Value:    value,
		Path:     "/",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteStrictMode,
	}
	if !expiresAt.IsZero() {
		c.Expires = expiresAt.UTC()
	}
	http.SetCookie(w, c)
}

// ClearSessionCookie elimina la cookie de sesión.
func ClearSessionCookie(w http.ResponseWriter, secure bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteStrictMode,
		MaxAge:   -1,
	})
}
