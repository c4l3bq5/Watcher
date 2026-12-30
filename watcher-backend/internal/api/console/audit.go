package console

import (
	"context"
	"net/http"
	"strconv"

	"github.com/tercia/watcher-backend/internal/api/middleware"
	"github.com/tercia/watcher-backend/internal/domain"
)

// AuditReader es la parte del store que necesita el endpoint de auditoría.
type AuditReader interface {
	ListAuditLogs(ctx context.Context, limit, offset int) ([]domain.AuditEntry, error)
	CountAuditLogs(ctx context.Context) (int64, error)
}

// AuditHandler expone GET /api/v1/admin/audit (paginado) sobre la tabla
// audit_log, que ya existe con sus índices desde 00001_init_v2.sql.
type AuditHandler struct {
	store AuditReader
}

func NewAuditHandler(st AuditReader) *AuditHandler {
	return &AuditHandler{store: st}
}

func (h *AuditHandler) RegisterRoutes(mux *http.ServeMux, adminAuth func(http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("GET /api/v1/admin/audit", adminAuth(h.handleList))
}

func (h *AuditHandler) handleList(w http.ResponseWriter, r *http.Request) {
	sess, ok := middleware.AdminFromContext(r.Context())
	if !ok {
		middleware.WriteError(w, http.StatusUnauthorized, "sesión requerida")
		return
	}
	// Permiso sembrado en 00001_init_v2.sql ('Ver el registro de auditoría').
	if !sess.HasPermission("audit.read", "") {
		middleware.WriteError(w, http.StatusForbidden, "permiso denegado")
		return
	}

	q := r.URL.Query()
	limit := 50
	if raw := q.Get("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 200 {
			limit = n
		}
	}
	offset := 0
	if raw := q.Get("offset"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n >= 0 {
			offset = n
		}
	}

	entries, err := h.store.ListAuditLogs(r.Context(), limit, offset)
	if err != nil {
		middleware.WriteError(w, http.StatusInternalServerError, "error al listar auditoría")
		return
	}
	total, err := h.store.CountAuditLogs(r.Context())
	if err != nil {
		middleware.WriteError(w, http.StatusInternalServerError, "error al contar auditoría")
		return
	}

	middleware.WriteJSON(w, http.StatusOK, map[string]any{
		"entries": entries,
		"total":   total,
		"limit":   limit,
		"offset":  offset,
	})
}
