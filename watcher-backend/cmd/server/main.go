package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/tercia/watcher-backend/internal/api/agent"
	"github.com/tercia/watcher-backend/internal/api/cd"
	"github.com/tercia/watcher-backend/internal/api/console"
	"github.com/tercia/watcher-backend/internal/api/integrations"
	"github.com/tercia/watcher-backend/internal/api/middleware"
	"github.com/tercia/watcher-backend/internal/config"
	"github.com/tercia/watcher-backend/internal/doorbell"
	"github.com/tercia/watcher-backend/internal/jobs"
	"github.com/tercia/watcher-backend/internal/service"
	"github.com/tercia/watcher-backend/internal/storage"
	"github.com/tercia/watcher-backend/internal/store"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		slog.Error("configuración inválida", "error", err)
		os.Exit(1)
	}

	var handler slog.Handler
	if cfg.Env == "prod" {
		handler = slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})
	} else {
		handler = slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelDebug})
	}
	logger := slog.New(handler)
	slog.SetDefault(logger)

	// Asegura el directorio de APKs (volumen de Railway montado en /app/data).
	if err := os.MkdirAll(cfg.APKStorageDir, 0o755); err != nil {
		logger.Error("no se pudo crear APK_STORAGE_DIR", "dir", cfg.APKStorageDir, "error", err)
		os.Exit(1)
	}
	if probe, err := os.CreateTemp(cfg.APKStorageDir, ".write-probe-*"); err != nil {
		// No es fatal: el resto del backend (check-ins, SSE, consola) sigue funcionando,
		// pero el flujo CD fallará hasta que el directorio sea escribible.
		logger.Error("APK_STORAGE_DIR no escribible; el endpoint CD no podrá publicar APKs",
			"dir", cfg.APKStorageDir, "error", err,
			"hint", "verifica que el volumen montado sea escribible por el usuario 'watcher' (uid 10001)")
	} else {
		probe.Close()
		os.Remove(probe.Name())
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if cfg.DatabaseURLDirect != "" {
		migCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		if err := store.RunMigrations(migCtx, cfg.DatabaseURLDirect); err != nil {
			cancel()
			logger.Error("fallaron las migraciones", "error", err)
			os.Exit(1)
		}
		cancel()
		logger.Info("migraciones aplicadas correctamente")
	} else {
		logger.Warn("DATABASE_URL_DIRECT no configurada; omitiendo migraciones automáticas")
	}

	connCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	db, err := store.Connect(connCtx, cfg.DatabaseURL)
	cancel()
	if err != nil {
		logger.Error("no se pudo conectar a PostgreSQL", "error", err)
		os.Exit(1)
	}
	defer db.Close()
	logger.Info("conectado a PostgreSQL correctamente")

	hub := doorbell.NewHub(logger, 15*time.Second)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if err := db.Ping(r.Context()); err != nil {
			middleware.WriteError(w, http.StatusServiceUnavailable, "db no disponible")
			return
		}
		middleware.WriteJSON(w, http.StatusOK, map[string]string{
			"status": "ok",
			"db":     "connected",
		})
	})

	r2Client, err := storage.NewR2Client(ctx, cfg.R2Endpoint, cfg.R2Bucket, cfg.R2AccessKeyID, cfg.R2SecretAccessKey, cfg.R2PublicBaseURL)
	if err != nil {
		logger.Warn("no se pudo inicializar Cloudflare R2; almacenamiento directo deshabilitado", "error", err)
		r2Client = nil
	} else if r2Client != nil && r2Client.Enabled() {
		logger.Info("Cloudflare R2 configurado", "bucket", cfg.R2Bucket)
	} else {
		logger.Info("Cloudflare R2 no configurado; usando almacenamiento local/externo")
	}

	deviceAuth := middleware.DeviceAuth(db)
	agentSvc := service.NewAgentService(db, hub).WithR2(r2Client)
	agent.NewHandler(agentSvc, hub).RegisterRoutes(mux, deviceAuth)

	adminAuthSvc := service.NewAdminAuthService(db)
	created, err := adminAuthSvc.BootstrapSuperAdmin(ctx, cfg.AdminBootstrapUser, cfg.AdminBootstrapPass)
	if err != nil {
		logger.Error("error en bootstrap de super_admin", "error", err)
		os.Exit(1)
	}
	if created {
		logger.Info("super_admin inicial creado", "username", cfg.AdminBootstrapUser)
	}

	adminAuth := middleware.AdminAuth(db)

	// CSRF solo para rutas mutables bajo /api/v1/admin/ (login, logout,
	// reauth, dispositivos, grupos, políticas, subidas…). Los endpoints de
	// agentes (/api/v1/enroll, /checkin, /agent/*, /stream), /api/v1/cd/*,
	// /api/v1/integrations/* y /public/* NO pasan por CSRF: siguen
	// autenticándose con Bearer/token.
	csrfProtect := middleware.CSRF(cfg.AllowedOrigins)
	adminGuard := func(h http.HandlerFunc) http.HandlerFunc {
		return csrfProtect(adminAuth(h)).ServeHTTP
	}

	loginLimiter := middleware.NewRateLimiterLogin(5*time.Minute, 10)
	console.NewAuthHandler(adminAuthSvc, console.AuthOptions{
		CookieSecure: cfg.CookieSecure,
		LoginLimiter: loginLimiter,
		CSRF:         csrfProtect,
	}).RegisterRoutes(mux, adminGuard)

	// CD: recepción del APK desde GitHub Actions + distribución pública (QR/auto-update)
	cdSvc := service.NewCDService(db, cfg.APKStorageDir, logger).
		WithNotifier(hub).
		WithR2(r2Client).
		WithSignatureChecksum(cfg.WatcherSignatureChecksum)
	if cfg.CanaryGroupID != "" {
		cdSvc = cdSvc.WithCanaryGroup(cfg.CanaryGroupID)
		logger.Info("grupo canario configurado para CD", "groupID", cfg.CanaryGroupID)
	}
	cd.NewHandler(cfg.WatcherCDToken, cfg.APKStorageDir, cdSvc, logger).
		WithR2(r2Client).
		WithSignatureChecksum(cfg.WatcherSignatureChecksum).
		RegisterRoutes(mux)

	fleetSvc := service.NewFleetService(db, adminAuthSvc, hub).WithReleaseProvider(cdSvc)
	console.NewFleetHandler(fleetSvc).RegisterRoutes(mux, adminGuard)

	groupsSvc := service.NewGroupsService(db, adminAuthSvc, hub)
	console.NewGroupsHandler(groupsSvc).RegisterRoutes(mux, adminGuard)

	catalogSvc := service.NewCatalogService(db, adminAuthSvc, hub).WithR2(r2Client)
	console.NewCatalogHandler(catalogSvc).RegisterRoutes(mux, adminGuard)
	console.NewApksHandler(cfg.APKStorageDir).WithCatalog(catalogSvc).RegisterRoutes(mux, adminGuard)
	console.NewStorageHandler(r2Client).RegisterRoutes(mux, adminGuard)
	console.NewWallpapersHandler(cfg.APKStorageDir).WithStorage(db, r2Client).RegisterRoutes(mux, adminGuard)
	console.NewContactsHandler(db).RegisterRoutes(mux, adminGuard)
	console.NewAuditHandler(db).RegisterRoutes(mux, adminGuard)
	integrations.NewADSyncHandler(cfg.WatcherADSyncToken, db, hub, logger).RegisterRoutes(mux)

	go jobs.StartMaintenance(ctx, db, logger, time.Minute)

	// CORS: lista de orígenes = CORS_ORIGIN + ALLOWED_ORIGINS. Nunca se
	// devuelve "*" junto con credenciales (ver middleware.CORS).
	var root http.Handler = mux
	root = middleware.CORS(strings.Join([]string{cfg.CORSOrigin, cfg.AllowedOrigins}, ","))(root)
	root = middleware.Logger(logger)(root)
	root = middleware.Recover(logger)(root)
	root = middleware.RequestID(root)

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           root,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		logger.Info("WatcherMDM Backend escuchando", "addr", srv.Addr, "env", cfg.Env)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("error en servidor HTTP", "error", err)
			stop()
		}
	}()

	<-ctx.Done()
	logger.Info("deteniendo servidor...")

	// Cierra todos los SSE antes de Shutdown para evitar esperar los 10s
	hub.CloseAll("server_shutdown")

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Error("error durante shutdown", "error", err)
	}
}
