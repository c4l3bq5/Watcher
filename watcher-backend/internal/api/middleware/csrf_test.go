package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestIsOriginAllowed(t *testing.T) {
	allowed := []string{
		"https://consola.example.com",
		"http://localhost:5173",
		"https://*.vercel.app",
		"consola.example.com", // sin esquema: nunca debe validar
		"*",                   // comodín global: CSRF no lo acepta
	}

	cases := []struct {
		origin string
		want   bool
	}{
		// exactos
		{"https://consola.example.com", true},
		{"https://consola.example.com/", true}, // los navegadores no envían ruta; "/" se tolera
		{"http://localhost:5173", true},
		// esquema distinto
		{"http://consola.example.com", false},
		// puerto distinto
		{"https://consola.example.com:8443", false},
		// path / query disfrazados de origen
		{"https://evil.com/https://consola.example.com", false},
		{"https://consola.example.com.evil.com", false},
		{"https://consola.example.com?x=1", false},
		// wildcard con esquema
		{"https://app.vercel.app", true},
		{"https://watcher-consola.vercel.app", true},
		{"http://app.vercel.app", false},  // esquema distinto
		{"https://vercel.app", false},     // sin etiqueta extra
		{"https://a.b.vercel.app", false}, // dos etiquetas: límite de punto
		{"https://notvercel.app", false},  // sin punto de separación
		{"https://app.vercel.app.evil.com", false},
		{"https://vercel.app.evil.com", false},
		// entradas de la lista sin esquema o comodín no valen
		{"https://consola.example.com", true},
		{"https://x.example.com", false},
		{"*", false},
		{"", false},
		{"null", false},
	}

	for _, c := range cases {
		if got := isOriginAllowed(c.origin, allowed); got != c.want {
			t.Errorf("isOriginAllowed(%q) = %v, want %v", c.origin, got, c.want)
		}
	}
}

func TestCSRFOnlyAppliesToAdminRoutes(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTeapot)
	})
	h := CSRF("https://consola.example.com")(next)

	okHeaders := map[string]string{
		"X-Watcher-Request": "1",
		"Origin":            "https://consola.example.com",
	}

	cases := []struct {
		name    string
		method  string
		path    string
		headers map[string]string
		want    int
	}{
		// Rutas que NO deben exigir X-Watcher-Request ni Origin (Bearer/token).
		{"enroll sin headers", http.MethodPost, "/api/v1/enroll", nil, http.StatusTeapot},
		{"checkin sin headers", http.MethodPost, "/api/v1/checkin", nil, http.StatusTeapot},
		{"agent contacts sin headers", http.MethodGet, "/api/v1/agent/contacts", nil, http.StatusTeapot},
		{"stream sin headers", http.MethodGet, "/api/v1/stream", nil, http.StatusTeapot},
		{"cd sin headers", http.MethodPost, "/api/v1/cd/watcher-agent", nil, http.StatusTeapot},
		{"integrations sin headers", http.MethodPost, "/api/v1/integrations/ad/sync", nil, http.StatusTeapot},
		{"public sin headers", http.MethodGet, "/public/watcher-latest.apk", nil, http.StatusTeapot},
		{"healthz sin headers", http.MethodGet, "/healthz", nil, http.StatusTeapot},

		// Rutas admin: mutables exigirán cabecera + Origin.
		{"admin GET sin headers", http.MethodGet, "/api/v1/admin/me", nil, http.StatusTeapot},
		{"admin POST sin headers", http.MethodPost, "/api/v1/admin/login", nil, http.StatusForbidden},
		{"admin POST sin Origin", http.MethodPost, "/api/v1/admin/login",
			map[string]string{"X-Watcher-Request": "1"}, http.StatusForbidden},
		{"admin POST origen no listado", http.MethodPost, "/api/v1/admin/login",
			map[string]string{"X-Watcher-Request": "1", "Origin": "https://evil.com"}, http.StatusForbidden},
		{"admin POST cabecera equivocada", http.MethodPost, "/api/v1/admin/login",
			map[string]string{"X-Watcher-Request": "si", "Origin": "https://consola.example.com"}, http.StatusForbidden},
		{"admin POST válido", http.MethodPost, "/api/v1/admin/login", okHeaders, http.StatusTeapot},
		{"admin logout válido", http.MethodPost, "/api/v1/admin/logout", okHeaders, http.StatusTeapot},
		{"admin reauth válido", http.MethodPost, "/api/v1/admin/reauth", okHeaders, http.StatusTeapot},
		{"admin PUT policy válido", http.MethodPut, "/api/v1/admin/groups/1/policy", okHeaders, http.StatusTeapot},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			req := httptest.NewRequest(c.method, c.path, nil)
			for k, v := range c.headers {
				req.Header.Set(k, v)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != c.want {
				t.Errorf("status = %d, want %d (body: %s)", rec.Code, c.want, rec.Body.String())
			}
		})
	}
}
