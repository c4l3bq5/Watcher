package console

import (
	"context"
	"net/http"

	"github.com/tercia/watcher-backend/internal/api/middleware"
	"github.com/tercia/watcher-backend/internal/domain"
)

type ContactsReader interface {
	ListCorporateContacts(ctx context.Context, onlyActive bool) ([]domain.CorporateContact, error)
}

type ContactsHandler struct {
	store ContactsReader
}

func NewContactsHandler(st ContactsReader) *ContactsHandler {
	return &ContactsHandler{store: st}
}

func (h *ContactsHandler) RegisterRoutes(mux *http.ServeMux, adminAuth func(http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("GET /api/v1/admin/contacts", adminAuth(h.handleListContacts))
}

func (h *ContactsHandler) handleListContacts(w http.ResponseWriter, r *http.Request) {
	sess, _ := middleware.AdminFromContext(r.Context())
	if !sess.HasPermission("devices.read", "") {
		middleware.WriteError(w, http.StatusForbidden, "permiso denegado")
		return
	}

	contacts, err := h.store.ListCorporateContacts(r.Context(), false)
	if err != nil {
		middleware.WriteError(w, http.StatusInternalServerError, "error al listar contactos")
		return
	}
	middleware.WriteJSON(w, http.StatusOK, map[string]any{"contacts": contacts})
}
