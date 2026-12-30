package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func corsHandler() http.Handler {
	return CORS("https://consola.example.com, *")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
}

func doCORS(t *testing.T, method, origin string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, "/api/v1/admin/me", nil)
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	rec := httptest.NewRecorder()
	corsHandler().ServeHTTP(rec, req)
	return rec
}

func TestCORSReflectsOnlyListedOrigin(t *testing.T) {
	rec := doCORS(t, http.MethodGet, "https://consola.example.com")

	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "https://consola.example.com" {
		t.Errorf("ACAO = %q, quiere el origen concreto", got)
	}
	if got := rec.Header().Get("Access-Control-Allow-Credentials"); got != "true" {
		t.Errorf("ACAC = %q, quiere true", got)
	}
	if rec.Header().Get("Vary") != "Origin" {
		t.Errorf("Vary = %q, quiere Origin", rec.Header().Get("Vary"))
	}
}

func TestCORSNeverCombinesWildcardWithCredentials(t *testing.T) {
	// Origen no listado (y lista con "*"): no se refleja ni se habilitan cookies.
	for _, origin := range []string{"https://evil.com", "http://localhost:9999", ""} {
		rec := doCORS(t, http.MethodPost, origin)
		if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
			t.Errorf("origin=%q: ACAO = %q, quiere vacío", origin, got)
		}
		if got := rec.Header().Get("Access-Control-Allow-Credentials"); got != "" {
			t.Errorf("origin=%q: ACAC = %q, quiere vacío (nunca junto a ausencia de ACAO)", origin, got)
		}
		if rec.Header().Get("Vary") != "Origin" {
			t.Errorf("origin=%q: falta Vary: Origin", origin)
		}
	}
}

func TestCORSPreflight(t *testing.T) {
	// Preflight con origen permitido: 204 + cabeceras CORS.
	rec := doCORS(t, http.MethodOptions, "https://consola.example.com")
	if rec.Code != http.StatusNoContent {
		t.Errorf("preflight permitido: status = %d, quiere 204", rec.Code)
	}
	if rec.Header().Get("Access-Control-Allow-Origin") == "" {
		t.Error("preflight permitido: falta ACAO")
	}

	// Preflight con origen rechazado: 403 y sin cabeceras CORS.
	rec = doCORS(t, http.MethodOptions, "https://evil.com")
	if rec.Code != http.StatusForbidden {
		t.Errorf("preflight rechazado: status = %d, quiere 403", rec.Code)
	}
	if rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Error("preflight rechazado: no debe enviar ACAO")
	}
}

func TestCORSAllowsAgentRequestsWithoutOrigin(t *testing.T) {
	// Peticiones de agente/curl sin Origin pasan sin cabeceras CORS.
	rec := doCORS(t, http.MethodPost, "")
	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, quiere 200", rec.Code)
	}
	if rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Error("sin Origin no debe enviarse ACAO")
	}
}
