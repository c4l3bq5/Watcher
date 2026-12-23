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
	db *pgxpool.Pool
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

	srv := &Server{db: pool}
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

	// Endpoints de Consola / Admin
	mux.HandleFunc("POST /api/v1/admin/login", srv.handleAdminLogin)
	mux.HandleFunc("GET /api/v1/admin/me", srv.withAdminAuth(srv.handleAdminMe, "super_admin", "editor", "viewer"))
	mux.HandleFunc("GET /api/v1/admin/groups", srv.withAdminAuth(srv.handleListGroups, "super_admin", "editor", "viewer"))
	mux.HandleFunc("GET /api/v1/admin/devices", srv.withAdminAuth(srv.handleListDevices, "super_admin", "editor", "viewer"))
	mux.HandleFunc("GET /api/v1/admin/devices/{id}", srv.withAdminAuth(srv.handleGetDevice, "super_admin", "editor", "viewer"))
	mux.HandleFunc("POST /api/v1/admin/enrollment-tokens", srv.withAdminAuth(srv.handleCreateEnrollmentToken, "super_admin", "editor"))
	mux.HandleFunc("POST /api/v1/admin/commands", srv.withAdminAuth(srv.handleCreateCommand, "super_admin", "editor"))
	mux.HandleFunc("GET /api/v1/admin/users", srv.withAdminAuth(srv.handleListAdminUsers, "super_admin"))
	mux.HandleFunc("POST /api/v1/admin/users", srv.withAdminAuth(srv.handleCreateAdminUser, "super_admin"))
	mux.HandleFunc("GET /api/v1/admin/audit", srv.withAdminAuth(srv.handleListAudit, "super_admin", "editor"))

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
		INSERT INTO admin_users (username, display_name, role, auth_provider, password_hash)
		VALUES ($1, 'Administrador Inicial', 'super_admin', 'local', $2)
		ON CONFLICT (username) DO NOTHING
	`, user, string(hash))
	if err == nil {
		log.Printf("Usuario inicial creado -> username='%s' (role=super_admin)", user)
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