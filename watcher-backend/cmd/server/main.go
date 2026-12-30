package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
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

	deviceAuth := middleware.DeviceAuth(db)
	agentSvc := service.NewAgentService(db, hub)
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
	console.NewAuthHandler(adminAuthSvc).RegisterRoutes(mux, adminAuth)

	fleetSvc := service.NewFleetService(db, adminAuthSvc, hub)
	console.NewFleetHandler(fleetSvc).RegisterRoutes(mux, adminAuth)

	groupsSvc := service.NewGroupsService(db, adminAuthSvc, hub)
	console.NewGroupsHandler(groupsSvc).RegisterRoutes(mux, adminAuth)

	// CD: recepción del APK desde GitHub Actions + distribución pública (QR/auto-update)
	cdSvc := service.NewCDService(db, cfg.APKStorageDir, logger).WithNotifier(hub)
	cd.NewHandler(cfg.WatcherCDToken, cfg.APKStorageDir, cdSvc, logger).RegisterRoutes(mux)

	console.NewApksHandler(cfg.APKStorageDir).RegisterRoutes(mux, adminAuth)
	console.NewWallpapersHandler(cfg.APKStorageDir).RegisterRoutes(mux, adminAuth)
	console.NewContactsHandler(db).RegisterRoutes(mux, adminAuth)
	integrations.NewADSyncHandler(cfg.WatcherADSyncToken, db, hub, logger).RegisterRoutes(mux)

	go jobs.StartMaintenance(ctx, db, logger, time.Minute)

	var root http.Handler = mux
	root = middleware.CORS(cfg.CORSOrigin)(root)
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
