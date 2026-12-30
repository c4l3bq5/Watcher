package config

import (
	"errors"
	"os"
	"strings"
)

type Config struct {
	Port               string
	Env                string // dev | prod
	DatabaseURL        string
	DatabaseURLDirect  string
	AppEncryptionKey   string
	CORSOrigin         string
	APKStorageDir      string
	WatcherCDToken     string
	WatcherADSyncToken string
	AdminBootstrapUser string
	AdminBootstrapPass string
	AllowedOrigins     string
	CookieSecure       bool
	CanaryGroupID      string
}

func Load() (Config, error) {
	cfg := Config{
		Port:               getenv("PORT", "8080"),
		Env:                getenv("APP_ENV", "dev"),
		DatabaseURL:        strings.TrimSpace(os.Getenv("DATABASE_URL")),
		DatabaseURLDirect:  strings.TrimSpace(os.Getenv("DATABASE_URL_DIRECT")),
		AppEncryptionKey:   strings.TrimSpace(os.Getenv("APP_ENCRYPTION_KEY")),
		CORSOrigin:         getenv("CORS_ORIGIN", "*"),
		APKStorageDir:      getenv("APK_STORAGE_DIR", "./data/apks"),
		WatcherCDToken:     strings.TrimSpace(os.Getenv("WATCHER_CD_TOKEN")),
		WatcherADSyncToken: strings.TrimSpace(os.Getenv("WATCHER_AD_SYNC_TOKEN")),
		AdminBootstrapUser: getenv("ADMIN_BOOTSTRAP_USER", "superadmin"),
		AdminBootstrapPass: getenv("ADMIN_BOOTSTRAP_PASS", "CambiarEstaClave123!"),
		AllowedOrigins:     strings.TrimSpace(os.Getenv("ALLOWED_ORIGINS")),
		CookieSecure:       getenv("COOKIE_SECURE", "true") == "true",
		CanaryGroupID:      strings.TrimSpace(os.Getenv("CANARY_GROUP_ID")),
	}

	if cfg.DatabaseURL == "" {
		return Config{}, errors.New("falta la variable de entorno DATABASE_URL")
	}
	return cfg, nil
}

func getenv(k, def string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return def
}
