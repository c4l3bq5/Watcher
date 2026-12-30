package console

import (
	"encoding/json"
	"net/http"

	"github.com/tercia/watcher-backend/internal/api/middleware"
	"github.com/tercia/watcher-backend/internal/domain"
	"github.com/tercia/watcher-backend/internal/service"
)

type GroupsHandler struct {
	svc *service.GroupsService
}

func NewGroupsHandler(svc *service.GroupsService) *GroupsHandler {
	return &GroupsHandler{svc: svc}
}

func (h *GroupsHandler) RegisterRoutes(mux *http.ServeMux, adminAuth func(http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("POST /api/v1/admin/groups", adminAuth(h.handleCreateGroup))
	mux.HandleFunc("GET /api/v1/admin/groups/{id}", adminAuth(h.handleGetGroup))
	mux.HandleFunc("PATCH /api/v1/admin/groups/{id}", adminAuth(h.handleUpdateGroup))
	mux.HandleFunc("PUT /api/v1/admin/groups/{id}/policy", adminAuth(h.handleUpdatePolicy))
	mux.HandleFunc("POST /api/v1/admin/groups/{id}/policy/rollback", adminAuth(h.handleRollbackPolicy))
}

func (h *GroupsHandler) handleCreateGroup(w http.ResponseWriter, r *http.Request) {
	sess, _ := middleware.AdminFromContext(r.Context())
	r.Body = http.MaxBytesReader(w, r.Body, 128<<10)
	var in domain.CreateGroupInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		middleware.WriteError(w, http.StatusBadRequest, "json inválido")
		return
	}
	res, err := h.svc.CreateGroup(r.Context(), sess, in, clientIP(r))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	middleware.WriteJSON(w, http.StatusCreated, res)
}

func (h *GroupsHandler) handleGetGroup(w http.ResponseWriter, r *http.Request) {
	sess, _ := middleware.AdminFromContext(r.Context())
	res, err := h.svc.GetGroupDetail(r.Context(), sess, r.PathValue("id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	middleware.WriteJSON(w, http.StatusOK, res)
}

func (h *GroupsHandler) handleUpdateGroup(w http.ResponseWriter, r *http.Request) {
	sess, _ := middleware.AdminFromContext(r.Context())
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	var in domain.UpdateGroupInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		middleware.WriteError(w, http.StatusBadRequest, "json inválido")
		return
	}
	res, err := h.svc.UpdateGroup(r.Context(), sess, r.PathValue("id"), in, clientIP(r))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	middleware.WriteJSON(w, http.StatusOK, res)
}

func (h *GroupsHandler) handleUpdatePolicy(w http.ResponseWriter, r *http.Request) {
	sess, _ := middleware.AdminFromContext(r.Context())
	r.Body = http.MaxBytesReader(w, r.Body, 256<<10)
	var in domain.UpdatePolicyInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		middleware.WriteError(w, http.StatusBadRequest, "json inválido")
		return
	}
	res, err := h.svc.UpdatePolicy(r.Context(), sess, r.PathValue("id"), in, clientIP(r))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	middleware.WriteJSON(w, http.StatusOK, res)
}

func (h *GroupsHandler) handleRollbackPolicy(w http.ResponseWriter, r *http.Request) {
	sess, _ := middleware.AdminFromContext(r.Context())
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	var in domain.RollbackPolicyInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		middleware.WriteError(w, http.StatusBadRequest, "json inválido")
		return
	}
	res, err := h.svc.RollbackPolicy(r.Context(), sess, r.PathValue("id"), in.Version, clientIP(r))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	middleware.WriteJSON(w, http.StatusOK, res)
}