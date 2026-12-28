package middleware

import (
	"context"
	"net/http"

	"github.com/tercia/watcher-backend/internal/auth"
	"github.com/tercia/watcher-backend/internal/domain"
	"github.com/tercia/watcher-backend/internal/store"
)

const ctxAdminSession ctxKey = "admin_session"

func AdminFromContext(ctx context.Context) (domain.AdminSession, bool) {
	v, ok := ctx.Value(ctxAdminSession).(domain.AdminSession)
	return v, ok
}

func AdminAuth(st *store.Store) func(http.HandlerFunc) http.HandlerFunc {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			raw := auth.ExtractBearer(r)
			if raw == "" {
				WriteError(w, http.StatusUnauthorized, "sesión requerida")
				return
			}
			sess, err := st.GetAdminSession(r.Context(), auth.HashToken(raw))
			if err != nil {
				WriteError(w, http.StatusUnauthorized, "sesión inválida o expirada")
				return
			}
			ctx := context.WithValue(r.Context(), ctxAdminSession, sess)
			next(w, r.WithContext(ctx))
		}
	}
}