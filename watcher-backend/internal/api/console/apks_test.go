package console

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestSanitizeAndDownloadAPK(t *testing.T) {
	tmpDir := t.TempDir()
	h := NewApksHandler(tmpDir)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /public/apks/{filename}", h.handleDownloadAPK)

	gotName, err := sanitizeAPKFilename("custom-app")
	if err != nil || gotName != "custom-app.apk" {
		t.Fatalf("sanitizeAPKFilename unexpected: %q, err=%v", gotName, err)
	}
	if _, err := sanitizeAPKFilename(".."); err == nil {
		t.Fatalf("expected error for '..'")
	}

	// Write a test APK into apps/ and download it
	appsDir := filepath.Join(tmpDir, "apps")
	if err := os.MkdirAll(appsDir, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	payload := []byte("fake-apk-binary-content")
	sum := sha256.Sum256(payload)
	_ = hex.EncodeToString(sum[:])

	if err := os.WriteFile(filepath.Join(appsDir, gotName), payload, 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	reqOK := httptest.NewRequest(http.MethodGet, "/public/apks/custom-app.apk", nil)
	recOK := httptest.NewRecorder()
	mux.ServeHTTP(recOK, reqOK)
	if recOK.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", recOK.Code)
	}
	if ct := recOK.Header().Get("Content-Type"); ct != apkContentType {
		t.Fatalf("expected Content-Type %q, got %q", apkContentType, ct)
	}
	if recOK.Body.String() != string(payload) {
		t.Fatalf("body mismatch: got %q", recOK.Body.String())
	}

	// Verify path traversal protection on download
	reqTraversal := httptest.NewRequest(http.MethodGet, "/public/apks/..", nil)
	reqTraversal.SetPathValue("filename", "..")
	recTraversal := httptest.NewRecorder()
	h.handleDownloadAPK(recTraversal, reqTraversal)
	if recTraversal.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for traversal, got %d", recTraversal.Code)
	}

	// Verify 404 for missing APK
	reqMissing := httptest.NewRequest(http.MethodGet, "/public/apks/missing.apk", nil)
	recMissing := httptest.NewRecorder()
	mux.ServeHTTP(recMissing, reqMissing)
	if recMissing.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for missing apk, got %d", recMissing.Code)
	}
}
