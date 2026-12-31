package console

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/tercia/watcher-backend/internal/api/middleware"
	"github.com/tercia/watcher-backend/internal/domain"
	"github.com/tercia/watcher-backend/internal/service"
)

type FleetHandler struct {
	svc *service.FleetService
}

func NewFleetHandler(svc *service.FleetService) *FleetHandler {
	return &FleetHandler{svc: svc}
}

func (h *FleetHandler) RegisterRoutes(mux *http.ServeMux, adminAuth func(http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("GET /api/v1/admin/groups", adminAuth(h.handleListGroups))
	mux.HandleFunc("POST /api/v1/admin/groups/{id}/update-agent", adminAuth(h.handleUpdateGroupAgent))
	mux.HandleFunc("POST /api/v1/admin/groups/{id}/promote-release", adminAuth(h.handlePromoteGroupRelease))
	mux.HandleFunc("GET /api/v1/admin/releases/status", adminAuth(h.handleReleasesStatus))

	mux.HandleFunc("GET /api/v1/admin/devices", adminAuth(h.handleListDevices))
	mux.HandleFunc("GET /api/v1/admin/devices/{id}", adminAuth(h.handleGetDevice))
	mux.HandleFunc("PATCH /api/v1/admin/devices/{id}", adminAuth(h.handleUpdateDevice))
	mux.HandleFunc("DELETE /api/v1/admin/devices/{id}", adminAuth(h.handleDeleteDevice))
	mux.HandleFunc("POST /api/v1/admin/devices/{id}/unenroll", adminAuth(h.handleUnenrollDevice))
	mux.HandleFunc("POST /api/v1/admin/devices/{id}/commands", adminAuth(h.handleEnqueueCommand))
	mux.HandleFunc("POST /api/v1/admin/devices/{id}/update-agent", adminAuth(h.handleUpdateDeviceAgent))

	mux.HandleFunc("GET /api/v1/admin/enrollment-tokens", adminAuth(h.handleListEnrollmentTokens))
	mux.HandleFunc("POST /api/v1/admin/enrollment-tokens", adminAuth(h.handleCreateEnrollmentToken))
	mux.HandleFunc("POST /api/v1/admin/enrollment-tokens/{hash}/revoke", adminAuth(h.handleRevokeEnrollmentToken))
	mux.HandleFunc("GET /api/v1/admin/devices/{id}/locations", adminAuth(h.handleListDeviceLocations))
	mux.HandleFunc("GET /api/v1/admin/devices/{id}/diagnostics", adminAuth(h.handleListDeviceDiagnostics))
}

func (h *FleetHandler) handleListGroups(w http.ResponseWriter, r *http.Request) {
	sess, _ := middleware.AdminFromContext(r.Context())
	groups, err := h.svc.ListGroups(r.Context(), sess)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	middleware.WriteJSON(w, http.StatusOK, map[string]any{"groups": groups})
}

func (h *FleetHandler) handleListDevices(w http.ResponseWriter, r *http.Request) {
	sess, _ := middleware.AdminFromContext(r.Context())
	q := r.URL.Query()
	devices, err := h.svc.ListDevices(r.Context(), sess, q.Get("groupId"), q.Get("q"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	middleware.WriteJSON(w, http.StatusOK, map[string]any{"devices": devices})
}

func (h *FleetHandler) handleGetDevice(w http.ResponseWriter, r *http.Request) {
	sess, _ := middleware.AdminFromContext(r.Context())
	detail, err := h.svc.GetDeviceDetail(r.Context(), sess, r.PathValue("id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	middleware.WriteJSON(w, http.StatusOK, detail)
}

func (h *FleetHandler) handleUpdateDevice(w http.ResponseWriter, r *http.Request) {
	sess, _ := middleware.AdminFromContext(r.Context())
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	var in domain.UpdateDeviceInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		middleware.WriteError(w, http.StatusBadRequest, "json inválido")
		return
	}
	updated, err := h.svc.UpdateDevice(r.Context(), sess, r.PathValue("id"), in, clientIP(r))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	middleware.WriteJSON(w, http.StatusOK, updated)
}

func (h *FleetHandler) handleDeleteDevice(w http.ResponseWriter, r *http.Request) {
	sess, _ := middleware.AdminFromContext(r.Context())
	if err := h.svc.DeleteDevice(r.Context(), sess, r.PathValue("id"), clientIP(r)); err != nil {
		writeServiceError(w, err)
		return
	}
	middleware.WriteJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (h *FleetHandler) handleUnenrollDevice(w http.ResponseWriter, r *http.Request) {
	sess, _ := middleware.AdminFromContext(r.Context())
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	var in domain.UnenrollDeviceInput
	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil && !errors.Is(err, io.EOF) {
			middleware.WriteError(w, http.StatusBadRequest, "json inválido")
			return
		}
	}
	res, err := h.svc.UnenrollDevice(r.Context(), sess, r.PathValue("id"), in.Force, clientIP(r))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	middleware.WriteJSON(w, http.StatusOK, res)
}

func (h *FleetHandler) handleEnqueueCommand(w http.ResponseWriter, r *http.Request) {
	sess, _ := middleware.AdminFromContext(r.Context())
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	var in domain.EnqueueCommandInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		middleware.WriteError(w, http.StatusBadRequest, "json inválido")
		return
	}
	cmd, err := h.svc.EnqueueCommand(r.Context(), sess, r.PathValue("id"), in, clientIP(r))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	middleware.WriteJSON(w, http.StatusCreated, cmd)
}

func (h *FleetHandler) handleListEnrollmentTokens(w http.ResponseWriter, r *http.Request) {
	sess, _ := middleware.AdminFromContext(r.Context())
	tokens, err := h.svc.ListEnrollmentTokens(r.Context(), sess)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	middleware.WriteJSON(w, http.StatusOK, map[string]any{"tokens": tokens})
}

func (h *FleetHandler) handleCreateEnrollmentToken(w http.ResponseWriter, r *http.Request) {
	sess, _ := middleware.AdminFromContext(r.Context())
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	var in domain.CreateEnrollmentTokenInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		middleware.WriteError(w, http.StatusBadRequest, "json inválido")
		return
	}
	res, err := h.svc.CreateEnrollmentToken(r.Context(), sess, in, clientIP(r))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	middleware.WriteJSON(w, http.StatusCreated, res)
}

func (h *FleetHandler) handleRevokeEnrollmentToken(w http.ResponseWriter, r *http.Request) {
	sess, _ := middleware.AdminFromContext(r.Context())
	if err := h.svc.RevokeEnrollmentToken(r.Context(), sess, r.PathValue("hash"), clientIP(r)); err != nil {
		writeServiceError(w, err)
		return
	}
	middleware.WriteJSON(w, http.StatusOK, map[string]string{"status": "revoked"})
}

func (h *FleetHandler) handleListDeviceLocations(w http.ResponseWriter, r *http.Request) {
	sess, _ := middleware.AdminFromContext(r.Context())
	limit := 50
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = n
		}
	}
	locs, err := h.svc.ListDeviceLocations(r.Context(), sess, r.PathValue("id"), limit)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	middleware.WriteJSON(w, http.StatusOK, map[string]any{"locations": locs})
}

