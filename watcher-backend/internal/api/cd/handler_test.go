package cd

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/tercia/watcher-backend/internal/service"
	"github.com/tercia/watcher-backend/internal/store"
)

// fakeCatalog implementa service.CatalogStore sin base de datos.
type fakeCatalog struct {
	groups     map[string]bool
	candidates []store.UpdateCandidate
	appSource  string
	queued     []string
}

func (f *fakeCatalog) UpsertApplication(_ context.Context, _, _, source string) (string, error) {
	f.appSource = source
	return "app-1", nil
}

func (f *fakeCatalog) UpsertApplicationVersion(_ context.Context, _ string, _ int64, _ string, _ int, _ json.RawMessage) (string, error) {
	return "ver-1", nil
}

func (f *fakeCatalog) GroupExistsByName(_ context.Context, name string) (bool, error) {
	return f.groups[name], nil
}

func (f *fakeCatalog) ListWatcherUpdateCandidates(_ context.Context, _, _ string, _ time.Duration) ([]store.UpdateCandidate, error) {
	return f.candidates, nil
}

func (f *fakeCatalog) EnqueueCommandBatch(_ context.Context, _, _ string, ids []string, _ json.RawMessage, _ time.Duration) (int, error) {
	f.queued = append(f.queued, ids...)
	return len(ids), nil
}

func newTestHandler(t *testing.T, token string) (*Handler, *fakeCatalog, string) {
	t.Helper()
	dir := t.TempDir()
	fake := &fakeCatalog{groups: map[string]bool{"Piloto": true}}
	svc := service.NewCDService(fake, dir, nil)
	return NewHandler(token, dir, svc, nil), fake, dir
}

func multipartBody(t *testing.T, fields map[string]string, apk []byte) (io.Reader, string) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	if apk != nil {
		part, err := w.CreateFormFile("apk", "app-release.apk")
		if err != nil {
			t.Fatalf("CreateFormFile: %v", err)
		}
		if _, err := part.Write(apk); err != nil {
			t.Fatalf("write apk: %v", err)
		}
	}
	for k, v := range fields {
		if err := w.WriteField(k, v); err != nil {
			t.Fatalf("WriteField %s: %v", k, err)
		}
	}
	w.Close()
	return &buf, w.FormDataContentType()
}

func TestPublishAuth(t *testing.T) {
	apk := []byte("apk-firmado")
	sum := sha256.Sum256(apk)
	fields := map[string]string{
		"versionCode": "7",
		"versionName": "1.4.0",
		"sha256":      hex.EncodeToString(sum[:]),
		"minSdk":      "26",
	}

	t.Run("sin WATCHER_CD_TOKEN devuelve 503", func(t *testing.T) {
		h, _, _ := newTestHandler(t, "")
		body, ctype := multipartBody(t, fields, apk)
		req := httptest.NewRequest("POST", "/api/v1/cd/watcher-agent", body)
		req.Header.Set("Content-Type", ctype)
		req.Header.Set("Authorization", "Bearer lo-que-sea")
		rec := httptest.NewRecorder()
		mux := http.NewServeMux()
		h.RegisterRoutes(mux)
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("status = %d, quiere 503", rec.Code)
		}
	})

	t.Run("token equivocado devuelve 401", func(t *testing.T) {
		h, _, _ := newTestHandler(t, "secreto")
		body, ctype := multipartBody(t, fields, apk)
		req := httptest.NewRequest("POST", "/api/v1/cd/watcher-agent", body)
		req.Header.Set("Content-Type", ctype)
		req.Header.Set("Authorization", "Bearer otro-token")
		rec := httptest.NewRecorder()
		mux := http.NewServeMux()
		h.RegisterRoutes(mux)
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, quiere 401", rec.Code)
		}
	})

	t.Run("sin Authorization devuelve 401", func(t *testing.T) {
		h, _, _ := newTestHandler(t, "secreto")
		body, ctype := multipartBody(t, fields, apk)
		req := httptest.NewRequest("POST", "/api/v1/cd/watcher-agent", body)
		req.Header.Set("Content-Type", ctype)
		rec := httptest.NewRecorder()
		mux := http.NewServeMux()
		h.RegisterRoutes(mux)
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, quiere 401", rec.Code)
		}
	})

	t.Run("token correcto publica 200", func(t *testing.T) {
		h, fake, dir := newTestHandler(t, "secreto")
		body, ctype := multipartBody(t, fields, apk)
		req := httptest.NewRequest("POST", "/api/v1/cd/watcher-agent", body)
		req.Header.Set("Content-Type", ctype)
		req.Header.Set("Authorization", "Bearer secreto")
		rec := httptest.NewRecorder()
		mux := http.NewServeMux()
		h.RegisterRoutes(mux)
		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
		}
		var res service.PublishResult
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
			t.Fatalf("json: %v", err)
		}
		if res.VersionCode != 7 || res.VersionName != "1.4.0" || res.Package != service.WatcherPackage {
			t.Errorf("respuesta inesperada: %+v", res)
		}
		if fake.appSource != "pack" {
			t.Errorf("source = %q, quiere 'pack'", fake.appSource)
		}
		if _, err := os.Stat(filepath.Join(dir, "watcher-latest.apk")); err != nil {
			t.Errorf("no se publicó watcher-latest.apk: %v", err)
		}
		// Sin temporales huérfanos
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if len(e.Name()) > 0 && e.Name()[0] == '.' {
				t.Errorf("archivo temporal huérfano: %s", e.Name())
			}
		}
	})
}

