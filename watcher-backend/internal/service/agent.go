package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/tercia/watcher-backend/internal/auth"
	"github.com/tercia/watcher-backend/internal/domain"
	"github.com/tercia/watcher-backend/internal/doorbell"
	"github.com/tercia/watcher-backend/internal/storage"
	"github.com/tercia/watcher-backend/internal/store"
)

const maxAgentUpdateAttempts = 3

type AgentReconcileStore interface {
	GetDeviceAgentReconcileState(ctx context.Context, deviceID string) (store.DeviceAgentReconcileRow, error)
	UpdateDeviceAgentReconcileState(ctx context.Context, deviceID, status string, targetCode int64, attempts int, nextAttemptAt *time.Time, lastError string) error
	EnqueueAutoAgentUpdate(ctx context.Context, deviceID string, payload json.RawMessage, ttl time.Duration) error
	FindFailedUpdateWatcherReason(ctx context.Context, deviceID string, commandIDs []string) (string, error)
}

type AgentService struct {
	store *store.Store
	hub   *doorbell.Hub
	r2    *storage.R2Client
}

func NewAgentService(st *store.Store, hub *doorbell.Hub) *AgentService {
	return &AgentService{store: st, hub: hub}
}

func (s *AgentService) WithR2(r2 *storage.R2Client) *AgentService {
	s.r2 = r2
	return s
}

func (s *AgentService) ListActiveCorporateContacts(ctx context.Context) ([]domain.CorporateContact, error) {
	return s.store.ListCorporateContacts(ctx, true)
}

func (s *AgentService) Enroll(ctx context.Context, in domain.EnrollInput) (domain.EnrollResult, error) {
	enrollTok := strings.TrimSpace(in.EnrollmentToken)
	if enrollTok == "" {
		return domain.EnrollResult{}, domain.ErrInvalidToken
	}

	deviceToken, err := auth.GenerateToken()
	if err != nil {
		return domain.EnrollResult{}, fmt.Errorf("generando token de dispositivo: %w", err)
	}

	enrollHash := auth.HashToken(enrollTok)
	deviceHash := auth.HashToken(deviceToken)

	var out domain.EnrollResult
	err = s.store.InTx(ctx, func(tx *store.Store) error {
		groupID, err := tx.ConsumeEnrollmentToken(ctx, enrollHash)
		if err != nil {
			return err
		}

		deviceID, err := tx.UpsertDeviceOnEnroll(ctx, groupID, deviceHash, in)
		if err != nil {
			return err
		}

		pol, err := tx.GetGroupPolicy(ctx, groupID)
		if err != nil {
			return err
		}

		_ = tx.InsertDeviceAudit(ctx, deviceID, "device_enrolled", deviceID, in.RemoteIP, map[string]any{
			"groupId":       groupID,
			"model":         in.Model,
			"sdk":           in.SDK,
			"isDeviceOwner": in.IsDeviceOwner,
		})

		out = domain.EnrollResult{
			DeviceID:    deviceID,
			DeviceToken: deviceToken,
			GroupID:     groupID,
			PolicyHash:  pol.PolicyHash,
			Policy:      pol.Policy,
			ServerTime:  time.Now().UTC(),
		}
		return nil
	})
	if err == nil && s.hub != nil {
		// Cierra cualquier stream previo atado al token anterior
		s.hub.Disconnect(out.DeviceID, "reenrolled")
	}
	return out, err
}

