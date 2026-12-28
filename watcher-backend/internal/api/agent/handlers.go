package agent

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"

	"github.com/tercia/watcher-backend/internal/api/middleware"
	"github.com/tercia/watcher-backend/internal/domain"
	"github.com/tercia/watcher-backend/internal/service"
)

type Handler struct {
	svc *service.AgentService
}

func NewHandler(svc *service.AgentService) *Handler {
	return &Handler{svc: svc}
}

func (h *Handler) RegisterRoutes(mux *http.ServeMux, deviceAuth func(http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("POST /api/v1/enroll", h.handleEnroll)
	mux.HandleFunc("POST /api/v1/checkin", deviceAuth(h.handleCheckin))
}

func (h *Handler) handleEnroll(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20) // 1 MB máx.
	var in domain.EnrollInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		middleware.WriteError(w, http.StatusBadRequest, "json inválido")
		return
	}
	in.RemoteIP = clientIP(r)

	res, err := h.svc.Enroll(r.Context(), in)
	if err != nil {
		switch {
		case errors.Is(err, domain.ErrInvalidToken):
			middleware.WriteError(w, http.StatusUnauthorized, err.Error())
		case errors.Is(err, domain.ErrTokenExpired), errors.Is(err, domain.ErrTokenExhausted):
			middleware.WriteError(w, http.StatusForbidden, err.Error())
		default:
			middleware.WriteError(w, http.StatusInternalServerError, "error en enrolamiento")
		}
		return
	}

	middleware.WriteJSON(w, http.StatusCreated, res)
}

func (h *Handler) handleCheckin(w http.ResponseWriter, r *http.Request) {
	dev, ok := middleware.DeviceFromContext(r.Context())
	if !ok {
		middleware.WriteError(w, http.StatusUnauthorized, "dispositivo no autenticado")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 4<<20) // 4 MB máx. (inventario de apps)
	var in domain.CheckinInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		middleware.WriteError(w, http.StatusBadRequest, "json inválido")
		return
	}

	res, err := h.svc.Checkin(r.Context(), dev, in)
	if err != nil {
		middleware.WriteError(w, http.StatusInternalServerError, "error en check-in")
		return
	}

	middleware.WriteJSON(w, http.StatusOK, res)
}

func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		return xff
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}