func TestPublicEndpoints(t *testing.T) {
	h, _, dir := newTestHandler(t, "")

	// Antes de publicar: 404 JSON limpio
	for _, path := range []string{"/public/watcher-latest.apk", "/public/watcher-latest.json"} {
		req := httptest.NewRequest("GET", path, nil)
		rec := httptest.NewRecorder()
		mux := http.NewServeMux()
		h.RegisterRoutes(mux)
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s status = %d, quiere 404", path, rec.Code)
		}
		var errBody map[string]string
		if err := json.Unmarshal(rec.Body.Bytes(), &errBody); err != nil || errBody["error"] == "" {
			t.Errorf("%s: respuesta 404 no es JSON de error: %s", path, rec.Body.String())
		}
	}

	// Publicamos directamente los archivos (sin pasar por el endpoint)
	apk := []byte("pkzzz")
	if err := os.WriteFile(filepath.Join(dir, "watcher-latest.apk"), apk, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "watcher-latest.json"),
		[]byte(`{"package":"com.tercia.watchermdm","versionCode":1,"versionName":"1.0.0","sha256":"aa","sizeBytes":5}`), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Run("apk", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/public/watcher-latest.apk", nil)
		rec := httptest.NewRecorder()
		mux := http.NewServeMux()
		h.RegisterRoutes(mux)
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d", rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); ct != apkMediaType {
			t.Errorf("Content-Type = %q, quiere %q", ct, apkMediaType)
		}
		if !bytes.Equal(rec.Body.Bytes(), apk) {
			t.Error("cuerpo del apk distinto del publicado")
		}
	})

	t.Run("json", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/public/watcher-latest.json", nil)
		rec := httptest.NewRecorder()
		mux := http.NewServeMux()
		h.RegisterRoutes(mux)
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d", rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
			t.Errorf("Content-Type = %q", ct)
		}
		var doc map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
			t.Fatalf("json inválido: %v", err)
		}
		if doc["versionName"] != "1.0.0" {
			t.Errorf("metadatos: %+v", doc)
		}
	})
}

func TestPublishRejectsBadChecksum(t *testing.T) {
	h, _, dir := newTestHandler(t, "secreto")
	fields := map[string]string{
		"versionCode": "7",
		"versionName": "1.4.0",
		"sha256":      hex.EncodeToString(bytes.Repeat([]byte{0xab}, 32)),
	}
	body, ctype := multipartBody(t, fields, []byte("apk-distinto"))
	req := httptest.NewRequest("POST", "/api/v1/cd/watcher-agent", body)
	req.Header.Set("Content-Type", ctype)
	req.Header.Set("Authorization", "Bearer secreto")
	rec := httptest.NewRecorder()
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "watcher-latest.apk")); !os.IsNotExist(err) {
		t.Error("no debería publicarse el apk con checksum incorrecto")
	}
}
