package service

import (
	"errors"
	"testing"

	"github.com/tercia/watcher-backend/internal/apkmeta"
	"github.com/tercia/watcher-backend/internal/domain"
)

func TestExtractPlayPackage(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"com.whatsapp", "com.whatsapp"},
		{"https://play.google.com/store/apps/details?id=com.whatsapp&hl=es", "com.whatsapp"},
		{"https://play.google.com/store/apps/details?id=net.christianbeier.droidvnc_ng", "net.christianbeier.droidvnc_ng"},
		{"whatsapp", ""},
		{"https://example.com/app", ""},
	}
	for _, tc := range tests {
		if got := extractPlayPackage(tc.in); got != tc.want {
			t.Errorf("extractPlayPackage(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestApplyExtractedAPKMetadata_OverridesDeclaredAndBuildsTitle(t *testing.T) {
	in := domain.CreateCustomAPKInput{
		PackageName: "com.empresa.app",
		VersionName: "1.0.0",
		Title:       "",
		ObjectKey:   "apks/1735650000000-appCentrix.apk",
	}
	meta := apkmeta.Metadata{
		PackageName: "com.cofar.appcentrix",
		VersionName: "2.4.1",
		VersionCode: 241,
	}

	ApplyExtractedAPKMetadata(&in, meta, "ABCDEF1234", 42000)

	if in.PackageName != "com.cofar.appcentrix" {
		t.Errorf("packageName esperado com.cofar.appcentrix, got %q", in.PackageName)
	}
	if in.VersionName != "2.4.1" || in.VersionCode != 241 {
		t.Errorf("versión esperada 2.4.1 (241), got %q (%d)", in.VersionName, in.VersionCode)
	}
	if in.SHA256 != "abcdef1234" || in.SizeBytes != 42000 {
		t.Errorf("sha/size inesperados: %q / %d", in.SHA256, in.SizeBytes)
	}
	if in.Title != "appCentrix" {
		t.Errorf("title fallback esperado appCentrix, got %q", in.Title)
	}
	if err := ValidateCustomAPKInput(&in); err != nil {
		t.Errorf("validación con objectKey debía pasar: %v", err)
	}
}

func TestValidateCustomAPKInput_ExternalURLRequiresFields(t *testing.T) {
	missingVersion := domain.CreateCustomAPKInput{
		PackageName: "com.cofar.externa",
		Title:       "Externa",
		ExternalURL: "https://example.com/app.apk",
	}
	if err := ValidateCustomAPKInput(&missingVersion); !errors.Is(err, domain.ErrBadInput) {
		t.Errorf("URL externa sin versionName debe fallar con ErrBadInput, got %v", err)
	}

	missingPkg := domain.CreateCustomAPKInput{
		Title:       "Externa",
		VersionName: "1.0.0",
		ExternalURL: "https://example.com/app.apk",
	}
	if err := ValidateCustomAPKInput(&missingPkg); !errors.Is(err, domain.ErrBadInput) {
		t.Errorf("URL externa sin packageName debe fallar con ErrBadInput, got %v", err)
	}

	validExternal := domain.CreateCustomAPKInput{
		PackageName: "com.cofar.externa",
		Title:       "Externa",
		VersionName: "1.2.3",
		ExternalURL: "https://example.com/app.apk",
	}
	if err := ValidateCustomAPKInput(&validExternal); err != nil {
		t.Errorf("URL externa completa debe pasar: %v", err)
	}

	// Local fallback sin versionName sigue siendo válido
	localFallback := domain.CreateCustomAPKInput{
		PackageName: "com.cofar.local",
		Title:       "Local",
		ExternalURL: "/public/apks/local.apk",
	}
	if err := ValidateCustomAPKInput(&localFallback); err != nil {
		t.Errorf("ruta local /public/apks/ sin versionName debe ser válida: %v", err)
	}
}