func (s *AgentService) Checkin(ctx context.Context, dev domain.DeviceIdentity, in domain.CheckinInput) (domain.CheckinResult, error) {
	now := time.Now().UTC()
	var clockOffset *int
	if in.DeviceTimeUnix != nil && *in.DeviceTimeUnix > 0 {
		diff := int(now.Unix() - *in.DeviceTimeUnix)
		clockOffset = &diff
	}

	var out domain.CheckinResult
	var unenrolledNow bool
	err := s.store.InTx(ctx, func(tx *store.Store) error {
		if err := tx.UpdateDeviceCheckin(ctx, dev.DeviceID, in, clockOffset); err != nil {
			return err
		}

		if in.Apps != nil {
			if err := tx.ReplaceDeviceApps(ctx, dev.DeviceID, in.Apps); err != nil {
				return err
			}
		}

		if len(in.CommandResults) > 0 {
			if err := tx.ApplyCommandResults(ctx, dev.DeviceID, in.CommandResults); err != nil {
				return err
			}
			if err := tx.PersistLocateCommandResults(ctx, dev.DeviceID, in.CommandResults); err != nil {
				return err
			}
			okIDs := make([]string, 0)
			for _, cr := range in.CommandResults {
				if cr.Status == "ok" && cr.CommandID != "" {
					okIDs = append(okIDs, cr.CommandID)
				}
			}
			if len(okIDs) > 0 {
				isUnenrollDone, err := tx.HasCompletedUnenrollCommand(ctx, dev.DeviceID, okIDs)
				if err != nil {
					return err
				}
				if isUnenrollDone {
					unenrolledAt, err := tx.FinalizeDeviceUnenroll(ctx, dev.DeviceID, "device_unenrolled")
					if err != nil {
						return err
					}
					_ = tx.InsertDeviceAudit(ctx, dev.DeviceID, "device_unenrolled_ack", dev.DeviceID, "", map[string]any{
						"unenrolledAt": unenrolledAt,
					})
					unenrolledNow = true
				}
			}
		}

		pol, err := tx.GetGroupPolicy(ctx, dev.GroupID)
		if err != nil {
			return err
		}

		if in.PolicyOutcomes != nil {
			if err := tx.ReplaceDevicePolicyOutcomes(ctx, dev.DeviceID, pol.PolicyHash, in.PolicyOutcomes); err != nil {
				return err
			}
		}

		devIdentity, err := tx.GetDeviceCheckinIdentity(ctx, dev.DeviceID)
		if err != nil {
			return err
		}

		if unenrolledNow {
			out = domain.CheckinResult{
				ServerTime:    now,
				Mode:          dev.Mode,
				DisplayName:   devIdentity.DisplayName,
				GroupName:     devIdentity.GroupName,
				AssignedUser:  devIdentity.AssignedUser,
				AssignedEmail: devIdentity.AssignedEmail,
				PolicyHash:    pol.PolicyHash,
				Commands:      []domain.Command{},
			}
			return nil
		}

		reconciledEnqueue, err := ReconcileAgentUpdate(ctx, tx, dev.DeviceID, in.CommandResults, now)
		if err != nil {
			return err
		}

		cmds, err := tx.DeliverPendingCommands(ctx, dev.DeviceID)
		if err != nil {
			return err
		}

		latestSyncID, latestContactsHash, err := tx.GetLatestContactsMeta(ctx)
		if err != nil {
			return err
		}

		out = domain.CheckinResult{
			ServerTime:           now,
			Mode:                 dev.Mode,
			DisplayName:          devIdentity.DisplayName,
			GroupName:            devIdentity.GroupName,
			AssignedUser:         devIdentity.AssignedUser,
			AssignedEmail:        devIdentity.AssignedEmail,
			PolicyHash:           pol.PolicyHash,
			ContactsSyncEnabled:  pol.SyncContacts,
			LatestContactsSyncID: latestSyncID,
			Commands:             cmds,
		}

		// Ahorra ancho de banda: solo envía el JSON de política si cambió respecto al hash aplicado
		if in.AppliedPolicyHash != pol.PolicyHash {
			out.Policy = s.presignPolicyAssets(ctx, pol.Policy)
		}
		if pol.SyncContacts && latestContactsHash != "" && in.ContactsHash != latestContactsHash {
			out.ContactsSyncAvailable = true
		}
		if reconciledEnqueue && s.hub != nil {
			s.hub.WakeDevice(dev.DeviceID, "update_watcher")
		}
		return nil
	})
	if err == nil && s.hub != nil {
		if unenrolledNow {
			s.hub.Disconnect(dev.DeviceID, "unenrolled")
			return out, nil
		}
		s.hub.RecordCheckin(dev.DeviceID)
	}
	return out, err
}

func (s *AgentService) SaveDiagnostics(ctx context.Context, deviceID string, payload json.RawMessage, sizeBytes int) (domain.DeviceDiagnostic, error) {
	var obj map[string]any
	if err := json.Unmarshal(payload, &obj); err != nil || obj == nil {
		return domain.DeviceDiagnostic{}, fmt.Errorf("%w: el diagnóstico debe ser un objeto JSON", domain.ErrBadInput)
	}
	return s.store.InsertDeviceDiagnostics(ctx, deviceID, payload, sizeBytes)
}

func agentRetryBackoff(attempts int) time.Duration {
	switch attempts {
	case 1:
		return 5 * time.Minute
	case 2:
		return 15 * time.Minute
	default:
		return 30 * time.Minute
	}
}

