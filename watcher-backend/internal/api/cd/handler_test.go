package cd

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tercia/watcher-backend/internal/service"
	"github.com/tercia/watcher-backend/internal/storage"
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

func (f *fakeCatalog) UpdatePilotTargetAgentVersion(_ context.Context, _ int64, _, _ string) error {
	return nil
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

type fakeR2Store struct {
	enabled bool
	objects map[string][]byte
	etags   map[string]string
	err     error
}

func (f *fakeR2Store) Enabled() bool { return f.enabled }

func (f *fakeR2Store) PutObject(_ context.Context, key, _ string, body io.Reader, _ int64) (string, error) {
	if f.err != nil {
		return "", f.err
	}
	b, err := io.ReadAll(body)
	if err != nil {
		return "", err
	}
	if f.objects == nil {
		f.objects = map[string][]byte{}
	}
	f.objects[key] = b
	return `"etag-put"`, nil
}

func (f *fakeR2Store) GetObject(_ context.Context, key, rangeHeader, ifNoneMatch string) (*storage.ObjectStream, error) {
	if f.err != nil {
		return nil, f.err
	}
	data, ok := f.objects[key]
	if !ok {
		return nil, storage.ErrNotFound
	}
	etag := `"etag-default"`
	if f.etags != nil && f.etags[key] != "" {
		etag = f.etags[key]
	}
	if ifNoneMatch != "" && ifNoneMatch == etag {
		return nil, storage.ErrNotModified
	}

	if strings.HasPrefix(rangeHeader, "bytes=") {
		spec := strings.TrimPrefix(rangeHeader, "bytes=")
		parts := strings.SplitN(spec, "-", 2)
		if len(parts) == 2 {
			var start, end int
			_, _ = fmt.Sscanf(parts[0], "%d", &start)
			_, _ = fmt.Sscanf(parts[1], "%d", &end)
			if start >= 0 && end >= start && end < len(data) {
				slice := data[start : end+1]
				return &storage.ObjectStream{
					Body:          io.NopCloser(bytes.NewReader(slice)),
					ContentLength: int64(len(slice)),
					ContentRange:  fmt.Sprintf("bytes %d-%d/%d", start, end, len(data)),
					ETag:          etag,
					StatusCode:    http.StatusPartialContent,
				}, nil
			}
		}
	}

	return &storage.ObjectStream{
		Body:          io.NopCloser(bytes.NewReader(data)),
		ContentLength: int64(len(data)),
		ETag:          etag,
		StatusCode:    http.StatusOK,
	}, nil
}

func TestPublicEndpointsFromR2(t *testing.T) {
	apkBytes := []byte("0123456789ABCDEF")
	r2 := &fakeR2Store{
		enabled: true,
		objects: map[string][]byte{
			service.CDLatestAPKKey:  apkBytes,
			service.CDLatestJSONKey: []byte(`{"package":"com.tercia.watchermdm","versionCode":25,"versionName":"1.4.1","sha256":"abc"}`),
		},
		etags: map[string]string{
			service.CDLatestAPKKey:  `"apk-etag-1"`,
			service.CDLatestJSONKey: `"json-etag-1"`,
		},
	}

	dir := t.TempDir()
	fake := &fakeCatalog{groups: map[string]bool{"Piloto": true}}
	svc := service.NewCDService(fake, dir, nil).WithR2(r2)
	h := NewHandler("secreto", dir, svc, nil).
		WithR2(r2).
		WithSignatureChecksum("SIG_BASE64URL_43_CHARS_TEST_VALUE_123456789")

	mux := http.NewServeMux()
	h.RegisterRoutes(mux)

	t.Run("200 OK streaming desde R2 con Content-Length y ETag", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/public/watcher-latest.apk", nil)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, quiere 200 (body=%s)", rec.Code, rec.Body.String())
		}
		if rec.Header().Get("Location") != "" {
			t.Fatalf("no debe redirigir: Location=%q", rec.Header().Get("Location"))
		}
		if got := rec.Header().Get("ETag"); got != `"apk-etag-1"` {
			t.Errorf("ETag = %q, quiere %q", got, `"apk-etag-1"`)
		}
		if got := rec.Header().Get("Content-Length"); got != "16" {
			t.Errorf("Content-Length = %q, quiere 16", got)
		}
		if got := rec.Header().Get("Accept-Ranges"); got != "bytes" {
			t.Errorf("Accept-Ranges = %q, quiere bytes", got)
		}
		if !bytes.Equal(rec.Body.Bytes(), apkBytes) {
			t.Errorf("body = %q, quiere %q", rec.Body.String(), string(apkBytes))
		}
	})

	t.Run("206 Partial Content con Range", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/public/watcher-latest.apk", nil)
		req.Header.Set("Range", "bytes=2-5")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusPartialContent {
			t.Fatalf("status = %d, quiere 206", rec.Code)
		}
		if got := rec.Header().Get("Content-Range"); got != "bytes 2-5/16" {
			t.Errorf("Content-Range = %q, quiere bytes 2-5/16", got)
		}
		if got := rec.Header().Get("Content-Length"); got != "4" {
			t.Errorf("Content-Length = %q, quiere 4", got)
		}
		if got := rec.Body.String(); got != "2345" {
			t.Errorf("body = %q, quiere 2345", got)
		}
	})

	t.Run("JSON inyecta signatureChecksum si falta", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/public/watcher-latest.json", nil)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d", rec.Code)
		}
		var doc map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
			t.Fatalf("json inválido: %v", err)
		}
		if doc["signatureChecksum"] != "SIG_BASE64URL_43_CHARS_TEST_VALUE_123456789" {
			t.Errorf("signatureChecksum = %v", doc["signatureChecksum"])
		}
	})

	t.Run("404 cuando el objeto no existe en R2", func(t *testing.T) {
		delete(r2.objects, service.CDLatestAPKKey)
		req := httptest.NewRequest(http.MethodGet, "/public/watcher-latest.apk", nil)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, quiere 404", rec.Code)
		}
	})

	t.Run("503 JSON claro cuando R2 falla", func(t *testing.T) {
		r2.err = errors.New("r2 timeout")
		req := httptest.NewRequest(http.MethodGet, "/public/watcher-latest.apk", nil)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("status = %d, quiere 503", rec.Code)
		}
		var errBody map[string]string
		if err := json.Unmarshal(rec.Body.Bytes(), &errBody); err != nil || errBody["error"] == "" {
			t.Errorf("error JSON esperado, got: %s", rec.Body.String())
		}
	})
}
