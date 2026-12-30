package console

import (
	"encoding/json"
	"net/http"

	"github.com/tercia/watcher-backend/internal/api/middleware"
	"github.com/tercia/watcher-backend/internal/domain"
	"github.com/tercia/watcher-backend/internal/service"
)

type CatalogHandler struct {
	svc *service.CatalogService
}

func NewCatalogHandler(svc *service.CatalogService) *CatalogHandler {
	return &CatalogHandler{svc: svc}
}

func (h *CatalogHandler) RegisterRoutes(mux *http.ServeMux, adminAuth func(http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("GET /api/v1/admin/catalog", adminAuth(h.handleList))
	mux.HandleFunc("GET /api/v1/admin/apks", adminAuth(h.handleList))
	mux.HandleFunc("POST /api/v1/admin/catalog/apk", adminAuth(h.handleCreateCustomAPK))
	mux.HandleFunc("POST /api/v1/admin/catalog/playstore", adminAuth(h.handleCreatePlayStoreApp))
	mux.HandleFunc("GET /api/v1/admin/playstore/search", adminAuth(h.handlePlayStoreSearch))
	mux.HandleFunc("PATCH /api/v1/admin/apks/{id}", adminAuth(h.handleUpdate))
	mux.HandleFunc("PATCH /api/v1/admin/catalog/{id}", adminAuth(h.handleUpdate))
	mux.HandleFunc("DELETE /api/v1/admin/apks/{id}", adminAuth(h.handleDelete))
	mux.HandleFunc("DELETE /api/v1/admin/catalog/{id}", adminAuth(h.handleDelete))
	mux.HandleFunc("POST /api/v1/admin/catalog/{id}/deploy", adminAuth(h.handleDeploy))
}

func (h *CatalogHandler) handleList(w http.ResponseWriter, r *http.Request) {
	sess, _ := middleware.AdminFromContext(r.Context())
	apps, err := h.svc.ListApps(r.Context(), sess)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	middleware.WriteJSON(w, http.StatusOK, map[string]any{"apps": apps})
}

func (h *CatalogHandler) handleCreateCustomAPK(w http.ResponseWriter, r *http.Request) {
	sess, _ := middleware.AdminFromContext(r.Context())
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	var in domain.CreateCustomAPKInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		middleware.WriteError(w, http.StatusBadRequest, "json inválido")
		return
	}
	app, err := h.svc.RegisterCustomAPK(r.Context(), sess, in, clientIP(r))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	middleware.WriteJSON(w, http.StatusCreated, app)
}

func (h *CatalogHandler) handleCreatePlayStoreApp(w http.ResponseWriter, r *http.Request) {
	sess, _ := middleware.AdminFromContext(r.Context())
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	var in domain.CreatePlayStoreAppInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		middleware.WriteError(w, http.StatusBadRequest, "json inválido")
		return
	}
	app, err := h.svc.AddPlayStoreApp(r.Context(), sess, in, clientIP(r))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	middleware.WriteJSON(w, http.StatusCreated, app)
}

func (h *CatalogHandler) handlePlayStoreSearch(w http.ResponseWriter, r *http.Request) {
	sess, _ := middleware.AdminFromContext(r.Context())
	q := r.URL.Query().Get("q")
	results, err := h.svc.SearchPlayStore(r.Context(), sess, q)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	middleware.WriteJSON(w, http.StatusOK, map[string]any{"results": results})
}

func (h *CatalogHandler) handleUpdate(w http.ResponseWriter, r *http.Request) {
	sess, _ := middleware.AdminFromContext(r.Context())
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	var in domain.UpdateCatalogAppInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		middleware.WriteError(w, http.StatusBadRequest, "json inválido")
		return
	}
	app, err := h.svc.UpdateApp(r.Context(), sess, r.PathValue("id"), in, clientIP(r))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	middleware.WriteJSON(w, http.StatusOK, app)
}

func (h *CatalogHandler) handleDelete(w http.ResponseWriter, r *http.Request) {
	sess, _ := middleware.AdminFromContext(r.Context())
	if err := h.svc.DeleteApp(r.Context(), sess, r.PathValue("id"), clientIP(r)); err != nil {
		writeServiceError(w, err)
		return
	}
	middleware.WriteJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (h *CatalogHandler) handleDeploy(w http.ResponseWriter, r *http.Request) {
	sess, _ := middleware.AdminFromContext(r.Context())
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	var in domain.DeployCatalogAppInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		middleware.WriteError(w, http.StatusBadRequest, "json inválido")
		return
	}
	queued, err := h.svc.DeployAppToGroup(r.Context(), sess, r.PathValue("id"), in.GroupID, clientIP(r))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	middleware.WriteJSON(w, http.StatusOK, map[string]any{"queued": queued})
}
