package console

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/tercia/watcher-backend/internal/api/middleware"
)

const maxWallpaperBytes = 10 << 20 // 10 MB (alineado con WallpaperPolicyManager)

var validWallpaperName = regexp.MustCompile(`^[0-9a-f]{64}\.(jpg|png|webp)$`)

type WallpaperItem struct {
	Filename    string    `json:"filename"`
	URL         string    `json:"url"`
	SHA256      string    `json:"sha256"`
	ContentType string    `json:"contentType"`
	SizeBytes   int64     `json:"sizeBytes"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

type WallpapersHandler struct {
	dir string
}

// NewWallpapersHandler guarda los fondos en <storageDir>/wallpapers dentro del mismo volumen de Railway.
func NewWallpapersHandler(storageDir string) *WallpapersHandler {
	return &WallpapersHandler{dir: filepath.Join(storageDir, "wallpapers")}
}

func (h *WallpapersHandler) RegisterRoutes(mux *http.ServeMux, adminAuth func(http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("GET /api/v1/admin/wallpapers", adminAuth(h.handleList))
	mux.HandleFunc("POST /api/v1/admin/wallpapers", adminAuth(h.handleUpload))
	mux.HandleFunc("DELETE /api/v1/admin/wallpapers/{filename}", adminAuth(h.handleDelete))
	mux.HandleFunc("GET /public/wallpapers/{filename}", h.handlePublicServe)
}

func (h *WallpapersHandler) handleUpload(w http.ResponseWriter, r *http.Request) {
	if err := os.MkdirAll(h.dir, 0o755); err != nil {
		middleware.WriteError(w, http.StatusInternalServerError, "no se pudo preparar el directorio de wallpapers")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxWallpaperBytes+(1<<20))
	file, _, err := r.FormFile("file")
	if err != nil {
		middleware.WriteError(w, http.StatusBadRequest, "se esperaba un archivo de imagen en el campo 'file'")
		return
	}
	defer file.Close()

	// Detecta el tipo MIME real leyendo los primeros 512 bytes (no confía en la extensión)
	head := make([]byte, 512)
	nHead, err := io.ReadFull(file, head)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		middleware.WriteError(w, http.StatusBadRequest, "no se pudo leer el archivo")
		return
	}
	head = head[:nHead]
	if len(head) == 0 {
		middleware.WriteError(w, http.StatusBadRequest, "el archivo está vacío")
		return
	}

	contentType := http.DetectContentType(head)
	ext, ok := extForImageMIME(contentType)
	if !ok {
		middleware.WriteError(w, http.StatusUnsupportedMediaType,
			fmt.Sprintf("formato no soportado (%s); usa JPG, PNG o WebP", contentType))
		return
	}

	tmp, err := os.CreateTemp(h.dir, ".wp-*.tmp")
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
	reader := io.MultiReader(bytes.NewReader(head), file)
	size, err := io.Copy(io.MultiWriter(tmp, hasher), io.LimitReader(reader, maxWallpaperBytes+1))
	if err != nil {
		tmp.Close()
		middleware.WriteError(w, http.StatusInternalServerError, "error guardando imagen")
		return
	}
	if size > maxWallpaperBytes {
		tmp.Close()
		middleware.WriteError(w, http.StatusRequestEntityTooLarge, "la imagen supera el límite de 10 MB")
		return
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		middleware.WriteError(w, http.StatusInternalServerError, "error sincronizando imagen")
		return
	}
	if err := tmp.Close(); err != nil {
		middleware.WriteError(w, http.StatusInternalServerError, "error cerrando imagen")
		return
	}

	hashHex := hex.EncodeToString(hasher.Sum(nil))
	filename := hashHex + ext
	finalPath := filepath.Join(h.dir, filename)

	// Idempotente: si ya existe el mismo SHA-256, reutiliza el archivo existente
	if _, statErr := os.Stat(finalPath); statErr != nil {
		if err := os.Rename(tmpPath, finalPath); err != nil {
			middleware.WriteError(w, http.StatusInternalServerError, "no se pudo publicar el wallpaper")
			return
		}
		cleanupTmp = false
	}

	info, err := os.Stat(finalPath)
	updatedAt := time.Now().UTC()
	if err == nil {
		updatedAt = info.ModTime().UTC()
	}

	middleware.WriteJSON(w, http.StatusCreated, WallpaperItem{
		Filename:    filename,
		URL:         "/public/wallpapers/" + filename,
		SHA256:      hashHex,
		ContentType: contentType,
		SizeBytes:   size,
		UpdatedAt:   updatedAt,
	})
}

func (h *WallpapersHandler) handleList(w http.ResponseWriter, r *http.Request) {
	entries, err := os.ReadDir(h.dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			middleware.WriteJSON(w, http.StatusOK, map[string]any{"wallpapers": []WallpaperItem{}})
			return
		}
		middleware.WriteError(w, http.StatusInternalServerError, "error listando wallpapers")
		return
	}

	items := make([]WallpaperItem, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !validWallpaperName.MatchString(entry.Name()) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		name := entry.Name()
		ext := filepath.Ext(name)
		items = append(items, WallpaperItem{
			Filename:    name,
			URL:         "/public/wallpapers/" + name,
			SHA256:      strings.TrimSuffix(name, ext),
			ContentType: mimeForImageExt(ext),
			SizeBytes:   info.Size(),
			UpdatedAt:   info.ModTime().UTC(),
		})
	}

	slices.SortFunc(items, func(a, b WallpaperItem) int {
		return b.UpdatedAt.Compare(a.UpdatedAt)
	})

	middleware.WriteJSON(w, http.StatusOK, map[string]any{"wallpapers": items})
}

func (h *WallpapersHandler) handleDelete(w http.ResponseWriter, r *http.Request) {
	filename := r.PathValue("filename")
	if !validWallpaperName.MatchString(filename) {
		middleware.WriteError(w, http.StatusBadRequest, "nombre de wallpaper inválido")
		return
	}
	path := filepath.Join(h.dir, filename)
	if err := os.Remove(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			middleware.WriteError(w, http.StatusNotFound, "wallpaper no encontrado")
			return
		}
		middleware.WriteError(w, http.StatusInternalServerError, "no se pudo eliminar el wallpaper")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *WallpapersHandler) handlePublicServe(w http.ResponseWriter, r *http.Request) {
	filename := r.PathValue("filename")
	if !validWallpaperName.MatchString(filename) {
		middleware.WriteError(w, http.StatusNotFound, "wallpaper no encontrado")
		return
	}
	path := filepath.Join(h.dir, filename)
	if _, err := os.Stat(path); err != nil {
		middleware.WriteError(w, http.StatusNotFound, "wallpaper no encontrado")
		return
	}
	w.Header().Set("Content-Type", mimeForImageExt(filepath.Ext(filename)))
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	http.ServeFile(w, r, path)
}

func extForImageMIME(mime string) (string, bool) {
	switch mime {
	case "image/jpeg":
		return ".jpg", true
	case "image/png":
		return ".png", true
	case "image/webp":
		return ".webp", true
	default:
		return "", false
	}
}

func mimeForImageExt(ext string) string {
	switch strings.ToLower(ext) {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	default:
		return "application/octet-stream"
	}
}