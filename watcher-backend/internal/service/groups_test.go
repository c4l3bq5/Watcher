package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/tercia/watcher-backend/internal/domain"
)

type fakeAuthenticator struct {
	expected string
}

func (f fakeAuthenticator) Verify(_ context.Context, _ domain.AdminUser, password string) error {
	if password != f.expected {
		return domain.ErrUnauthorized
	}
	return nil
}

func TestMergePolicyChain_MultiLevelInheritance(t *testing.T) {
	rootFolder := json.RawMessage(`{
		"disable_camera": true,
		"checkin_interval_sec": 300,
		"blockedPackages": ["com.facebook.katana"],
		"launcher": {
			"texts": {
				"brandBadge": "COFAR",
				"greetingMorning": "Buenos días",
				"supportTitle": "Soporte TI"
			}
		}
	}`)
	subFolder := json.RawMessage(`{
		"disallow_usb_file_transfer": true,
		"launcher": {
			"texts": {
				"linksSectionTitle": "OFC"
			}
		}
	}`)
	profile := json.RawMessage(`{
		"disable_camera": false,
		"blockedPackages": ["com.whatsapp", "com.instagram.android"],
		"launcher": {
			"texts": {
				"supportTitle": "Soporte Ventas"
			}
		}
	}`)

	mergedRaw, hash, err := domain.MergePolicyChain([]json.RawMessage{rootFolder, subFolder, profile})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if len(hash) != 64 {
		t.Fatalf("esperaba hash sha256 hex (64 chars), got %q", hash)
	}

	var merged map[string]any
	if err := json.Unmarshal(mergedRaw, &merged); err != nil {
		t.Fatalf("unmarshal err: %v", err)
	}

	// El perfil sobrescribe true -> false
	if cam, ok := merged["disable_camera"].(bool); !ok || cam {
		t.Errorf("esperaba disable_camera=false, got %v", merged["disable_camera"])
	}
	// Hereda de carpeta raíz
	if iv, ok := merged["checkin_interval_sec"].(float64); !ok || iv != 300 {
		t.Errorf("esperaba checkin_interval_sec=300, got %v", merged["checkin_interval_sec"])
	}
	// Hereda de subcarpeta
	if usb, ok := merged["disallow_usb_file_transfer"].(bool); !ok || !usb {
		t.Errorf("esperaba disallow_usb_file_transfer=true, got %v", merged["disallow_usb_file_transfer"])
	}
	// Arreglo del perfil sobrescribe arreglo padre
	if pkgs, ok := merged["blockedPackages"].([]any); !ok || len(pkgs) != 2 {
		t.Errorf("esperaba 2 blockedPackages del perfil, got %v", merged["blockedPackages"])
	}
	// Deep merge en launcher.texts
	launcher := merged["launcher"].(map[string]any)
	texts := launcher["texts"].(map[string]any)
	if texts["brandBadge"] != "COFAR" {
		t.Errorf("esperaba heredar brandBadge=COFAR, got %v", texts["brandBadge"])
	}
	if texts["linksSectionTitle"] != "OFC" {
		t.Errorf("esperaba heredar linksSectionTitle=OFC, got %v", texts["linksSectionTitle"])
	}
	if texts["supportTitle"] != "Soporte Ventas" {
		t.Errorf("esperaba sobrescribir supportTitle=Soporte Ventas, got %v", texts["supportTitle"])
	}

	// Si cambia la carpeta padre, cambia el hash efectivo
	rootChanged := json.RawMessage(`{"disable_camera": true, "checkin_interval_sec": 600}`)
	_, hash2, err := domain.MergePolicyChain([]json.RawMessage{rootChanged, subFolder, profile})
	if err != nil {
		t.Fatalf("unexpected err2: %v", err)
	}
	if hash == hash2 {
		t.Errorf("el hash efectivo debe cambiar cuando cambia la carpeta padre")
	}
}

func TestValidateHierarchyParent_BlocksChildrenInProfiles(t *testing.T) {
	if got := NormalizeGroupKind("folder"); got != "folder" {
		t.Errorf("esperaba folder, got %s", got)
	}
	if got := NormalizeGroupKind("group"); got != "profile" {
		t.Errorf("legacy 'group' debe normalizarse a profile, got %s", got)
	}
	if got := NormalizeGroupKind("profile"); got != "profile" {
		t.Errorf("esperaba profile, got %s", got)
	}

	// Válido: hijo en raíz o dentro de carpeta
	if err := ValidateHierarchyParent("", "", ""); err != nil {
		t.Errorf("raíz debe ser válida: %v", err)
	}
	if err := ValidateHierarchyParent("folder-1", "folder", ""); err != nil {
		t.Errorf("carpeta como padre debe ser válida: %v", err)
	}

	// Inválido: hijo dentro de perfil o grupo legado
	if err := ValidateHierarchyParent("prof-1", "profile", ""); !errors.Is(err, domain.ErrBadInput) {
		t.Errorf("no debe permitir hijos en perfil, got %v", err)
	}
	if err := ValidateHierarchyParent("grp-1", "group", ""); !errors.Is(err, domain.ErrBadInput) {
		t.Errorf("no debe permitir hijos en grupo legado (perfil), got %v", err)
	}

	// Inválido: auto-referencia
	if err := ValidateHierarchyParent("folder-1", "folder", "folder-1"); !errors.Is(err, domain.ErrBadInput) {
		t.Errorf("no debe permitir ser su propio padre, got %v", err)
	}
}

