// Package cd implementa el flujo de Despliegue Continuo del agente WatcherMDM:
// recepción del APK firmado desde GitHub Actions y distribución pública para
// la provisión por QR y la auto-actualización de los equipos.
package cd

import (
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/tercia/watcher-backend/internal/api/middleware"
	"github.com/tercia/watcher-backend/internal/service"
)

const (
	// maxFieldBytes evita que un campo de formulario ocupe la memoria del proceso.
	maxFieldBytes = 4 << 10 // 4 KB
	// maxAPKBodyBytes acota el cuerpo completo (apk + campos).
	maxAPKBodyBytes = 512<<20 + (1 << 20)
	apkMediaType    = "application/vnd.android.package-archive"
)

type Handler struct {
	token  string
	apkDir string
	svc    *service.CDService
	logger *slog.Logger
}

// NewHandler. token vacío => el endpoint CD responde 503 (CD deshabilitado).
func NewHandler(token, apkDir string, svc *service.CDService, logger *slog.Logger) *Handler {
	if logger == nil {
		logger = slog.Default()
	}
	return &Handler{token: token, apkDir: apkDir, svc: svc, logger: logger}
}

func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/cd/watcher-agent", h.handlePublish)
	mux.HandleFunc("GET /public/watcher-latest.apk", h.handleLatestAPK)
	mux.HandleFunc("GET /public/watcher-latest.json", h.handleLatestJSON)
}

// handlePublish recibe el APK firmado del CI (multipart/form-data).
func (h *Handler) handlePublish(w http.ResponseWriter, r *http.Request) {
	if strings.TrimSpace(h.token) == "" {
		middleware.WriteError(w, http.StatusServiceUnavailable,
			"CD no configurado: falta la variable de entorno WATCHER_CD_TOKEN")
		return
	}
	if !h.authorized(r) {
		middleware.WriteError(w, http.StatusUnauthorized, "token de CD inválido")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxAPKBodyBytes)
	mr, err := r.MultipartReader()
	if err != nil {
		middleware.WriteError(w, http.StatusBadRequest, "se esperaba multipart/form-data")
		return
	}

	var (
		staged *service.StagedAPK
		meta   service.PublishMeta
		fields = map[string]string{}
	)
	defer func() {
		if staged != nil {
			h.svc.Discard(staged)
		}
	}()

	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			middleware.WriteError(w, http.StatusBadRequest, "formulario inválido")
			return
		}

		switch part.FormName() {
		case "apk":
			if staged != nil {
				middleware.WriteError(w, http.StatusBadRequest, "archivo apk duplicado")
				return
			}
			if staged, err = h.svc.StageAPK(part); err != nil {
				h.logger.Error("cd_stage_failed", "error", err)
				middleware.WriteError(w, http.StatusInternalServerError, "no se pudo guardar el apk")
				return
			}
		default:
			val, err := io.ReadAll(io.LimitReader(part, maxFieldBytes))
			if err != nil {
				middleware.WriteError(w, http.StatusBadRequest, "campo ilegible")
				return
			}
			fields[part.FormName()] = strings.TrimSpace(string(val))
		}
		part.Close()
	}

	if staged == nil {
		middleware.WriteError(w, http.StatusBadRequest, "falta el archivo apk (campo 'apk')")
		return
	}

	meta.VersionName = fields["versionName"]
	meta.SHA256 = fields["sha256"]
	meta.DeployGroup = fields["deployGroup"]

	if meta.VersionCode, err = strconv.ParseInt(fields["versionCode"], 10, 64); err != nil {
		middleware.WriteError(w, http.StatusBadRequest, "versionCode inválido")
		return
	}
	if minSDKRaw := fields["minSdk"]; minSDKRaw != "" {
		if meta.MinSDK, err = strconv.Atoi(minSDKRaw); err != nil {
			middleware.WriteError(w, http.StatusBadRequest, "minSdk inválido")
			return
		}
	}

	res, err := h.svc.Publish(r.Context(), staged, meta)
	if err != nil {
		status, msg := mapPublishError(err)
		if status >= 500 {
			h.logger.Error("cd_publish_failed", "error", err)
		}
		middleware.WriteError(w, status, msg)
		return
	}
	staged = nil // ya no hay nada que limpiar

	h.logger.Info("cd_published",
		"version", res.VersionName, "versionCode", res.VersionCode,
		"sha256", res.SHA256, "group", res.DeployGroup, "queued", res.QueuedUpdates)
	middleware.WriteJSON(w, http.StatusOK, res)
}

// handleLatestAPK es PÚBLICO: lo consume el asistente de aprovisionamiento QR de
// Android (sin credenciales) y el propio agente durante la auto-actualización.
// http.ServeFile aporta soporte de Range, If-Modified-Since e If-Range.
func (h *Handler) handleLatestAPK(w http.ResponseWriter, r *http.Request) {
	path := filepath.Join(h.apkDir, "watcher-latest.apk")
	if _, err := os.Stat(path); err != nil {
		middleware.WriteError(w, http.StatusNotFound, "aún no hay ningún APK publicado")
		return
	}
	// ServeFile solo fija Content-Type si aún no está definido.
	w.Header().Set("Content-Type", apkMediaType)
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeFile(w, r, path)
}

// handleLatestJSON es PÚBLICO: metadatos del último APK publicado.
func (h *Handler) handleLatestJSON(w http.ResponseWriter, r *http.Request) {
	path := filepath.Join(h.apkDir, "watcher-latest.json")
	data, err := os.ReadFile(path)
	if err != nil {
		middleware.WriteError(w, http.StatusNotFound, "aún no hay ningún APK publicado")
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// authorized compara el bearer token en tiempo constante.
func (h *Handler) authorized(r *http.Request) bool {
	auth := r.Header.Get("Authorization")
	const prefix = "Bearer "
	if len(auth) <= len(prefix) || !strings.EqualFold(auth[:len(prefix)], prefix) {
		return false
	}
	provided := strings.TrimSpace(auth[len(prefix):])
	want := strings.TrimSpace(h.token)
	if provided == "" || want == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(provided), []byte(want)) == 1
}

func mapPublishError(err error) (int, string) {
	switch {
	case errors.Is(err, service.ErrNoAPK), errors.Is(err, service.ErrInvalidMeta):
		return http.StatusBadRequest, err.Error()
	case errors.Is(err, service.ErrChecksumMismatch):
		return http.StatusUnprocessableEntity, err.Error()
	case errors.Is(err, service.ErrGroupNotFound):
		return http.StatusUnprocessableEntity, err.Error()
	default:
		return http.StatusInternalServerError, fmt.Sprintf("error publicando el apk: %v", err)
	}
}
