package console

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/tercia/watcher-backend/internal/api/middleware"
	"github.com/tercia/watcher-backend/internal/apkmeta"
)

const (
	presignMaxAPKBytes       = 256 << 20
	presignMaxWallpaperBytes = 10 << 20
	apkBinaryContentType     = "application/vnd.android.package-archive"
)

var safeKeyCharRe = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)

type R2StorageClient interface {
	Enabled() bool
	PublicURL(objectKey string) string
	PresignPut(ctx context.Context, objectKey, contentType string, ttl time.Duration) (uploadURL string, publicURL string, err error)
	PutObject(ctx context.Context, objectKey, contentType string, body io.Reader, size int64) (string, error)
}

type StorageHandler struct {
	r2 R2StorageClient
}

func NewStorageHandler(r2 R2StorageClient) *StorageHandler {
	return &StorageHandler{r2: r2}
}

func (h *StorageHandler) RegisterRoutes(mux *http.ServeMux, adminAuth func(http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("POST /api/v1/admin/storage/presign-upload", adminAuth(h.handlePresignUpload))
	mux.HandleFunc("POST /api/v1/admin/storage/upload", adminAuth(h.handleFallbackUpload))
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
		// Content-Type constante firmado en R2 para evitar desajustes con file.type del navegador.
		contentType = apkBinaryContentType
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

	objectKey := buildSafeObjectKey(kind, in.Filename, ext)

	uploadURL, publicURL, err := h.r2.PresignPut(r.Context(), objectKey, contentType, 15*time.Minute)
	if err != nil {
		middleware.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}

	resp := map[string]any{
		"uploadUrl":   uploadURL,
		"objectKey":   objectKey,
		"contentType": contentType,
	}
	if publicURL != "" {
		resp["publicUrl"] = publicURL
	}
	middleware.WriteJSON(w, http.StatusOK, resp)
}

// handleFallbackUpload recibe el archivo desde la consola cuando el PUT directo
// del navegador a R2 falla (antivirus/proxy corporativo) y lo reenvía a R2 en streaming.
func (h *StorageHandler) handleFallbackUpload(w http.ResponseWriter, r *http.Request) {
	sess, _ := middleware.AdminFromContext(r.Context())
	if !sess.HasPermission("catalog.write", "") && !sess.HasPermission("content.write", "") {
		middleware.WriteError(w, http.StatusForbidden, "permiso denegado")
		return
	}
	if h.r2 == nil || !h.r2.Enabled() {
		middleware.WriteError(w, http.StatusServiceUnavailable, "Almacenamiento R2 no configurado")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, presignMaxAPKBytes+(2<<20))
	mr, err := r.MultipartReader()
	if err != nil {
		middleware.WriteError(w, http.StatusBadRequest, "se esperaba multipart/form-data")
		return
	}

	fields := map[string]string{}
	var (
		tmpPath     string
		written     int64
		actualSHA   string
		origName    string
		cleanupTmp  bool
	)
	defer func() {
		if cleanupTmp && tmpPath != "" {
			_ = os.Remove(tmpPath)
		}
	}()

	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				middleware.WriteError(w, http.StatusRequestEntityTooLarge, "archivo excede el tamaño máximo permitido")
				return
			}
			middleware.WriteError(w, http.StatusBadRequest, "formulario multipart inválido")
			return
		}

		if part.FormName() == "file" {
			if tmpPath != "" {
				part.Close()
				middleware.WriteError(w, http.StatusBadRequest, "archivo duplicado")
				return
			}
			origName = part.FileName()
			tmp, err := os.CreateTemp("", "watcher-r2-fallback-*")
			if err != nil {
				part.Close()
				middleware.WriteError(w, http.StatusInternalServerError, "no se pudo crear archivo temporal")
				return
			}
			tmpPath = tmp.Name()
			cleanupTmp = true

			hasher := sha256.New()
			n, copyErr := io.Copy(io.MultiWriter(tmp, hasher), io.LimitReader(part, presignMaxAPKBytes+1))
			closeErr := tmp.Close()
			part.Close()
			if copyErr != nil || closeErr != nil {
				middleware.WriteError(w, http.StatusInternalServerError, "error leyendo el archivo enviado")
				return
			}
			if n <= 0 || n > presignMaxAPKBytes {
				middleware.WriteError(w, http.StatusRequestEntityTooLarge, "archivo excede el límite de 256 MB")
				return
			}
			written = n
			actualSHA = strings.ToLower(hex.EncodeToString(hasher.Sum(nil)))
		} else {
			val, readErr := io.ReadAll(io.LimitReader(part, 4<<10))
			part.Close()
			if readErr != nil {
				middleware.WriteError(w, http.StatusBadRequest, "campo ilegible")
				return
			}
			fields[part.FormName()] = strings.TrimSpace(string(val))
		}
	}

	if tmpPath == "" {
		middleware.WriteError(w, http.StatusBadRequest, "falta el campo 'file'")
		return
	}

	kind := strings.ToLower(fields["kind"])
	if kind == "" {
		kind = "apk"
	}
	filename := fields["filename"]
	if filename == "" {
		filename = origName
	}
	ext := strings.ToLower(filepath.Ext(filename))

	contentType := apkBinaryContentType
	switch kind {
	case "apk":
		if ext != ".apk" {
			middleware.WriteError(w, http.StatusBadRequest, "extensión permitida para apk: .apk")
			return
		}
	case "wallpaper":
		if ext != ".png" && ext != ".jpg" && ext != ".jpeg" && ext != ".webp" {
			middleware.WriteError(w, http.StatusBadRequest, "extensión permitida para wallpaper: .png, .jpg, .jpeg, .webp")
			return
		}
		if written > presignMaxWallpaperBytes {
			middleware.WriteError(w, http.StatusRequestEntityTooLarge, "wallpaper excede límite de 10 MB")
			return
		}
		contentType = fields["contentType"]
		if contentType == "" {
			contentType = "application/octet-stream"
		}
	default:
		middleware.WriteError(w, http.StatusBadRequest, "kind debe ser 'apk' o 'wallpaper'")
		return
	}

	if expectedSHA := strings.ToLower(strings.TrimSpace(fields["expectedSha256"])); expectedSHA != "" && expectedSHA != actualSHA {
		middleware.WriteError(w, http.StatusUnprocessableEntity,
			fmt.Sprintf("SHA-256 no coincide: esperado=%s real=%s", expectedSHA, actualSHA))
		return
	}

	var meta apkmeta.Metadata
	if kind == "apk" {
		var inspectErr error
		meta, inspectErr = apkmeta.InspectFile(tmpPath)
		if inspectErr != nil {
			middleware.WriteError(w, http.StatusBadRequest, fmt.Sprintf("APK inválido: %v", inspectErr))
			return
		}
		declaredPkg := strings.TrimSpace(fields["declaredPackageName"])
		if declaredPkg != "" && declaredPkg != meta.PackageName {
			middleware.WriteError(w, http.StatusUnprocessableEntity,
				fmt.Sprintf("el packageName declarado (%s) no coincide con el del APK (%s)", declaredPkg, meta.PackageName))
			return
		}
		if declaredVCRaw := strings.TrimSpace(fields["declaredVersionCode"]); declaredVCRaw != "" {
			if declaredVC, err := strconv.ParseInt(declaredVCRaw, 10, 64); err == nil && declaredVC > 0 && meta.VersionCode > 0 && declaredVC != meta.VersionCode {
				middleware.WriteError(w, http.StatusUnprocessableEntity,
					fmt.Sprintf("el versionCode declarado (%d) no coincide con el del APK (%d)", declaredVC, meta.VersionCode))
				return
			}
		}
	}

	objectKey := buildSafeObjectKey(kind, filename, ext)
	f, err := os.Open(tmpPath)
	if err != nil {
		middleware.WriteError(w, http.StatusInternalServerError, "no se pudo reabrir archivo temporal")
		return
	}
	defer f.Close()

	if _, err := h.r2.PutObject(r.Context(), objectKey, contentType, f, written); err != nil {
		middleware.WriteError(w, http.StatusBadGateway, fmt.Sprintf("error reenviando archivo a R2: %v", err))
		return
	}

	resp := map[string]any{
		"objectKey":   objectKey,
		"contentType": contentType,
		"sha256":      actualSHA,
		"sizeBytes":   written,
		"via":         "backend_fallback",
	}
	if pub := h.r2.PublicURL(objectKey); pub != "" {
		resp["publicUrl"] = pub
	}
	if kind == "apk" {
		resp["packageName"] = meta.PackageName
		resp["versionCode"] = meta.VersionCode
		resp["versionName"] = meta.VersionName
	}
	middleware.WriteJSON(w, http.StatusCreated, resp)
}

func buildSafeObjectKey(kind, filename, ext string) string {
	base := safeKeyCharRe.ReplaceAllString(filepath.Base(strings.TrimSpace(filename)), "-")
	base = strings.Trim(base, "-.")
	if base == "" {
		base = "file" + ext
	}
	prefix := "apks"
	if kind == "wallpaper" {
		prefix = "wallpapers"
	}
	return fmt.Sprintf("%s/%d-%s", prefix, time.Now().UTC().UnixNano(), base)
}
