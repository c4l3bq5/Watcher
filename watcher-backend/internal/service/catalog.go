package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/tercia/watcher-backend/internal/apkmeta"
	"github.com/tercia/watcher-backend/internal/domain"
	"github.com/tercia/watcher-backend/internal/doorbell"
	"github.com/tercia/watcher-backend/internal/storage"
	"github.com/tercia/watcher-backend/internal/store"
)

var (
	packageNameRe = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_]*(\.[a-zA-Z0-9_]+)+$`)
	metaTagRe     = regexp.MustCompile(`(?is)<meta[^>]+(?:property|name)=["']([^"']+)["'][^>]+content=["']([^"']*)["']`)
	metaTagRevRe  = regexp.MustCompile(`(?is)<meta[^>]+content=["']([^"']*)["'][^>]+(?:property|name)=["']([^"']+)["']`)
	playIDRe      = regexp.MustCompile(`/store/apps/details\?id=([a-zA-Z0-9_.]+)`)
	titleTagRe    = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
)

type CatalogService struct {
	store      *store.Store
	auth       *AdminAuthService
	hub        *doorbell.Hub
	r2         *storage.R2Client
	httpClient *http.Client
}

func NewCatalogService(st *store.Store, authSvc *AdminAuthService, hub *doorbell.Hub) *CatalogService {
	return &CatalogService{
		store: st,
		auth:  authSvc,
		hub:   hub,
		httpClient: &http.Client{
			Timeout: 6 * time.Second,
		},
	}
}

func (s *CatalogService) WithR2(r2 *storage.R2Client) *CatalogService {
	s.r2 = r2
	return s
}

func (s *CatalogService) ListApps(ctx context.Context, sess domain.AdminSession) ([]domain.CatalogApp, error) {
	if err := s.auth.Authorize(ctx, sess, "catalog.read", ""); err != nil {
		return nil, err
	}
	return s.store.ListCatalogApps(ctx)
}

func (s *CatalogService) RegisterCustomAPK(ctx context.Context, sess domain.AdminSession, in domain.CreateCustomAPKInput, ip string) (domain.CatalogApp, error) {
	if err := s.auth.Authorize(ctx, sess, "catalog.write", ""); err != nil {
		return domain.CatalogApp{}, err
	}

	in.ObjectKey = strings.TrimSpace(in.ObjectKey)
	in.PackageName = strings.TrimSpace(in.PackageName)
	in.Title = strings.TrimSpace(in.Title)
	in.VersionName = strings.TrimSpace(in.VersionName)
	in.ExternalURL = strings.TrimSpace(in.ExternalURL)

	if in.ObjectKey != "" && s.r2 != nil && s.r2.Enabled() {
		// Si hay archivo .apk en R2, los metadatos reales del manifiesto siempre tienen prioridad.
		meta, shaHex, sizeBytes, err := s.inspectAPKInR2(ctx, in.ObjectKey)
		if err != nil {
			return domain.CatalogApp{}, fmt.Errorf("%w: no se pudo inspeccionar el APK en R2: %v", domain.ErrBadInput, err)
		}
		ApplyExtractedAPKMetadata(&in, meta, shaHex, sizeBytes)
	}

	if err := ValidateCustomAPKInput(&in); err != nil {
		return domain.CatalogApp{}, err
	}

	pkg := in.PackageName
	title := in.Title

	var id string
	err := s.store.InTx(ctx, func(tx *store.Store) error {
		var err error
		id, err = tx.UpsertCustomAPKApp(ctx, in, sess.User.ID)
		if err != nil {
			return err
		}
		return tx.InsertAdminAudit(ctx, sess.User, "register_custom_apk", id, ip, map[string]any{
			"packageName": pkg,
			"title":       title,
			"versionName": in.VersionName,
			"versionCode": in.VersionCode,
		})
	})
	if err != nil {
		return domain.CatalogApp{}, err
	}
	return s.store.GetCatalogApp(ctx, id)
}

var timestampPrefixRe = regexp.MustCompile(`^[0-9]{10,}-`)

// ApplyExtractedAPKMetadata sobrescribe los metadatos del input con los extraídos del APK real.
// Si title llega vacío, usa el nombre del archivo sin extensión o el packageName.
func ApplyExtractedAPKMetadata(in *domain.CreateCustomAPKInput, meta apkmeta.Metadata, shaHex string, sizeBytes int64) {
	if meta.PackageName != "" {
		in.PackageName = meta.PackageName
	}
	if meta.VersionName != "" {
		in.VersionName = meta.VersionName
	}
	if meta.VersionCode > 0 {
		in.VersionCode = meta.VersionCode
	}
	if shaHex != "" {
		in.SHA256 = strings.ToLower(shaHex)
	}
	if sizeBytes > 0 {
		in.SizeBytes = sizeBytes
	}
	if strings.TrimSpace(in.Title) == "" {
		if in.ObjectKey != "" {
			base := filepath.Base(in.ObjectKey)
			base = timestampPrefixRe.ReplaceAllString(base, "")
			base = strings.TrimSuffix(base, filepath.Ext(base))
			if strings.TrimSpace(base) != "" {
				in.Title = strings.TrimSpace(base)
			}
		}
		if strings.TrimSpace(in.Title) == "" {
			in.Title = in.PackageName
		}
	}
}

// ValidateCustomAPKInput exige packageName y versionName solo cuando se registra por URL externa (sin objectKey).
func ValidateCustomAPKInput(in *domain.CreateCustomAPKInput) error {
	in.PackageName = strings.TrimSpace(in.PackageName)
	in.Title = strings.TrimSpace(in.Title)
	in.VersionName = strings.TrimSpace(in.VersionName)
	in.ObjectKey = strings.TrimSpace(in.ObjectKey)

	if in.ObjectKey != "" {
		if in.PackageName == "" || !packageNameRe.MatchString(in.PackageName) {
			return fmt.Errorf("%w: packageName inválido (%q)", domain.ErrBadInput, in.PackageName)
		}
		if in.Title == "" {
			in.Title = in.PackageName
		}
		return nil
	}

	if in.PackageName == "" || in.Title == "" {
		return fmt.Errorf("%w: packageName y title requeridos", domain.ErrBadInput)
	}
	if in.PackageName == "com.empresa.app" || !packageNameRe.MatchString(in.PackageName) {
		return fmt.Errorf("%w: packageName inválido (%q)", domain.ErrBadInput, in.PackageName)
	}
	if !strings.HasPrefix(in.ExternalURL, "/public/apks/") && in.VersionName == "" {
		return fmt.Errorf("%w: versionName requerido para URL externa", domain.ErrBadInput)
	}
	return nil
}

func (s *CatalogService) inspectAPKInR2(ctx context.Context, objectKey string) (apkmeta.Metadata, string, int64, error) {
	stream, err := s.r2.GetObject(ctx, objectKey, "", "")
	if err != nil {
		return apkmeta.Metadata{}, "", 0, err
	}
	defer stream.Body.Close()

	tmp, err := os.CreateTemp("", "watcher-apk-inspect-*.apk")
	if err != nil {
		return apkmeta.Metadata{}, "", 0, err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)

	hasher := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(tmp, hasher), io.LimitReader(stream.Body, (256<<20)+1))
	closeErr := tmp.Close()
	if copyErr != nil {
		return apkmeta.Metadata{}, "", 0, copyErr
	}
	if closeErr != nil {
		return apkmeta.Metadata{}, "", 0, closeErr
	}
	if n <= 0 || n > (256<<20) {
		return apkmeta.Metadata{}, "", 0, fmt.Errorf("tamaño de APK fuera de rango")
	}

	meta, err := apkmeta.InspectFile(tmpPath)
	if err != nil {
		return apkmeta.Metadata{}, "", 0, err
	}
	return meta, hex.EncodeToString(hasher.Sum(nil)), n, nil
}

func (s *CatalogService) AddPlayStoreApp(ctx context.Context, sess domain.AdminSession, in domain.CreatePlayStoreAppInput, ip string) (domain.CatalogApp, error) {
	if err := s.auth.Authorize(ctx, sess, "catalog.write", ""); err != nil {
		return domain.CatalogApp{}, err
	}
	pkg := strings.TrimSpace(in.PackageName)
	title := strings.TrimSpace(in.Title)
	if pkg == "" {
		return domain.CatalogApp{}, fmt.Errorf("%w: packageName requerido", domain.ErrBadInput)
	}
	if title == "" {
		title = pkg
	}
	in.PackageName = pkg
	in.Title = title

	var id string
	err := s.store.InTx(ctx, func(tx *store.Store) error {
		var err error
		id, err = tx.UpsertPlayStoreApp(ctx, in, sess.User.ID)
		if err != nil {
			return err
		}
		return tx.InsertAdminAudit(ctx, sess.User, "add_playstore_app", id, ip, map[string]any{
			"packageName": pkg,
			"title":       title,
		})
	})
	if err != nil {
		return domain.CatalogApp{}, err
	}
	return s.store.GetCatalogApp(ctx, id)
}

func (s *CatalogService) UpdateApp(ctx context.Context, sess domain.AdminSession, id string, in domain.UpdateCatalogAppInput, ip string) (domain.CatalogApp, error) {
	if err := s.auth.Authorize(ctx, sess, "catalog.write", ""); err != nil {
		return domain.CatalogApp{}, err
	}
	err := s.store.InTx(ctx, func(tx *store.Store) error {
		if err := tx.UpdateCatalogApp(ctx, id, in); err != nil {
			return err
		}
		return tx.InsertAdminAudit(ctx, sess.User, "update_catalog_app", id, ip, in)
	})
	if err != nil {
		return domain.CatalogApp{}, err
	}
	return s.store.GetCatalogApp(ctx, id)
}

func (s *CatalogService) DeleteApp(ctx context.Context, sess domain.AdminSession, id, ip string) error {
	if err := s.auth.Authorize(ctx, sess, "catalog.delete", ""); err != nil {
		return err
	}
	app, err := s.store.GetCatalogApp(ctx, id)
	if err != nil {
		return err
	}
	if err := s.store.InTx(ctx, func(tx *store.Store) error {
		if err := tx.DeleteCatalogApp(ctx, id); err != nil {
			return err
		}
		return tx.InsertAdminAudit(ctx, sess.User, "delete_catalog_app", id, ip, nil)
	}); err != nil {
		return err
	}
	if app.StorageProvider == "r2" && app.ObjectKey != nil && *app.ObjectKey != "" && s.r2 != nil {
		_ = s.r2.DeleteObject(ctx, *app.ObjectKey)
	}
	return nil
}

func (s *CatalogService) DeployAppToGroup(ctx context.Context, sess domain.AdminSession, appID, groupID, ip string) (int, error) {
	if strings.TrimSpace(groupID) == "" {
		return 0, fmt.Errorf("%w: groupId requerido", domain.ErrBadInput)
	}
	if err := s.auth.Authorize(ctx, sess, "catalog.assign", groupID); err != nil {
		return 0, err
	}
	app, err := s.store.GetCatalogApp(ctx, appID)
	if err != nil {
		return 0, err
	}
	deviceIDs, err := s.store.ListGroupDeviceIDs(ctx, groupID)
	if err != nil {
		return 0, err
	}
	if len(deviceIDs) == 0 {
		return 0, nil
	}

	payloadMap := map[string]any{
		"source":      app.Source,
		"packageName": app.PackageName,
		"title":       app.DisplayName,
	}
	if app.StorageProvider == "r2" && app.ObjectKey != nil && *app.ObjectKey != "" && s.r2 != nil && s.r2.Enabled() {
		if presigned, err := s.r2.PresignGet(ctx, *app.ObjectKey, time.Hour); err == nil {
			payloadMap["url"] = presigned
		}
	} else if app.DownloadURL != nil {
		payloadMap["url"] = *app.DownloadURL
	}
	if app.SHA256 != nil {
		payloadMap["sha256"] = *app.SHA256
	}
	payloadRaw, _ := json.Marshal(payloadMap)

	queued, err := s.store.EnqueueCommandBatch(ctx, "install_app", "Despliegue "+app.DisplayName, deviceIDs, payloadRaw, 72*time.Hour)
	if err != nil {
		return 0, err
	}
	_ = s.store.InsertAdminAudit(ctx, sess.User, "deploy_catalog_app", groupID, ip, map[string]any{
		"appId":       app.ID,
		"packageName": app.PackageName,
		"source":      app.Source,
		"queued":      queued,
	})
	if s.hub != nil {
		s.hub.WakeGroup(groupID, "command")
	}
	return queued, nil
}

func (s *CatalogService) SearchPlayStore(ctx context.Context, sess domain.AdminSession, query string) ([]domain.PlayStoreAppResult, error) {
	if err := s.auth.Authorize(ctx, sess, "catalog.read", ""); err != nil {
		return nil, err
	}
	q := strings.TrimSpace(query)
	if q == "" {
		return []domain.PlayStoreAppResult{}, nil
	}

	if pkg := extractPlayPackage(q); pkg != "" {
		res := s.fetchPlayDetails(ctx, pkg)
		return []domain.PlayStoreAppResult{res}, nil
	}

	searchURL := "https://play.google.com/store/search?q=" + url.QueryEscape(q) + "&c=apps&hl=es&gl=US"
	body, err := s.fetchURL(ctx, searchURL)
	if err != nil {
		return []domain.PlayStoreAppResult{}, nil
	}

	matches := playIDRe.FindAllStringSubmatch(body, 25)
	seen := map[string]bool{}
	var pkgs []string
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		pkg := m[1]
		if seen[pkg] {
			continue
		}
		seen[pkg] = true
		pkgs = append(pkgs, pkg)
		if len(pkgs) >= 6 {
			break
		}
	}

	results := make([]domain.PlayStoreAppResult, 0, len(pkgs))
	for _, pkg := range pkgs {
		results = append(results, s.fetchPlayDetails(ctx, pkg))
	}
	return results, nil
}

func extractPlayPackage(raw string) string {
	if strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://") {
		if u, err := url.Parse(raw); err == nil {
			if id := strings.TrimSpace(u.Query().Get("id")); packageNameRe.MatchString(id) {
				return id
			}
		}
	}
	if packageNameRe.MatchString(raw) {
		return raw
	}
	return ""
}

func (s *CatalogService) fetchPlayDetails(ctx context.Context, pkg string) domain.PlayStoreAppResult {
	playURL := "https://play.google.com/store/apps/details?id=" + url.QueryEscape(pkg) + "&hl=es&gl=US"
	res := domain.PlayStoreAppResult{
		PackageName: pkg,
		Title:       pkg,
		PlayURL:     playURL,
	}

	body, err := s.fetchURL(ctx, playURL)
	if err != nil {
		return res
	}

	metas := map[string]string{}
	for _, m := range metaTagRe.FindAllStringSubmatch(body, -1) {
		if len(m) == 3 {
			metas[strings.ToLower(m[1])] = html.UnescapeString(m[2])
		}
	}
	for _, m := range metaTagRevRe.FindAllStringSubmatch(body, -1) {
		if len(m) == 3 {
			metas[strings.ToLower(m[2])] = html.UnescapeString(m[1])
		}
	}

	if t := strings.TrimSpace(metas["og:title"]); t != "" {
		t = strings.TrimSuffix(t, " - Aplicaciones en Google Play")
		t = strings.TrimSuffix(t, " - Apps on Google Play")
		res.Title = strings.TrimSpace(t)
	} else if m := titleTagRe.FindStringSubmatch(body); len(m) == 2 {
		t := html.UnescapeString(strings.TrimSpace(m[1]))
		t = strings.TrimSuffix(t, " - Aplicaciones en Google Play")
		t = strings.TrimSuffix(t, " - Apps on Google Play")
		if t != "" {
			res.Title = strings.TrimSpace(t)
		}
	}
	if img := strings.TrimSpace(metas["og:image"]); img != "" {
		res.IconURL = img
	}
	if desc := strings.TrimSpace(metas["og:description"]); desc != "" {
		res.ShortDescription = desc
	} else if desc := strings.TrimSpace(metas["description"]); desc != "" {
		res.ShortDescription = desc
	}
	return res
}

func (s *CatalogService) fetchURL(ctx context.Context, target string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36")
	req.Header.Set("Accept-Language", "es-ES,es;q=0.9,en;q=0.8")
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("status %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	return string(b), nil
}