// ReconcileAgentUpdate evalúa el estado deseado de versión del grupo en cada check-in:
// - Si el equipo alcanzó targetCode, lo marca up_to_date.
// - Si está por debajo, respeta canal (targetCode > 0), no duplica órdenes activas
//   y aplica hasta 3 intentos con backoff creciente antes de marcar failed.
func ReconcileAgentUpdate(
	ctx context.Context,
	st AgentReconcileStore,
	deviceID string,
	commandResults []domain.CommandResult,
	now time.Time,
) (bool, error) {
	row, err := st.GetDeviceAgentReconcileState(ctx, deviceID)
	if err != nil {
		return false, err
	}
	if row.EnrollmentStatus != "" && row.EnrollmentStatus != "enrolled" {
		return false, nil
	}
	if row.GroupTargetCode <= 0 {
		return false, nil
	}

	if row.CurrentVersionCode >= row.GroupTargetCode {
		if row.UpdateStatus != "up_to_date" || row.TrackedTargetCode != row.GroupTargetCode || row.Attempts != 0 {
			if err := st.UpdateDeviceAgentReconcileState(ctx, deviceID, "up_to_date", row.GroupTargetCode, 0, nil, ""); err != nil {
				return false, err
			}
		}
		return false, nil
	}

	attempts := row.Attempts
	status := row.UpdateStatus
	nextAttemptAt := row.NextAttemptAt
	lastError := row.LastError
	if row.TrackedTargetCode != row.GroupTargetCode {
		attempts = 0
		status = "idle"
		nextAttemptAt = nil
		lastError = ""
	}

	failedCmdIDs := make([]string, 0)
	for _, cr := range commandResults {
		if cr.Status == "failed" && cr.CommandID != "" {
			failedCmdIDs = append(failedCmdIDs, cr.CommandID)
		}
	}
	if len(failedCmdIDs) > 0 {
		reason, err := st.FindFailedUpdateWatcherReason(ctx, deviceID, failedCmdIDs)
		if err != nil {
			return false, err
		}
		if reason != "" {
			if attempts >= maxAgentUpdateAttempts {
				if err := st.UpdateDeviceAgentReconcileState(ctx, deviceID, "failed", row.GroupTargetCode, attempts, nil, reason); err != nil {
					return false, err
				}
				return false, nil
			}
			waitUntil := now.Add(agentRetryBackoff(attempts))
			if err := st.UpdateDeviceAgentReconcileState(ctx, deviceID, "pending", row.GroupTargetCode, attempts, &waitUntil, reason); err != nil {
				return false, err
			}
			return false, nil
		}
	}

	if row.HasActiveUpdateCmd {
		return false, nil
	}
	if status == "failed" || attempts >= maxAgentUpdateAttempts {
		if status != "failed" {
			_ = st.UpdateDeviceAgentReconcileState(ctx, deviceID, "failed", row.GroupTargetCode, attempts, nil, lastError)
		}
		return false, nil
	}
	if nextAttemptAt != nil && now.Before(*nextAttemptAt) {
		return false, nil
	}

	payload, err := json.Marshal(map[string]any{
		"path":        "/public/watcher-latest.apk",
		"sha256":      strings.ToLower(row.GroupTargetSHA256),
		"versionCode": row.GroupTargetCode,
		"versionName": row.GroupTargetName,
	})
	if err != nil {
		return false, err
	}
	if err := st.EnqueueAutoAgentUpdate(ctx, deviceID, payload, updateCommandTTL); err != nil {
		return false, err
	}
	if err := st.UpdateDeviceAgentReconcileState(ctx, deviceID, "pending", row.GroupTargetCode, attempts+1, nil, ""); err != nil {
		return false, err
	}
	return true, nil
}

func (s *AgentService) presignPolicyAssets(ctx context.Context, raw json.RawMessage) json.RawMessage {
	if s.r2 == nil || !s.r2.Enabled() || len(raw) == 0 {
		return raw
	}
	var obj map[string]any
	if json.Unmarshal(raw, &obj) != nil || obj == nil {
		return raw
	}
	changed := false
	if key, ok := obj["wallpaper_object_key"].(string); ok && key != "" {
		if u, err := s.r2.PresignGet(ctx, key, time.Hour); err == nil {
			obj["wallpaper_url"] = u
			changed = true
		}
	}
	if apps, ok := obj["managedApps"].([]any); ok {
		for _, item := range apps {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if sp, _ := m["storageProvider"].(string); sp == "r2" {
				if key, _ := m["objectKey"].(string); key != "" {
					if u, err := s.r2.PresignGet(ctx, key, time.Hour); err == nil {
						m["url"] = u
						changed = true
					}
				}
			}
		}
	}
	if !changed {
		return raw
	}
	b, err := json.Marshal(obj)
	if err != nil {
		return raw
	}
	return b
}