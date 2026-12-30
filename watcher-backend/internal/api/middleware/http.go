package middleware

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"
)

type ctxKey string

const ctxRequestID ctxKey = "request_id"

func RequestIDFromContext(ctx context.Context) string {
	if v, ok := ctx.Value(ctxRequestID).(string); ok {
		return v
	}
	return ""
}

func RequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Request-ID")
		if id == "" {
			var b [8]byte
			_, _ = rand.Read(b[:])
			id = hex.EncodeToString(b[:])
		}
		w.Header().Set("X-Request-ID", id)
		ctx := context.WithValue(r.Context(), ctxRequestID, id)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (sr *statusRecorder) WriteHeader(code int) {
	sr.status = code
	sr.ResponseWriter.WriteHeader(code)
}

func (sr *statusRecorder) Unwrap() http.ResponseWriter {
	return sr.ResponseWriter
}

func Logger(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
			next.ServeHTTP(rec, r)

			log.Info("http_request",
				"req_id", RequestIDFromContext(r.Context()),
				"method", r.Method,
				"path", r.URL.Path,
				"status", rec.status,
				"duration_ms", time.Since(start).Milliseconds(),
				"remote_ip", r.RemoteAddr,
			)
		})
	}
}

func Recover(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if rec := recover(); rec != nil {
					log.Error("panic_recovered",
						"req_id", RequestIDFromContext(r.Context()),
						"panic", rec,
					)
					WriteError(w, http.StatusInternalServerError, "error interno del servidor")
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}

// CORS gestiona los cabeceras CORS de forma segura.
//
// `allowed` es la lista de orígenes permitidos (ALLOWED_ORIGINS + CORS_ORIGIN
// concatenados por comas en cmd/server/main.go). Reglas:
//
//   - Solo se refleja el Origin EXACTO de la petición si está en la lista, y
//     siempre junto con `Vary: Origin` para que las cachés no mezclen respuestas
//     de orígenes distintos.
//   - NUNCA se envía `Access-Control-Allow-Origin: *` junto con
//     `Access-Control-Allow-Credentials: true` (lo prohíbe la especificación y
//     el navegador lo rechazaría igualmente).
//   - Si el Origin no está en la lista (o es "*"), se omiten tanto
//     Access-Control-Allow-Origin como Access-Control-Allow-Credentials: la
//     petición cross-origin queda bloqueada por el navegador.
//
// Nota: `watcher-console` usa rewrites mismo-origen (vercel.json / proxy de
// Vite), así que en la práctica las peticiones no son cross-origin y estas
// cabeceras solo importan si alguien sirve la consola desde otro dominio.
func CORS(allowed string) func(http.Handler) http.Handler {
	origins := parseOrigins(allowed)

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Vary siempre: la respuesta depende del Origin recibido.
			w.Header().Add("Vary", "Origin")

			origin := r.Header.Get("Origin")
			allowedOrigin := origin != "" && isOriginAllowed(origin, origins)
			if allowedOrigin {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Access-Control-Allow-Credentials", "true")
				w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Request-ID, X-Watcher-Request")
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			}

			if r.Method == http.MethodOptions {
				// Preflight con origen no permitido: se rechaza explícitamente.
				if origin != "" && !allowedOrigin {
					WriteError(w, http.StatusForbidden, "origen no permitido por CORS")
					return
				}
				w.WriteHeader(http.StatusNoContent)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func WriteJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func WriteError(w http.ResponseWriter, code int, msg string) {
	WriteJSON(w, code, map[string]string{"error": msg})
}
