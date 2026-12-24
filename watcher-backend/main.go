package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

type Server struct {
	db            *pgxpool.Pool
	localAuth     AuthProvider
	adAuth        AuthProvider
	apkStorageDir string
}

func main() {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		log.Fatal("Falta la variable de entorno DATABASE_URL (tu connection string de NeonDB)")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		log.Fatalf("DATABASE_URL inválida: %v", err)
	}
	cfg.MaxConns = 15
	cfg.MinConns = 1

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		log.Fatalf("Error conectando a NeonDB: %v", err)
	}
	defer pool.Close()

	if err := pool.Ping(ctx); err != nil {
		log.Fatalf("No hubo respuesta de NeonDB (revisa ?sslmode=require): %v", err)
	}
	log.Println("Conectado a PostgreSQL (NeonDB) correctamente.")

	srv := &Server{
		db:            pool,
		localAuth:     &LocalAuthProvider{db: pool},
		adAuth:        &ADAuthProvider{db: pool},
		apkStorageDir: getenv("APK_STORAGE_DIR", "./data/apks"),
	}
	if err := srv.bootstrapSuperAdmin(ctx); err != nil {
		log.Fatalf("Error en bootstrap de super_admin: %v", err)
	}

	mux := http.NewServeMux()

	// Salud
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		var ok int
		if err := srv.db.QueryRow(r.Context(), "SELECT 1").Scan(&ok); err != nil {
			writeError(w, http.StatusServiceUnavailable, "db no disponible")
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "db": "connected"})
	})

	// Endpoints del Agente Android (WatcherMDM)
	mux.HandleFunc("POST /api/v1/enroll", srv.handleEnroll)
	mux.HandleFunc("POST /api/v1/checkin", srv.withDeviceAuth(srv.handleCheckin))

	// Sesión y Auth
	mux.HandleFunc("POST /api/v1/admin/login", srv.handleAdminLogin)
	mux.HandleFunc("POST /api/v1/admin/logout", srv.withPermission(srv.handleAdminLogout, ""))
	mux.HandleFunc("POST /api/v1/admin/reauth", srv.withPermission(srv.handleAdminReauth, ""))
	mux.HandleFunc("GET /api/v1/admin/me", srv.withPermission(srv.handleAdminMe, ""))

	// Grupos y Políticas
	mux.HandleFunc("GET /api/v1/admin/groups", srv.withPermission(srv.handleListGroups, "groups.read"))
	mux.HandleFunc("POST /api/v1/admin/groups", srv.withPermission(srv.handleCreateGroup, "groups.write"))
	mux.HandleFunc("PUT /api/v1/admin/groups/{id}/policy", srv.withPermission(srv.handleUpdateGroupPolicy, "policies.write"))
	mux.HandleFunc("GET /api/v1/admin/groups/{id}/policy/versions", srv.withPermission(srv.handleListPolicyVersions, "policies.read"))
	mux.HandleFunc("POST /api/v1/admin/groups/{id}/policy/rollback", srv.withPermission(srv.handleRollbackGroupPolicy, "policies.rollback"))

	// Dispositivos, Enrolamiento y Órdenes
	mux.HandleFunc("GET /api/v1/admin/devices", srv.withPermission(srv.handleListDevices, "devices.read"))
	mux.HandleFunc("GET /api/v1/admin/devices/{id}", srv.withPermission(srv.handleGetDevice, "devices.read"))
	mux.HandleFunc("POST /api/v1/admin/enrollment-tokens", srv.withPermission(srv.handleCreateEnrollmentToken, "enrollment.create"))
	mux.HandleFunc("POST /api/v1/admin/commands", srv.withPermission(srv.handleCreateCommand, ""))

	// Usuarios y Auditoría
	mux.HandleFunc("GET /api/v1/admin/users", srv.withPermission(srv.handleListAdminUsers, "users.read"))
	mux.HandleFunc("POST /api/v1/admin/users", srv.withPermission(srv.handleCreateAdminUser, "users.write"))
	mux.HandleFunc("GET /api/v1/admin/audit", srv.withPermission(srv.handleListAudit, "audit.read"))

	// Agente Android: descarga de APKs, catálogo resuelto por SDK y contactos delta
	mux.HandleFunc("GET /api/v1/files/{versionId}/{filename}", srv.withDeviceAuth(srv.handleDownloadAPKFile))
	mux.HandleFunc("GET /api/v1/device/apps/resolve", srv.withDeviceAuth(srv.handleResolveDeviceApps))
	mux.HandleFunc("GET /api/v1/contacts", srv.withDeviceAuth(srv.handleDeviceGetContacts))

	// Catálogo de Apps
	mux.HandleFunc("GET /api/v1/admin/applications", srv.withPermission(srv.handleListApplications, "catalog.read"))
	mux.HandleFunc("POST /api/v1/admin/applications", srv.withPermission(srv.handleCreateApplication, "catalog.write"))
	mux.HandleFunc("POST /api/v1/admin/applications/{id}/versions", srv.withPermission(srv.handleCreateApplicationVersion, "catalog.write"))
	mux.HandleFunc("GET /api/v1/admin/groups/{id}/apps", srv.withPermission(srv.handleListGroupApps, "catalog.read"))
	mux.HandleFunc("PUT /api/v1/admin/groups/{id}/apps", srv.withPermission(srv.handleAssignGroupApp, "catalog.assign"))

	// Contactos AD
	mux.HandleFunc("GET /api/v1/admin/contacts", srv.withPermission(srv.handleListAdminContacts, "contacts.read"))
	mux.HandleFunc("POST /api/v1/admin/contacts/import", srv.withPermission(srv.handleImportContacts, "contacts.sync"))

	// Telemetría sensible por dispositivo
	mux.HandleFunc("GET /api/v1/admin/devices/{id}/locations", srv.withPermission(srv.handleDeviceLocations, "locations.read"))
	mux.HandleFunc("GET /api/v1/admin/devices/{id}/domains", srv.withPermission(srv.handleDeviceDomains, "domains.read"))
	mux.HandleFunc("GET /api/v1/admin/devices/{id}/events", srv.withPermission(srv.handleDeviceEvents, "telemetry.read"))

	addr := ":" + getenv("PORT", "8080")
	log.Printf("WatcherMDM Backend escuchando en %s", addr)
	log.Fatal(http.ListenAndServe(addr, withCORS(mux)))
}

func (s *Server) bootstrapSuperAdmin(ctx context.Context) error {
	var count int
	if err := s.db.QueryRow(ctx, "SELECT COUNT(*) FROM admin_users").Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return nil
	}

	user := getenv("ADMIN_BOOTSTRAP_USER", "superadmin")
	pass := getenv("ADMIN_BOOTSTRAP_PASS", "CambiarEstaClave123!")
	hash, err := bcrypt.GenerateFromPassword([]byte(pass), bcrypt.DefaultCost)
	if err != nil {
		return err
	}

	_, err = s.db.Exec(ctx, `
		INSERT INTO admin_users (username, display_name, auth_provider, password_hash, is_super_admin)
		VALUES ($1, 'Administrador Inicial', 'local', $2, true)
	`, user, string(hash))
	if err == nil {
		log.Printf("Super administrador inicial creado -> username='%s'", user)
	}
	return err
}

func getenv(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", getenv("CORS_ORIGIN", "*"))
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}