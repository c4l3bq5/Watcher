package middleware

import (
	"net/http"
	"net/url"
	"strings"
)

// adminPathPrefix delimita el alcance de CSRF: solo las rutas mutables bajo
// /api/v1/admin/ (login, logout, reauth, dispositivos, grupos, políticas,
// wallpapers, apks, contactos…). Los endpoints de agentes (/api/v1/enroll,
// /api/v1/checkin, /api/v1/agent/*, /api/v1/stream), /api/v1/cd/*,
// /api/v1/integrations/* y /public/* quedan FUERA: se autentican con
// Bearer/token y no deben exigir X-Watcher-Request ni Origin.
const adminPathPrefix = "/api/v1/admin/"

// CSRF valida que las peticiones mutables de la consola admin incluyan
// la cabecera personalizada X-Watcher-Request: 1 y que el Origin esté
// permitido según ALLOWED_ORIGINS.
//
// El middleware solo actúa sobre rutas bajo adminPathPrefix; el resto de la
// petición pasa intacta. Debe instalarse envolviendo únicamente el registro de
// rutas admin (ver cmd/server/main.go), nunca como filtro global del mux.
func CSRF(allowedOrigins string) func(http.Handler) http.Handler {
	origins := parseOrigins(allowedOrigins)

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Fuera de /api/v1/admin/ no hay protección CSRF que aplicar.
			if !strings.HasPrefix(r.URL.Path, adminPathPrefix) {
				next.ServeHTTP(w, r)
				return
			}

			// Solo aplica a métodos mutables
			switch r.Method {
			case http.MethodGet, http.MethodHead, http.MethodOptions:
				next.ServeHTTP(w, r)
				return
			}

			// Cabecera personalizada requerida
			if r.Header.Get("X-Watcher-Request") != "1" {
				WriteError(w, http.StatusForbidden, "cabecera X-Watcher-Request requerida")
				return
			}

			// Validar Origin contra lista permitida
			origin := r.Header.Get("Origin")
			if origin == "" {
				WriteError(w, http.StatusForbidden, "cabecera Origin requerida")
				return
			}
			if !isOriginAllowed(origin, origins) {
				WriteError(w, http.StatusForbidden, "origen no permitido por CORS/CSRF")
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

// parseOrigins divide ALLOWED_ORIGINS por comas, trimea y descarta vacíos.
func parseOrigins(raw string) []string {
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// isOriginAllowed valida un Origin (esquema + host [+ puerto]) contra la lista
// de orígenes permitidos. Cada entrada de la lista debe ser una URL absoluta
// con esquema (https://consola.vercel.app) o un wildcard con esquema
// (https://*.vercel.app).
//
// Reglas:
//   - Se comparan esquema, host y puerto en su totalidad; un origen sin
//     esquema ("*.vercel.app", "vercel.app") nunca valida.
//   - El wildcard solo admite UNA etiqueta extra antes del dominio base:
//     https://*.vercel.app casa con https://app.vercel.app pero NO con
//     https://vercel.app, https://a.b.vercel.app, https://evilvercel.app ni
//     con esquemas/puertos distintos (nada de strings.HasSuffix a secas).
//   - Se parsea con net/url para que no cuelen rutas, credenciales o
//     fragmentos disfrazados de origen.
func isOriginAllowed(origin string, allowed []string) bool {
	o, ok := parseOrigin(origin)
	if !ok {
		return false
	}
	for _, a := range allowed {
		if originMatches(o, a) {
			return true
		}
	}
	return false
}

// parseOrigin parsea y normaliza un Origin de navegador. Solo se aceptan
// esquemas http/https sin ruta, query, fragmento ni credenciales.
func parseOrigin(raw string) (*url.URL, bool) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, false
	}
	if u.Host == "" || u.User != nil {
		return nil, false
	}
	if p := u.Path; p != "" && p != "/" {
		return nil, false
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return nil, false
	}
	return u, true
}

// originMatches compara el origen parseado con una entrada de la lista.
func originMatches(origin *url.URL, allowed string) bool {
	a, err := url.Parse(strings.TrimSpace(allowed))
	if err != nil || a.Scheme == "" || a.Host == "" || a.User != nil {
		return false
	}
	if a.Scheme != origin.Scheme {
		return false
	}
	// Puerto: debe coincidir exacto ("": = puerto por defecto del esquema).
	if a.Port() != origin.Port() {
		return false
	}

	aHost := strings.ToLower(a.Hostname())
	oHost := strings.ToLower(origin.Hostname())

	if strings.HasPrefix(aHost, "*.") {
		// Wildcard con esquema: https://*.vercel.app
		suffix := aHost[1:] // ".vercel.app" (siempre con el punto)
		if !strings.HasSuffix(oHost, suffix) {
			return false
		}
		// Límite de punto: debe sobrar EXACTAMENTE una etiqueta.
		label := strings.TrimSuffix(oHost, suffix)
		return label != "" && !strings.Contains(label, ".")
	}
	return aHost == oHost
}
