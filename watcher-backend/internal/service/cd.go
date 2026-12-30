package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/tercia/watcher-backend/internal/domain"
	"github.com/tercia/watcher-backend/internal/storage"
	"github.com/tercia/watcher-backend/internal/store"
)

// WatcherPackage es el applicationId del agente Android en el catálogo.
const WatcherPackage = "com.tercia.watchermdm"

const (
	// maxAPKBytes protege el endpoint CD de subidas descaradamente grandes (~512 MB).
	maxAPKBytes = 512 << 20
	// activeUpdateWindow define qué se considera un dispositivo "activo" para encolar
	// órdenes de actualización automática.
	activeUpdateWindow = 7 * 24 * time.Hour
	// updateCommandTTL caducidad de las órdenes de actualización no entregadas.
	updateCommandTTL   = 72 * time.Hour
	defaultDeployGroup = "Piloto"
	defaultMinSDK      = 26

	CDLatestAPKKey  = "cd/watcher-latest.apk"
	CDLatestJSONKey = "cd/watcher-latest.json"
	cdAPKMediaType  = "application/vnd.android.package-archive"
)

// CDObjectStore abstrae R2 para pruebas unitarias y streaming del último agente.
type CDObjectStore interface {
	Enabled() bool
	PutObject(ctx context.Context, objectKey, contentType string, body io.Reader, size int64) (string, error)
	GetObject(ctx context.Context, objectKey, rangeHeader, ifNoneMatch string) (*storage.ObjectStream, error)
}

var (
	ErrNoAPK            = errors.New("falta el archivo apk")
	ErrInvalidMeta      = errors.New("metadatos de publicación inválidos")
	ErrChecksumMismatch = errors.New("el SHA-256 calculado no coincide con el declarado")
	ErrGroupNotFound    = errors.New("grupo de despliegue no encontrado")
)

// CatalogStore es la parte de store.Store que necesita el flujo de CD.
// Permite probar el servicio sin base de datos.
type CatalogStore interface {
	UpsertApplication(ctx context.Context, pkg, title, source string) (string, error)
	UpsertApplicationVersion(ctx context.Context, appID string, versionCode int64, versionName string, minSdk int, files json.RawMessage) (string, error)
	GroupExistsByName(ctx context.Context, name string) (bool, error)
	UpdatePilotTargetAgentVersion(ctx context.Context, versionCode int64, versionName, sha256 string) error
	ListWatcherUpdateCandidates(ctx context.Context, groupName, pkg string, activeWithin time.Duration) ([]store.UpdateCandidate, error)
	EnqueueCommandBatch(ctx context.Context, kind, label string, deviceIDs []string, payload json.RawMessage, ttl time.Duration) (int, error)
}

// UpdateNotifier despierta dispositivos conectados al canal Doorbell SSE.
type UpdateNotifier interface {
	WakeDevice(deviceID, reason string) bool
}

type CDService struct {
	store             CatalogStore
	apkDir            string
	notifier          UpdateNotifier
	r2                CDObjectStore
	signatureChecksum string
	logger            *slog.Logger
	// canaryGroup es el grupo al que se desvían las órdenes update_watcher
	// automáticas (env CANARY_GROUP_ID). Evita desplegar a toda la flota antes
	// de una promoción manual. Es configuración POR INSTANCIA (no una variable
	// global) para que los tests no filtren estado entre sí.
	canaryGroup string
}

func NewCDService(st CatalogStore, apkDir string, logger *slog.Logger) *CDService {
	if logger == nil {
		logger = slog.Default()
	}
	return &CDService{store: st, apkDir: apkDir, logger: logger}
}

func (s *CDService) WithNotifier(n UpdateNotifier) *CDService {
	s.notifier = n
	return s
}

func (s *CDService) WithR2(r2 CDObjectStore) *CDService {
	s.r2 = r2
	return s
}

func (s *CDService) WithSignatureChecksum(sig string) *CDService {
	s.signatureChecksum = strings.TrimSpace(sig)
	return s
}

// WithCanaryGroup configura el grupo canario de esta instancia del servicio
// (sustituye al antiguo global SetCanaryGroup). Un id vacío desactiva el
// desvío canario.
func (s *CDService) WithCanaryGroup(id string) *CDService {
	s.canaryGroup = strings.TrimSpace(id)
	return s
}

// StagedAPK es un APK ya volcado en APKStorageDir, pendiente de publicación.
type StagedAPK struct {
	Path   string
	SHA256 string
	Size   int64
}

