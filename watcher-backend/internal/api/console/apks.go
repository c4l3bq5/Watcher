package console

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/tercia/watcher-backend/internal/api/middleware"
)

const (
	maxAPKUploadBytes = 256 << 20 // 256 MiB
	maxAPKMemoryBytes = 32 << 20  // 32 MiB
	apkContentType    = "application/vnd.android.package-archive"
)

type ApksHandler struct {
	storageDir string
}

func NewApksHandler(storageDir string) *ApksHandler {
	return &ApksHandler{storageDir: storageDir}
}

func (h *ApksHandler) RegisterRoutes(mux *http.ServeMux, adminAuth func(http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("POST /api/v1/admin/apks", adminAuth(h.handleUploadAPK))
	mux.HandleFunc("GET /public/apks/{filename}", h.handleDownloadAPK)
}

func (h *ApksHandler) appsDir() string {
	return filepath.Join(h.storageDir, "apps")
}

func (h *ApksHandler) handleUploadAPK(w http.ResponseWriter, r *http.Request) {
	sess, _ := middleware.AdminFromContext(r.Context())
	if !sess.HasPermission("devices.command", "") {
		middleware.WriteError(w, http.StatusForbidden, "permiso denegado")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxAPKUploadBytes)
	if err := r.ParseMultipartForm(maxAPKMemoryBytes); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			middleware.WriteError(w, http.StatusRequestEntityTooLarge, "archivo demasiado grande")
			return
		}
		middleware.WriteError(w, http.StatusBadRequest, "multipart inválido")
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}

	src, header, err := r.FormFile("file")
	if err != nil {
		middleware.WriteError(w, http.StatusBadRequest, "campo file requerido")
		return
	}
	defer src.Close()

	rawName := strings.TrimSpace(r.FormValue("name"))
	if rawName == "" {
		rawName = header.Filename
	}
	filename, err := sanitizeAPKFilename(rawName)
	if err != nil {
		middleware.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	appsDir := h.appsDir()
	if err := os.MkdirAll(appsDir, 0o755); err != nil {
		middleware.WriteError(w, http.StatusInternalServerError, "no se pudo preparar directorio de apks")
		return
	}

	tmp, err := os.CreateTemp(appsDir, ".upload-*.tmp")
	if err != nil {
		middleware.WriteError(w, http.StatusInternalServerError, "no se pudo crear archivo temporal")
		return
	}
	tmpPath := tmp.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	hasher := sha256.New()
	written, err := io.Copy(io.MultiWriter(tmp, hasher), src)
	if err != nil {
		_ = tmp.Close()
		middleware.WriteError(w, http.StatusInternalServerError, "error al guardar apk")
		return
	}
	if err := tmp.Close(); err != nil {
		middleware.WriteError(w, http.StatusInternalServerError, "error al cerrar apk")
		return
	}

	finalPath := filepath.Join(appsDir, filename)
	if err := os.Rename(tmpPath, finalPath); err != nil {
		middleware.WriteError(w, http.StatusInternalServerError, "error al finalizar apk")
		return
	}
	cleanupTmp = false

	middleware.WriteJSON(w, http.StatusCreated, map[string]any{
		"path":   "/public/apks/" + filename,
		"sha256": hex.EncodeToString(hasher.Sum(nil)),
		"size":   written,
	})
}

func (h *ApksHandler) handleDownloadAPK(w http.ResponseWriter, r *http.Request) {
	filename := r.PathValue("filename")
	if !isSafeFilename(filename) {
		middleware.WriteError(w, http.StatusBadRequest, "nombre de archivo inválido")
		return
	}

	appsDir := h.appsDir()
	absDir, err := filepath.Abs(appsDir)
	if err != nil {
		middleware.WriteError(w, http.StatusInternalServerError, "error interno")
		return
	}
	target := filepath.Join(absDir, filename)
	absTarget, err := filepath.Abs(target)
	if err != nil || !strings.HasPrefix(absTarget, absDir+string(filepath.Separator)) {
		middleware.WriteError(w, http.StatusBadRequest, "ruta inválida")
		return
	}

	f, err := os.Open(absTarget)
	if err != nil {
		if os.IsNotExist(err) {
			middleware.WriteError(w, http.StatusNotFound, "apk no encontrado")
			return
		}
		middleware.WriteError(w, http.StatusInternalServerError, "error al leer apk")
		return
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil || info.IsDir() {
		middleware.WriteError(w, http.StatusNotFound, "apk no encontrado")
		return
	}

	w.Header().Set("Content-Type", apkContentType)
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	http.ServeContent(w, r, filename, info.ModTime(), f)
}

func isSafeFilename(name string) bool {
	if name == "" || name == "." || name == ".." {
		return false
	}
	if strings.ContainsAny(name, `/\`) {
		return false
	}
	return filepath.Base(name) == name
}

func sanitizeAPKFilename(raw string) (string, error) {
	base := filepath.Base(strings.TrimSpace(raw))
	if base == "" || base == "." || base == ".." {
		return "", errors.New("nombre de archivo inválido")
	}

	var b strings.Builder
	for _, r := range base {
		switch {
		case r >= 'a' && r <= 'z',
			r >= 'A' && r <= 'Z',
			r >= '0' && r <= '9',
			r == '.', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}

	clean := strings.TrimLeft(b.String(), ".")
	if clean == "" {
		return "", errors.New("nombre de archivo inválido")
	}
	if !strings.HasSuffix(strings.ToLower(clean), ".apk") {
		clean += ".apk"
	}
	if clean == ".apk" {
		return "", errors.New("nombre de archivo inválido")
	}
	return clean, nil
}