func TestVerifyAdvancedAccess(t *testing.T) {
	svc := &AdminAuthService{
		local: fakeAuthenticator{expected: "secret-123"},
	}

	superSess := domain.AdminSession{
		User: domain.AdminUser{ID: "u1", Username: "super", IsSuperAdmin: true},
	}
	if err := svc.VerifyAdvancedAccess(context.Background(), superSess, "secret-123", "127.0.0.1"); err != nil {
		t.Errorf("super admin con clave correcta debe pasar: %v", err)
	}
	if err := svc.VerifyAdvancedAccess(context.Background(), superSess, "wrong", "127.0.0.1"); !errors.Is(err, domain.ErrUnauthorized) {
		t.Errorf("clave incorrecta debe devolver ErrUnauthorized, got %v", err)
	}

	editorSess := domain.AdminSession{
		User:   domain.AdminUser{ID: "u2", Username: "editor"},
		Grants: []domain.PermissionGrant{{Permission: "policies.write"}},
	}
	if err := svc.VerifyAdvancedAccess(context.Background(), editorSess, "secret-123", "127.0.0.1"); err != nil {
		t.Errorf("usuario con policies.write y clave correcta debe pasar: %v", err)
	}

	viewerSess := domain.AdminSession{
		User:   domain.AdminUser{ID: "u3", Username: "viewer"},
		Grants: []domain.PermissionGrant{{Permission: "policies.read"}},
	}
	if err := svc.VerifyAdvancedAccess(context.Background(), viewerSess, "secret-123", "127.0.0.1"); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("usuario sin policies.write debe recibir ErrForbidden, got %v", err)
	}
}

func TestCorporateLinks_NormalizeValidateAndInherit(t *testing.T) {
	// Normaliza espacios y migra bookmarks legado -> items
	obj := map[string]any{
		"corporateLinks": map[string]any{
			"bookmarks": []any{
				map[string]any{"name": "  Portal ERP  ", "url": "  https://erp.cofar.com  "},
			},
			"items": []any{
				map[string]any{"name": "Intranet", "url": "http://intranet.cofar.com/inicio"},
			},
		},
	}
	if err := domain.NormalizeAndValidateCorporateLinks(obj); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	corp := obj["corporateLinks"].(map[string]any)
	if _, hasOld := corp["bookmarks"]; hasOld {
		t.Errorf("no debía mantener clave legada bookmarks")
	}
	items := corp["items"].([]map[string]any)
	if len(items) != 2 {
		t.Fatalf("esperaba 2 enlaces normalizados, got %d", len(items))
	}

	// Rechaza esquema inválido
	badObj := map[string]any{
		"corporateLinks": map[string]any{
			"items": []any{
				map[string]any{"name": "Malicioso", "url": "javascript:alert(1)"},
			},
		},
	}
	if err := domain.NormalizeAndValidateCorporateLinks(badObj); err == nil {
		t.Errorf("debía rechazar URL con esquema javascript:")
	}

	// Herencia Carpeta -> Perfil acumula enlaces sin perder los del padre y deduplica por URL
	folder := json.RawMessage(`{"corporateLinks":{"items":[{"id":"f1","name":"Biblioteca Virtual","url":"https://bib.cofar.com"},{"id":"f2","name":"Mesa de Ayuda","url":"https://mesa.cofar.com"}]}}`)
	profile := json.RawMessage(`{"corporateLinks":{"items":[{"id":"p1","name":"Mesa TI","url":"https://mesa.cofar.com"},{"id":"p2","name":"CRM Ventas","url":"https://crm.cofar.com"}]}}`)

	mergedRaw, _, err := domain.MergePolicyChain([]json.RawMessage{folder, profile})
	if err != nil {
		t.Fatalf("merge err: %v", err)
	}
	mergedLinks := domain.ExtractCorporateLinks(mergedRaw)
	if len(mergedLinks) != 3 {
		t.Fatalf("esperaba 3 enlaces efectivos (2 heredados + 1 nuevo con 1 dedup), got %+v", mergedLinks)
	}
	if mergedLinks[1].Name != "Mesa TI" {
		t.Errorf("esperaba que el perfil actualice el título de la URL duplicada, got %q", mergedLinks[1].Name)
	}
}
