package integrations

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/tercia/watcher-backend/internal/api/middleware"
	"github.com/tercia/watcher-backend/internal/domain"
	"github.com/tercia/watcher-backend/internal/doorbell"
)

type ContactSyncStore interface {
	SyncCorporateContacts(ctx context.Context, fullSync bool, contacts []domain.ADSyncContactInput) (created, updated, deactivated int, err error)
	ListAllDeviceIDs(ctx context.Context) ([]string, error)
	EnqueueCommandBatch(ctx context.Context, kind, label string, deviceIDs []string, payload json.RawMessage, ttl time.Duration) (int, error)
}

type ADSyncHandler struct {
	token  string
	store  ContactSyncStore
	hub    *doorbell.Hub
	logger *slog.Logger
}

func NewADSyncHandler(token string, st ContactSyncStore, hub *doorbell.Hub, logger *slog.Logger) *ADSyncHandler {
	if logger == nil {
		logger = slog.Default()
	}
	return &ADSyncHandler{
		token:  token,
		store:  st,
		hub:    hub,
		logger: logger,
	}
}

func (h *ADSyncHandler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/integrations/ad/sync", h.handleSync)
}

func (h *ADSyncHandler) handleSync(w http.ResponseWriter, r *http.Request) {
	if strings.TrimSpace(h.token) == "" {
		middleware.WriteError(w, http.StatusServiceUnavailable,
			"AD Sync no configurado: falta la variable de entorno WATCHER_AD_SYNC_TOKEN")
		return
	}
	if !h.authorized(r) {
		middleware.WriteError(w, http.StatusUnauthorized, "token de AD Sync inválido")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 8<<20)
	var in domain.ADSyncInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		middleware.WriteError(w, http.StatusBadRequest, "json inválido")
		return
	}

	for _, c := range in.Contacts {
		if strings.TrimSpace(c.ExternalID) == "" || strings.TrimSpace(c.FullName) == "" {
			middleware.WriteError(w, http.StatusBadRequest, "cada contacto requiere externalId y fullName")
			return
		}
	}

	created, updated, deactivated, err := h.store.SyncCorporateContacts(r.Context(), in.FullSync, in.Contacts)
	if err != nil {
		h.logger.Error("ad_sync_failed", "error", err)
		middleware.WriteError(w, http.StatusInternalServerError, "error al sincronizar contactos")
		return
	}

	enqueuedDevices := 0
	if created+updated+deactivated > 0 {
		deviceIDs, err := h.store.ListAllDeviceIDs(r.Context())
		if err != nil {
			h.logger.Error("ad_sync_list_devices_failed", "error", err)
			middleware.WriteError(w, http.StatusInternalServerError, "contactos guardados pero falló el listado de dispositivos")
			return
		}
		if len(deviceIDs) > 0 {
			queued, err := h.store.EnqueueCommandBatch(
				r.Context(),
				"sync_contacts",
				"ad-sync",
				deviceIDs,
				json.RawMessage(`{}`),
				72*time.Hour,
			)
			if err != nil {
				h.logger.Error("ad_sync_enqueue_failed", "error", err)
				middleware.WriteError(w, http.StatusInternalServerError, "contactos guardados pero falló el encolamiento de sync_contacts")
				return
			}
			enqueuedDevices = queued
			if h.hub != nil {
				for _, id := range deviceIDs {
					h.hub.WakeDevice(id, "sync_contacts")
				}
			}
		}
	}

	middleware.WriteJSON(w, http.StatusOK, domain.ADSyncResult{
		Created:         created,
		Updated:         updated,
		Deactivated:     deactivated,
		EnqueuedDevices: enqueuedDevices,
	})
}

func (h *ADSyncHandler) authorized(r *http.Request) bool {
	const prefix = "Bearer "
	auth := r.Header.Get("Authorization")
	if len(auth) <= len(prefix) || !strings.EqualFold(auth[:len(prefix)], prefix) {
		return false
	}
	got := strings.TrimSpace(auth[len(prefix):])
	want := strings.TrimSpace(h.token)
	return subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}