type LatestReleaseMeta struct {
	Package           string `json:"package"`
	VersionCode       int64  `json:"versionCode"`
	VersionName       string `json:"versionName"`
	SHA256            string `json:"sha256"`
	SignatureChecksum string `json:"signatureChecksum,omitempty"`
	SizeBytes         int64  `json:"sizeBytes,omitempty"`
	MinSDK            int    `json:"minSdk,omitempty"`
	URL               string `json:"url,omitempty"`
	PublishedAt       string `json:"publishedAt,omitempty"`
}

// GetLatestReleaseMeta lee los metadatos de la última versión publicada desde R2 o disco local.
func (s *CDService) GetLatestReleaseMeta(ctx context.Context) (LatestReleaseMeta, error) {
	var raw []byte
	if s.r2 != nil && s.r2.Enabled() {
		obj, err := s.r2.GetObject(ctx, CDLatestJSONKey, "", "")
		if err == nil {
			defer obj.Body.Close()
			raw, err = io.ReadAll(io.LimitReader(obj.Body, 64<<10))
			if err != nil {
				return LatestReleaseMeta{}, fmt.Errorf("leyendo watcher-latest.json de R2: %w", err)
			}
		} else if !errors.Is(err, storage.ErrNotFound) {
			return LatestReleaseMeta{}, fmt.Errorf("consultando watcher-latest.json en R2: %w", err)
		}
	}
	if len(raw) == 0 {
		localPath := filepath.Join(s.apkDir, "watcher-latest.json")
		if data, err := os.ReadFile(localPath); err == nil {
			raw = data
		}
	}
	if len(raw) > 0 {
		var meta LatestReleaseMeta
		if err := json.Unmarshal(raw, &meta); err != nil {
			return LatestReleaseMeta{}, fmt.Errorf("metadatos watcher-latest.json inválidos: %w", err)
		}
		if meta.SignatureChecksum == "" && s.signatureChecksum != "" {
			meta.SignatureChecksum = s.signatureChecksum
		}
		if meta.VersionCode > 0 {
			return meta, nil
		}
	}
	if provider, ok := s.store.(interface {
		GetLatestWatcherCatalogVersion(ctx context.Context) (int64, string, string, error)
	}); ok {
		vc, vn, sha, err := provider.GetLatestWatcherCatalogVersion(ctx)
		if err == nil && vc > 0 {
			return LatestReleaseMeta{
				Package:           WatcherPackage,
				VersionCode:       vc,
				VersionName:       vn,
				SHA256:            sha,
				SignatureChecksum: s.signatureChecksum,
				URL:               "/public/watcher-latest.apk",
			}, nil
		}
	}
	return LatestReleaseMeta{}, fmt.Errorf("%w: aún no hay ningún APK de WatcherMDM publicado", domain.ErrNotFound)
}

// PublishMeta son los campos del formulario CD (además del propio archivo).
type PublishMeta struct {
	VersionCode       int64
	VersionName       string
	SHA256            string // hash declarado por el emisor (CI)
	SignatureChecksum string // hash Base64URL del certificado de firma
	MinSDK            int
	DeployGroup       string
}

// PublishResult es la respuesta JSON del endpoint CD.
type PublishResult struct {
	Package           string `json:"package"`
	VersionCode       int64  `json:"versionCode"`
	VersionName       string `json:"versionName"`
	SHA256            string `json:"sha256"`
	SignatureChecksum string `json:"signatureChecksum,omitempty"`
	SizeBytes         int64  `json:"sizeBytes"`
	APKFile           string `json:"apkFile"`
	DeployGroup       string `json:"deployGroup,omitempty"`
	QueuedUpdates     int    `json:"queuedUpdates"`
	ActiveDevices     int    `json:"activeDevices"`
}

