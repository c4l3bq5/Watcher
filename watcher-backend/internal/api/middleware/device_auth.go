package middleware

import (
	"context"
	"net/http"

	"github.com/tercia/watcher-backend/internal/auth"
	"github.com/tercia/watcher-backend/internal/domain"
	"github.com/tercia/watcher-backend/internal/store"
)

const ctxDeviceIdentity ctxKey = "device_identity"

func DeviceFromContext(ctx context.Context) (domain.DeviceIdentity, bool) {
	v, ok := ctx.Value(ctxDeviceIdentity).(domain.DeviceIdentity)
	return v, ok
}

func DeviceAuth(st *store.Store) func(http.HandlerFunc) http.HandlerFunc {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			raw := auth.ExtractBearer(r)
			if raw == "" {
				WriteError(w, http.StatusUnauthorized, "token de dispositivo requerido")
				return
			}
			dev, err := st.AuthenticateDevice(r.Context(), auth.HashToken(raw))
			if err != nil {
				WriteError(w, http.StatusUnauthorized, "token de dispositivo inválido")
				return
			}
			ctx := context.WithValue(r.Context(), ctxDeviceIdentity, dev)
			next(w, r.WithContext(ctx))
		}
	}
}