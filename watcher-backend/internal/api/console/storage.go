package console

import (
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/tercia/watcher-backend/internal/api/middleware"
	"github.com/tercia/watcher-backend/internal/storage"
)

const (
	presignMaxAPKBytes       = 256 << 20
	presignMaxWallpaperBytes = 10 << 20
)

var safeKeyCharRe = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)

type StorageHandler struct {
	r2 *storage.R2Client
}

func NewStorageHandler(r2 *storage.R2Client) *StorageHandler {
	return &StorageHandler{r2: r2}
}

func (h *StorageHandler) RegisterRoutes(mux *http.ServeMux, adminAuth func(http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("POST /api/v1/admin/storage/presign-upload", adminAuth(h.handlePresignUpload))
}

type presignUploadRequest struct {
	Kind        string `json:"kind"` // "apk" | "wallpaper"
	Filename    string `json:"filename"`
	ContentType string `json:"contentType"`
	SizeBytes   int64  `json:"sizeBytes"`
}

func (h *StorageHandler) handlePresignUpload(w http.ResponseWriter, r *http.Request) {
	sess, _ := middleware.AdminFromContext(r.Context())
	if !sess.HasPermission("catalog.write", "") && !sess.HasPermission("content.write", "") {
		middleware.WriteError(w, http.StatusForbidden, "permiso denegado")
		return
	}
	if h.r2 == nil || !h.r2.Enabled() {
		middleware.WriteError(w, http.StatusServiceUnavailable, "Almacenamiento R2 no configurado")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	var in presignUploadRequest
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		middleware.WriteError(w, http.StatusBadRequest, "json inválido")
		return
	}

	kind := strings.ToLower(strings.TrimSpace(in.Kind))
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(in.Filename)))
	contentType := strings.TrimSpace(in.ContentType)

	switch kind {
	case "apk":
		if ext != ".apk" {
			middleware.WriteError(w, http.StatusBadRequest, "extensión permitida para apk: .apk")
			return
		}
		if in.SizeBytes <= 0 || in.SizeBytes > presignMaxAPKBytes {
			middleware.WriteError(w, http.StatusBadRequest, "tamaño de apk inválido (máx 256 MB)")
			return
		}
		if contentType == "" {
			contentType = "application/vnd.android.package-archive"
		}
	case "wallpaper":
		if ext != ".png" && ext != ".jpg" && ext != ".jpeg" && ext != ".webp" {
			middleware.WriteError(w, http.StatusBadRequest, "extensión permitida para wallpaper: .png, .jpg, .jpeg, .webp")
			return
		}
		if in.SizeBytes <= 0 || in.SizeBytes > presignMaxWallpaperBytes {
			middleware.WriteError(w, http.StatusBadRequest, "tamaño de wallpaper inválido (máx 10 MB)")
			return
		}
		if contentType == "" {
			contentType = "application/octet-stream"
		}
	default:
		middleware.WriteError(w, http.StatusBadRequest, "kind debe ser 'apk' o 'wallpaper'")
		return
	}

	base := safeKeyCharRe.ReplaceAllString(filepath.Base(strings.TrimSpace(in.Filename)), "-")
	base = strings.Trim(base, "-.")
	if base == "" {
		base = "file" + ext
	}
	prefix := "apks"
	if kind == "wallpaper" {
		prefix = "wallpapers"
	}
	objectKey := fmt.Sprintf("%s/%d-%s", prefix, time.Now().UTC().UnixNano(), base)

	uploadURL, publicURL, err := h.r2.PresignPut(r.Context(), objectKey, contentType, 15*time.Minute)
	if err != nil {
		middleware.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}

	resp := map[string]any{
		"uploadUrl": uploadURL,
		"objectKey": objectKey,
	}
	if publicURL != "" {
		resp["publicUrl"] = publicURL
	}
	middleware.WriteJSON(w, http.StatusOK, resp)
}