var versionNamePattern = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z._-]{0,63}$`)

// StageAPK vuelca el stream a un archivo temporal en APKStorageDir (o os.TempDir
// si el directorio local no es escribible pero R2 está activo) calculando su SHA-256.
func (s *CDService) StageAPK(r io.Reader) (*StagedAPK, error) {
	stageDir := s.apkDir
	if err := os.MkdirAll(stageDir, 0o755); err != nil {
		if s.r2 != nil && s.r2.Enabled() {
			stageDir = os.TempDir()
		} else {
			return nil, fmt.Errorf("creando APKStorageDir: %w", err)
		}
	}
	f, err := os.CreateTemp(stageDir, ".upload-*.apk.part")
	if err != nil && s.r2 != nil && s.r2.Enabled() && stageDir != os.TempDir() {
		f, err = os.CreateTemp(os.TempDir(), ".upload-*.apk.part")
	}
	if err != nil {
		return nil, fmt.Errorf("creando archivo temporal: %w", err)
	}
	tmpPath := f.Name()

	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(r, maxAPKBytes+1))
	if err != nil {
		f.Close()
		os.Remove(tmpPath)
		return nil, fmt.Errorf("guardando apk: %w", err)
	}
	if n > maxAPKBytes {
		f.Close()
		os.Remove(tmpPath)
		return nil, fmt.Errorf("apk supera el máximo de %d bytes", maxAPKBytes)
	}
	if err := f.Sync(); err != nil {
		f.Close()
		os.Remove(tmpPath)
		return nil, fmt.Errorf("sincronizando apk: %w", err)
	}
	if err := f.Close(); err != nil {
		os.Remove(tmpPath)
		return nil, fmt.Errorf("cerrando apk: %w", err)
	}
	return &StagedAPK{Path: tmpPath, SHA256: hex.EncodeToString(h.Sum(nil)), Size: n}, nil
}

// Discard limpia un staging que no llegó a publicarse.
func (s *CDService) Discard(staged *StagedAPK) {
	if staged != nil && staged.Path != "" {
		_ = os.Remove(staged.Path)
	}
}

// Publish valida, publica de forma atómica y registra la versión en el catálogo.
func (s *CDService) Publish(ctx context.Context, staged *StagedAPK, meta PublishMeta) (*PublishResult, error) {
	if staged == nil || staged.Path == "" {
		return nil, ErrNoAPK
	}
	if meta.MinSDK == 0 {
		meta.MinSDK = defaultMinSDK
	}
	if err := validateMeta(meta); err != nil {
		return nil, err
	}
	if !strings.EqualFold(staged.SHA256, strings.TrimSpace(meta.SHA256)) {
		return nil, fmt.Errorf("%w: declarado=%s real=%s", ErrChecksumMismatch, meta.SHA256, staged.SHA256)
	}

	// El grupo se resuelve ANTES de tocar los archivos publicados.
	deployGroup, err := s.resolveDeployGroup(ctx, meta.DeployGroup)
	if err != nil {
		return nil, err
	}

	finalName := fmt.Sprintf("watcher-mdm-v%s.apk", meta.VersionName)
	sigChecksum := strings.TrimSpace(meta.SignatureChecksum)
	if sigChecksum == "" {
		sigChecksum = s.signatureChecksum
	}

	jsonDoc := map[string]any{
		"package":     WatcherPackage,
		"versionCode": meta.VersionCode,
		"versionName": meta.VersionName,
		"sha256":      strings.ToLower(staged.SHA256),
		"sizeBytes":   staged.Size,
		"minSdk":      meta.MinSDK,
		"url":         "/public/watcher-latest.apk",
		"publishedAt": time.Now().UTC().Format(time.RFC3339),
	}
	if sigChecksum != "" {
		jsonDoc["signatureChecksum"] = sigChecksum
	}

	r2Enabled := s.r2 != nil && s.r2.Enabled()
	if r2Enabled {
		if err := s.publishToR2(ctx, staged.Path, staged.Size, finalName, jsonDoc); err != nil {
			return nil, err
		}
	}

	// Publicación en volumen local (obligatoria si R2 no está activo; respaldo best-effort si R2 ya publicó).
	if err := s.publishLocal(staged, finalName, jsonDoc); err != nil {
		if !r2Enabled {
			return nil, err
		}
		s.logger.Warn("cd_local_mirror_skipped", "error", err)
		_ = os.Remove(staged.Path)
		staged.Path = ""
	}

	// 4) Catálogo en NeonDB: aplicación + versión (esquema de migrations/)
	appID, err := s.store.UpsertApplication(ctx, WatcherPackage, "Watcher MDM", "pack")
	if err != nil {
		return nil, err
	}
	files, err := json.Marshal([]map[string]any{{
		"abi":    "universal",
		"url":    "/public/watcher-latest.apk",
		"sha256": strings.ToLower(staged.SHA256),
		"size":   staged.Size,
	}})
	if err != nil {
		return nil, err
	}
	if _, err := s.store.UpsertApplicationVersion(ctx, appID, meta.VersionCode, meta.VersionName, meta.MinSDK, files); err != nil {
		return nil, err
	}

	res := &PublishResult{
		Package:           WatcherPackage,
		VersionCode:       meta.VersionCode,
		VersionName:       meta.VersionName,
		SHA256:            strings.ToLower(staged.SHA256),
		SignatureChecksum: sigChecksum,
		SizeBytes:         staged.Size,
		APKFile:           finalName,
		DeployGroup:       deployGroup,
	}

	// 5) Despliegue por estado deseado: solo el canal Piloto recibe la nueva versión objetivo
	if deployGroup == "" {
		return res, nil
	}

	if err := s.store.UpdatePilotTargetAgentVersion(ctx, meta.VersionCode, meta.VersionName, strings.ToLower(staged.SHA256)); err != nil {
		return res, err
	}

	// Si está configurado un grupo canario, desviar las órdenes automáticas allí
	// en lugar del grupo solicitado. El resultado sigue reportando el grupo original.
	targetGroup := deployGroup
	if s.canaryGroup != "" {
		targetGroup = s.canaryGroup
	}

	candidates, err := s.store.ListWatcherUpdateCandidates(ctx, targetGroup, WatcherPackage, activeUpdateWindow)
	if err != nil {
		return res, err
	}
	res.ActiveDevices = len(candidates)

	ids := make([]string, 0, len(candidates))
	for _, c := range candidates {
		if needsUpdate(c.WatcherVersion, c.VersionCode, meta) {
			ids = append(ids, c.DeviceID)
		}
	}
	if len(ids) == 0 {
		return res, nil
	}

	payload, err := json.Marshal(map[string]any{
		"path":        "/public/watcher-latest.apk",
		"sha256":      strings.ToLower(staged.SHA256),
		"versionCode": meta.VersionCode,
		"versionName": meta.VersionName,
	})
	if err != nil {
		return res, err
	}
	queued, err := s.store.EnqueueCommandBatch(ctx, "update_watcher",
		fmt.Sprintf("WatcherMDM %s", meta.VersionName), ids, payload, updateCommandTTL)
	if err != nil {
		return res, err
	}
	res.QueuedUpdates = queued
	res.DeployGroup = targetGroup

	woken := 0
	if s.notifier != nil {
		for _, id := range ids {
			if s.notifier.WakeDevice(id, "update_watcher") {
				woken++
			}
		}
	}
	s.logger.Info("cd_update_enqueued", "group", targetGroup, "queued", queued, "active", len(candidates), "woken", woken)
	return res, nil
}

func (s *CDService) publishToR2(ctx context.Context, srcPath string, size int64, finalName string, jsonDoc map[string]any) error {
	versionedKey := "cd/" + finalName
	for _, key := range []string{versionedKey, CDLatestAPKKey} {
		f, err := os.Open(srcPath)
		if err != nil {
			return fmt.Errorf("abriendo apk para R2: %w", err)
		}
		_, putErr := s.r2.PutObject(ctx, key, cdAPKMediaType, f, size)
		f.Close()
		if putErr != nil {
			return fmt.Errorf("publicando %s en R2: %w", key, putErr)
		}
	}

	raw, err := json.MarshalIndent(jsonDoc, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	if _, err := s.r2.PutObject(ctx, CDLatestJSONKey, "application/json; charset=utf-8", bytes.NewReader(raw), int64(len(raw))); err != nil {
		return fmt.Errorf("publicando watcher-latest.json en R2: %w", err)
	}
	return nil
}

func (s *CDService) publishLocal(staged *StagedAPK, finalName string, jsonDoc map[string]any) error {
	if err := os.MkdirAll(s.apkDir, 0o755); err != nil {
		return err
	}
	finalPath := filepath.Join(s.apkDir, finalName)
	if err := os.Rename(staged.Path, finalPath); err != nil {
		if err := copyFileAtomic(staged.Path, finalPath); err != nil {
			return fmt.Errorf("publicando %s: %w", finalName, err)
		}
		_ = os.Remove(staged.Path)
	}
	staged.Path = ""

	latestPath := filepath.Join(s.apkDir, "watcher-latest.apk")
	if err := copyFileAtomic(finalPath, latestPath); err != nil {
		return err
	}
	return writeJSONAtomic(filepath.Join(s.apkDir, "watcher-latest.json"), jsonDoc)
}

func validateMeta(meta PublishMeta) error {
	if !versionNamePattern.MatchString(meta.VersionName) {
		return fmt.Errorf("%w: versionName inválido %q", ErrInvalidMeta, meta.VersionName)
	}
	if meta.VersionCode < 1 {
		return fmt.Errorf("%w: versionCode debe ser >= 1", ErrInvalidMeta)
	}
	hash := strings.ToLower(strings.TrimSpace(meta.SHA256))
	if len(hash) != 64 {
		return fmt.Errorf("%w: sha256 debe tener 64 caracteres hexadecimales", ErrInvalidMeta)
	}
	if _, err := hex.DecodeString(hash); err != nil {
		return fmt.Errorf("%w: sha256 no es hexadecimal", ErrInvalidMeta)
	}
	if meta.MinSDK < 1 || meta.MinSDK > 100 {
		return fmt.Errorf("%w: minSdk fuera de rango", ErrInvalidMeta)
	}
	return nil
}

// resolveDeployGroup decide a qué grupo se encolan las órdenes:
//   - "off"/"none"/"false" explícito => no despliega
//   - vacío => grupo "Piloto" si existe (si no, no despliega)
//   - otro nombre => debe existir
func (s *CDService) resolveDeployGroup(ctx context.Context, requested string) (string, error) {
	g := strings.TrimSpace(requested)
	explicit := g != ""
	if !explicit {
		g = defaultDeployGroup
	}
	switch strings.ToLower(g) {
	case "off", "none", "false", "skip":
		return "", nil
	}
	exists, err := s.store.GroupExistsByName(ctx, g)
	if err != nil {
		return "", err
	}
	if !exists {
		if explicit {
			return "", fmt.Errorf("%w: %q", ErrGroupNotFound, g)
		}
		return "", nil
	}
	return g, nil
}

// needsUpdate decide si un equipo debe recibir la orden de actualización.
// Prioriza el versionCode de device_apps; si no reportó, compara watcher_version.
// Sin ninguna versión conocida se asume desactualizado (el agente verifica el hash
// antes de instalar, así que reintentar es seguro).
func needsUpdate(watcherVersion string, versionCode int64, meta PublishMeta) bool {
	if versionCode > 0 {
		return versionCode < meta.VersionCode
	}
	if strings.TrimSpace(watcherVersion) == "" {
		return true
	}
	return compareVersionNames(watcherVersion, meta.VersionName) < 0
}

// compareVersionNames compara versiones tipo "1.2.3" / "1.2.3-rc1".
// Devuelve -1, 0 o 1.
func compareVersionNames(a, b string) int {
	pa := strings.FieldsFunc(a, func(r rune) bool { return r == '.' || r == '-' || r == '_' || r == '+' })
	pb := strings.FieldsFunc(b, func(r rune) bool { return r == '.' || r == '-' || r == '_' || r == '+' })
	for i := 0; i < len(pa) || i < len(pb); i++ {
		if i >= len(pa) {
			// a terminó: si b sigue con una parte numérica, b es mayor;
			// si sigue con un sufijo (rc, beta), b es una preversión => menor.
			if _, err := strconv.Atoi(pb[i]); err == nil {
				return -1
			}
			return 1
		}
		if i >= len(pb) {
			if _, err := strconv.Atoi(pa[i]); err == nil {
				return 1
			}
			return -1
		}
		ai, aNum := strconv.Atoi(pa[i])
		bi, bNum := strconv.Atoi(pb[i])
		switch {
		case aNum == nil && bNum == nil:
			if ai < bi {
				return -1
			}
			if ai > bi {
				return 1
			}
		case aNum == nil:
			return 1 // la parte numérica gana a la no numérica
		case bNum == nil:
			return -1
		default:
			if c := strings.Compare(pa[i], pb[i]); c != 0 {
				return c
			}
		}
	}
	return 0
}

func copyFileAtomic(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("abriendo %s: %w", src, err)
	}
	defer in.Close()

	tmp := dst + ".tmp"
	out, err := os.Create(tmp)
	if err != nil {
		return fmt.Errorf("creando %s: %w", tmp, err)
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return fmt.Errorf("copiando a %s: %w", tmp, err)
	}
	if err := out.Sync(); err != nil {
		out.Close()
		os.Remove(tmp)
		return fmt.Errorf("sincronizando %s: %w", tmp, err)
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("publicando %s: %w", dst, err)
	}
	return nil
}

func writeJSONAtomic(path string, doc any) error {
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("escribiendo %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("publicando %s: %w", path, err)
	}
	return nil
}