func (h *FleetHandler) handleListDeviceDiagnostics(w http.ResponseWriter, r *http.Request) {
	sess, _ := middleware.AdminFromContext(r.Context())
	limit := 10
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = n
		}
	}
	diags, err := h.svc.ListDeviceDiagnostics(r.Context(), sess, r.PathValue("id"), limit, clientIP(r))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	middleware.WriteJSON(w, http.StatusOK, map[string]any{"diagnostics": diags})
}

func (h *FleetHandler) handleUpdateDeviceAgent(w http.ResponseWriter, r *http.Request) {
	sess, _ := middleware.AdminFromContext(r.Context())
	res, err := h.svc.EnqueueDeviceAgentUpdate(r.Context(), sess, r.PathValue("id"), clientIP(r))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	middleware.WriteJSON(w, http.StatusOK, res)
}

func (h *FleetHandler) handleUpdateGroupAgent(w http.ResponseWriter, r *http.Request) {
	sess, _ := middleware.AdminFromContext(r.Context())
	res, err := h.svc.EnqueueGroupAgentUpdate(r.Context(), sess, r.PathValue("id"), clientIP(r))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	middleware.WriteJSON(w, http.StatusOK, res)
}

func (h *FleetHandler) handleReleasesStatus(w http.ResponseWriter, r *http.Request) {
	sess, _ := middleware.AdminFromContext(r.Context())
	res, err := h.svc.GetReleasesStatus(r.Context(), sess)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	middleware.WriteJSON(w, http.StatusOK, res)
}

func (h *FleetHandler) handlePromoteGroupRelease(w http.ResponseWriter, r *http.Request) {
	sess, _ := middleware.AdminFromContext(r.Context())
	res, err := h.svc.PromoteReleaseToGroup(r.Context(), sess, r.PathValue("id"), clientIP(r))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	middleware.WriteJSON(w, http.StatusOK, res)
}

func writeServiceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, domain.ErrReauthRequired):
		middleware.WriteJSON(w, http.StatusForbidden, map[string]string{
			"error":   "reauth_required",
			"message": err.Error(),
		})
	case errors.Is(err, domain.ErrForbidden):
		middleware.WriteError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, domain.ErrNotFound):
		middleware.WriteError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, domain.ErrBadInput):
		middleware.WriteError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, domain.ErrConflict):
		middleware.WriteError(w, http.StatusConflict, err.Error())
	default:
		middleware.WriteError(w, http.StatusInternalServerError, "error interno del servidor")
	}
}