package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net"
	"net/http"
	"time"

	"github.com/tercia/watcher-backend/internal/api/middleware"
	"github.com/tercia/watcher-backend/internal/domain"
	"github.com/tercia/watcher-backend/internal/doorbell"
	"github.com/tercia/watcher-backend/internal/service"
)

const (
	ssePingInterval = 45 * time.Second
	sseWriteTimeout = 10 * time.Second
)

type Handler struct {
	svc *service.AgentService
	hub *doorbell.Hub
}

func NewHandler(svc *service.AgentService, hub *doorbell.Hub) *Handler {
	return &Handler{svc: svc, hub: hub}
}

func (h *Handler) RegisterRoutes(mux *http.ServeMux, deviceAuth func(http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("POST /api/v1/enroll", h.handleEnroll)
	mux.HandleFunc("POST /api/v1/checkin", deviceAuth(h.handleCheckin))
	mux.HandleFunc("GET /api/v1/stream", deviceAuth(h.handleStream))
	mux.HandleFunc("GET /api/v1/agent/contacts", deviceAuth(h.handleContacts))
	mux.HandleFunc("POST /api/v1/agent/diagnostics", deviceAuth(h.handleDiagnostics))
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
		slog.Error("checkin_error",
			"req_id", middleware.RequestIDFromContext(r.Context()),
			"device_id", dev.DeviceID,
			"error", err.Error(),
		)
		middleware.WriteError(w, http.StatusInternalServerError, "error en check-in")
		return
	}

	middleware.WriteJSON(w, http.StatusOK, res)
}

func (h *Handler) handleStream(w http.ResponseWriter, r *http.Request) {
	dev, ok := middleware.DeviceFromContext(r.Context())
	if !ok {
		middleware.WriteError(w, http.StatusUnauthorized, "dispositivo no autenticado")
		return
	}
	if h.hub == nil {
		middleware.WriteError(w, http.StatusServiceUnavailable, "stream no disponible")
		return
	}

	sess, ok := h.hub.Subscribe(dev.DeviceID, dev.GroupID)
	if !ok {
		middleware.WriteError(w, http.StatusServiceUnavailable, "servidor reiniciando")
		return
	}
	defer sess.Unsubscribe()

w.Header().Set("Content-Type", "text/event-stream")
w.Header().Set("Cache-Control", "no-cache, no-transform")
w.Header().Set("Connection", "keep-alive")
w.Header().Set("X-Accel-Buffering", "no")
	if r.ProtoMajor == 1 {
		w.Header().Set("Connection", "keep-alive")
	}
	w.WriteHeader(http.StatusOK)

	rc := http.NewResponseController(w)
	writeSSE := func(payload string) error {
		_ = rc.SetWriteDeadline(time.Now().Add(sseWriteTimeout))
		defer func() { _ = rc.SetWriteDeadline(time.Time{}) }()
		if _, err := fmt.Fprint(w, payload); err != nil {
			return err
		}
		return rc.Flush()
	}

	// retry con jitter (4-8 s) para evitar avalanchas tras reinicios
	retryMs := 4000 + rand.IntN(4000)
	if err := writeSSE(fmt.Sprintf("retry: %d\n: connected\n\n", retryMs)); err != nil {
		sess.SetDisconnectReason("write_error")
		return
	}

	ticker := time.NewTicker(ssePingInterval)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			sess.SetDisconnectReason("client_closed")
			return
		case <-sess.Done:
			return
		case ev := <-sess.Ch:
			data, _ := json.Marshal(map[string]string{"reason": ev.Reason})
			if err := writeSSE(fmt.Sprintf("event: sync\ndata: %s\n\n", data)); err != nil {
				sess.SetDisconnectReason("write_error")
				return
			}
		case <-ticker.C:
			if err := writeSSE(": ping\n\n"); err != nil {
				sess.SetDisconnectReason("ping_error")
				return
			}
		}
	}
}

func (h *Handler) handleContacts(w http.ResponseWriter, r *http.Request) {
	if _, ok := middleware.DeviceFromContext(r.Context()); !ok {
		middleware.WriteError(w, http.StatusUnauthorized, "dispositivo no autenticado")
		return
	}
	contacts, err := h.svc.ListActiveCorporateContacts(r.Context())
	if err != nil {
		slog.Error("agent_contacts_error",
			"req_id", middleware.RequestIDFromContext(r.Context()),
			"error", err.Error(),
		)
		middleware.WriteError(w, http.StatusInternalServerError, "error al consultar directorio de contactos")
		return
	}
	middleware.WriteJSON(w, http.StatusOK, map[string]any{"contacts": contacts})
}

const maxDiagnosticsBytes = 256 << 10

func (h *Handler) handleDiagnostics(w http.ResponseWriter, r *http.Request) {
	dev, ok := middleware.DeviceFromContext(r.Context())
	if !ok {
		middleware.WriteError(w, http.StatusUnauthorized, "dispositivo no autenticado")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxDiagnosticsBytes)
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			middleware.WriteError(w, http.StatusRequestEntityTooLarge, "paquete de diagnóstico excede 256 KB")
			return
		}
		middleware.WriteError(w, http.StatusBadRequest, "no se pudo leer el cuerpo del diagnóstico")
		return
	}
	diag, err := h.svc.SaveDiagnostics(r.Context(), dev.DeviceID, json.RawMessage(raw), len(raw))
	if err != nil {
		if errors.Is(err, domain.ErrBadInput) {
			middleware.WriteError(w, http.StatusBadRequest, err.Error())
			return
		}
		slog.Error("agent_diagnostics_error", "device_id", dev.DeviceID, "error", err)
		middleware.WriteError(w, http.StatusInternalServerError, "no se pudo guardar el diagnóstico")
		return
	}
	middleware.WriteJSON(w, http.StatusCreated, map[string]any{
		"id":        diag.ID,
		"sizeBytes": diag.SizeBytes,
		"createdAt": diag.CreatedAt,
	})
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