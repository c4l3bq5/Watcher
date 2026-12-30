package service

import "testing"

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
