package service

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/tercia/watcher-backend/internal/auth"
	"github.com/tercia/watcher-backend/internal/domain"
	"github.com/tercia/watcher-backend/internal/doorbell"
	"github.com/tercia/watcher-backend/internal/store"
)

type LatestReleaseProvider interface {
	GetLatestReleaseMeta(ctx context.Context) (LatestReleaseMeta, error)
}

type FleetService struct {
	store    *store.Store
	auth     *AdminAuthService
	hub      *doorbell.Hub
	releases LatestReleaseProvider
}

func NewFleetService(st *store.Store, authSvc *AdminAuthService, hub *doorbell.Hub) *FleetService {
	return &FleetService{store: st, auth: authSvc, hub: hub}
}

func (s *FleetService) WithReleaseProvider(p LatestReleaseProvider) *FleetService {
	s.releases = p
	return s
}

func (s *FleetService) applyLiveStatus(dev *domain.DeviceSummary) {
	if s.hub == nil {
		return
	}
	st := s.hub.SnapshotDevice(dev.ID)
	dev.OnlineNow = st.OnlineNow
	dev.StreamConnectedAt = st.StreamConnectedAt
	dev.LastDisconnectAt = st.LastDisconnectAt
	dev.LastDisconnectReason = st.LastDisconnectReason
}

func (s *FleetService) ListGroups(ctx context.Context, sess domain.AdminSession) ([]domain.GroupSummary, error) {
	all, allowed := sess.AllowedGroupIDs("groups.read")
	if !all && len(allowed) == 0 {
		return nil, domain.ErrForbidden
	}
	return s.store.ListGroups(ctx, all, allowed)
}

func (s *FleetService) ListDevices(ctx context.Context, sess domain.AdminSession, groupID, search string) ([]domain.DeviceSummary, error) {
	all, allowed := sess.AllowedGroupIDs("devices.read")
	if !all && len(allowed) == 0 {
		return nil, domain.ErrForbidden
	}
	devs, err := s.store.ListDevices(ctx, all, allowed, strings.TrimSpace(groupID), strings.TrimSpace(search))
	if err != nil {
		return nil, err
	}
	for i := range devs {
		s.applyLiveStatus(&devs[i])
	}
	return devs, nil
}

func (s *FleetService) GetDeviceDetail(ctx context.Context, sess domain.AdminSession, deviceID string) (domain.DeviceDetail, error) {
	dev, err := s.store.GetDeviceSummary(ctx, deviceID)
	if err != nil {
		return domain.DeviceDetail{}, err
	}
	if err := s.auth.Authorize(ctx, sess, "devices.read", dev.GroupID); err != nil {
		return domain.DeviceDetail{}, err
	}
	s.applyLiveStatus(&dev)

	apps, err := s.store.ListDeviceApps(ctx, dev.ID)
	if err != nil {
		return domain.DeviceDetail{}, err
	}
	cmds, err := s.store.ListDeviceCommands(ctx, dev.ID, 30)
	if err != nil {
		return domain.DeviceDetail{}, err
	}

	latestLoc, err := s.store.GetLatestDeviceLocation(ctx, dev.ID)
	if err != nil {
		return domain.DeviceDetail{}, err
	}
	outcomes, err := s.store.ListDevicePolicyOutcomes(ctx, dev.ID)
	if err != nil {
		return domain.DeviceDetail{}, err
	}

	return domain.DeviceDetail{
		DeviceSummary:  dev,
		Apps:           apps,
		RecentCommands: cmds,
		LatestLocation: latestLoc,
		PolicyOutcomes: outcomes,
	}, nil
}

func (s *FleetService) UpdateDevice(ctx context.Context, sess domain.AdminSession, deviceID string, in domain.UpdateDeviceInput, ip string) (domain.DeviceSummary, error) {
	dev, err := s.store.GetDeviceSummary(ctx, deviceID)
	if err != nil {
		return domain.DeviceSummary{}, err
	}

	var nextGroup string
	if in.DisplayName != nil {
		if err := s.auth.Authorize(ctx, sess, "devices.edit", dev.GroupID); err != nil {
			return domain.DeviceSummary{}, err
		}
		trimmed := strings.TrimSpace(*in.DisplayName)
		in.DisplayName = &trimmed
	}
	if in.AssignedUser != nil || in.AssignedEmail != nil {
		if err := s.auth.Authorize(ctx, sess, "devices.edit", dev.GroupID); err != nil {
			return domain.DeviceSummary{}, err
		}
		if in.AssignedUser != nil {
			t := strings.TrimSpace(*in.AssignedUser)
			in.AssignedUser = &t
		}
		if in.AssignedEmail != nil {
			t := strings.TrimSpace(*in.AssignedEmail)
			in.AssignedEmail = &t
		}
	}
	if in.GroupID != nil && strings.TrimSpace(*in.GroupID) != "" && strings.TrimSpace(*in.GroupID) != dev.GroupID {
		nextGroup = strings.TrimSpace(*in.GroupID)
		if err := s.auth.Authorize(ctx, sess, "devices.move", dev.GroupID); err != nil {
			return domain.DeviceSummary{}, err
		}
		if err := s.auth.Authorize(ctx, sess, "devices.move", nextGroup); err != nil {
			return domain.DeviceSummary{}, err
		}
		exists, err := s.store.GroupExists(ctx, nextGroup)
		if err != nil {
			return domain.DeviceSummary{}, err
		}
		if !exists {
			return domain.DeviceSummary{}, domain.ErrNotFound
		}
	}
	if in.DisplayName == nil && in.AssignedUser == nil && in.AssignedEmail == nil && nextGroup == "" {
		s.applyLiveStatus(&dev)
		return dev, nil
	}

	err = s.store.InTx(ctx, func(tx *store.Store) error {
		if err := tx.UpdateDevice(ctx, dev.ID, in.DisplayName, nextGroup, in.AssignedUser, in.AssignedEmail); err != nil {
			return err
		}
		return tx.InsertAdminAudit(ctx, sess.User, "update_device", dev.ID, ip, map[string]any{
			"displayName":   in.DisplayName,
			"assignedUser":  in.AssignedUser,
			"assignedEmail": in.AssignedEmail,
			"fromGroupId":   dev.GroupID,
			"toGroupId":     nextGroup,
		})
	})
	if err != nil {
		return domain.DeviceSummary{}, err
	}
	if nextGroup != "" && s.hub != nil {
		s.hub.UpdateGroupAndWake(dev.ID, nextGroup, "policy")
	}

	updated, err := s.store.GetDeviceSummary(ctx, dev.ID)
	if err != nil {
		return domain.DeviceSummary{}, err
	}
	s.applyLiveStatus(&updated)
	return updated, nil
}

func (s *FleetService) DeleteDevice(ctx context.Context, sess domain.AdminSession, deviceID, ip string) error {
	dev, err := s.store.GetDeviceSummary(ctx, deviceID)
	if err != nil {
		return err
	}
	if err := s.auth.Authorize(ctx, sess, "devices.delete", dev.GroupID); err != nil {
		return err
	}

	err = s.store.InTx(ctx, func(tx *store.Store) error {
		if err := tx.DeleteDevice(ctx, dev.ID); err != nil {
			return err
		}
		return tx.InsertAdminAudit(ctx, sess.User, "delete_device", dev.ID, ip, map[string]any{
			"groupId":    dev.GroupID,
			"hardwareId": dev.HardwareID,
		})
	})
	if err == nil && s.hub != nil {
		s.hub.Disconnect(dev.ID, "device_deleted")
	}
	return err
}

func permissionForCommand(cmdType string) (string, bool) {
	switch cmdType {
	case "lock":
		return "devices.lock", true
	case "wipe":
		return "devices.wipe", true
	case "release_owner":
		return "devices.release_owner", true
	case "override_public", "override_end":
		return "devices.override", true
	case "collect_diagnostics":
		return "devices.diagnostics", true
	case "locate", "force_checkin", "sync_policy", "sync_contacts", "install_app", "uninstall_app", "reboot":
		return "devices.command", true
	default:
		return "", false
	}
}

func (s *FleetService) EnqueueCommand(ctx context.Context, sess domain.AdminSession, deviceID string, in domain.EnqueueCommandInput, ip string) (domain.DeviceCommand, error) {
	cmdType := strings.TrimSpace(in.Type)
	perm, ok := permissionForCommand(cmdType)
	if !ok {
		return domain.DeviceCommand{}, fmt.Errorf("%w: tipo de comando no soportado", domain.ErrBadInput)
	}

	dev, err := s.store.GetDeviceSummary(ctx, deviceID)
	if err != nil {
		return domain.DeviceCommand{}, err
	}
	if err := s.auth.Authorize(ctx, sess, perm, dev.GroupID); err != nil {
		return domain.DeviceCommand{}, err
	}

	ttl := 24 * time.Hour
	if in.TTLSeconds > 0 {
		ttl = time.Duration(in.TTLSeconds) * time.Second
	}
	expiresAt := time.Now().UTC().Add(ttl)

	var created domain.DeviceCommand
	err = s.store.InTx(ctx, func(tx *store.Store) error {
		var err error
		created, err = tx.CreateCommand(ctx, dev.ID, sess.User.ID, cmdType, in.Payload, expiresAt)
		if err != nil {
			return err
		}
		return tx.InsertAdminAudit(ctx, sess.User, "enqueue_command", dev.ID, ip, map[string]any{
			"commandId": created.ID,
			"type":      cmdType,
			"groupId":   dev.GroupID,
		})
	})
	if err == nil && s.hub != nil {
		s.hub.WakeDevice(dev.ID, "command")
	}
	return created, err
}

func (s *FleetService) CreateEnrollmentToken(ctx context.Context, sess domain.AdminSession, in domain.CreateEnrollmentTokenInput, ip string) (domain.CreateEnrollmentTokenResult, error) {
	groupID := strings.TrimSpace(in.GroupID)
	if groupID == "" {
		return domain.CreateEnrollmentTokenResult{}, fmt.Errorf("%w: groupId requerido", domain.ErrBadInput)
	}
	if err := s.auth.Authorize(ctx, sess, "enrollment.create", groupID); err != nil {
		return domain.CreateEnrollmentTokenResult{}, err
	}

	exists, err := s.store.GroupExists(ctx, groupID)
	if err != nil {
		return domain.CreateEnrollmentTokenResult{}, err
	}
	if !exists {
		return domain.CreateEnrollmentTokenResult{}, domain.ErrNotFound
	}

	maxUses := in.MaxUses
	if maxUses <= 0 {
		maxUses = 1
	}
	ttlHours := in.TTLHours
	if ttlHours <= 0 {
		ttlHours = 24
	}
	expiresAt := time.Now().UTC().Add(time.Duration(ttlHours) * time.Hour)

	rawToken, err := auth.GenerateToken()
	if err != nil {
		return domain.CreateEnrollmentTokenResult{}, err
	}
	hash := auth.HashToken(rawToken)
	hashHex := hex.EncodeToString(hash)

	err = s.store.InTx(ctx, func(tx *store.Store) error {
		if err := tx.CreateEnrollmentToken(ctx, hash, groupID, strings.TrimSpace(in.Label), maxUses, expiresAt, sess.User.ID); err != nil {
			return err
		}
		return tx.InsertAdminAudit(ctx, sess.User, "create_enrollment_token", groupID, ip, map[string]any{
			"label":     in.Label,
			"maxUses":   maxUses,
			"expiresAt": expiresAt,
		})
	})
	if err != nil {
		return domain.CreateEnrollmentTokenResult{}, err
	}

	return domain.CreateEnrollmentTokenResult{
		Token:     rawToken,
		TokenHash: hashHex,
		GroupID:   groupID,
		MaxUses:   maxUses,
		ExpiresAt: expiresAt,
	}, nil
}

func (s *FleetService) ListEnrollmentTokens(ctx context.Context, sess domain.AdminSession) ([]domain.EnrollmentTokenSummary, error) {
	all, allowed := sess.AllowedGroupIDs("enrollment.create")
	if !all && len(allowed) == 0 {
		return nil, domain.ErrForbidden
	}
	return s.store.ListEnrollmentTokens(ctx, all, allowed)
}

func (s *FleetService) RevokeEnrollmentToken(ctx context.Context, sess domain.AdminSession, hashHex, ip string) error {
	hash, err := hex.DecodeString(strings.TrimSpace(hashHex))
	if err != nil || len(hash) != 32 {
		return fmt.Errorf("%w: tokenHash inválido", domain.ErrBadInput)
	}

	groupID, err := s.store.GetEnrollmentTokenGroup(ctx, hash)
	if err != nil {
		return err
	}
	if err := s.auth.Authorize(ctx, sess, "enrollment.revoke", groupID); err != nil {
		return err
	}

	return s.store.InTx(ctx, func(tx *store.Store) error {
		if err := tx.RevokeEnrollmentToken(ctx, hash); err != nil {
			return err
		}
		return tx.InsertAdminAudit(ctx, sess.User, "revoke_enrollment_token", groupID, ip, map[string]any{
			"tokenHash": hashHex,
		})
	})
}

func (s *FleetService) ListDeviceLocations(ctx context.Context, sess domain.AdminSession, deviceID string, limit int) ([]domain.DeviceLocation, error) {
	dev, err := s.store.GetDeviceSummary(ctx, deviceID)
	if err != nil {
		return nil, err
	}
	if err := s.auth.Authorize(ctx, sess, "devices.read", dev.GroupID); err != nil {
		return nil, err
	}
	return s.store.ListDeviceLocationHistory(ctx, dev.ID, limit)
}

func (s *FleetService) ListDeviceDiagnostics(ctx context.Context, sess domain.AdminSession, deviceID string, limit int, ip string) ([]domain.DeviceDiagnostic, error) {
	dev, err := s.store.GetDeviceSummary(ctx, deviceID)
	if err != nil {
		return nil, err
	}
	if err := s.auth.Authorize(ctx, sess, "devices.diagnostics", dev.GroupID); err != nil {
		return nil, err
	}
	diags, err := s.store.ListDeviceDiagnostics(ctx, dev.ID, limit)
	if err != nil {
		return nil, err
	}
	_ = s.store.InsertAdminAudit(ctx, sess.User, "read_device_diagnostics", dev.ID, ip, map[string]any{
		"count": len(diags),
	})
	return diags, nil
}

func (s *FleetService) EnqueueDeviceAgentUpdate(ctx context.Context, sess domain.AdminSession, deviceID string, ip string) (domain.AgentUpdateDispatchResult, error) {
	dev, err := s.store.GetDeviceSummary(ctx, deviceID)
	if err != nil {
		return domain.AgentUpdateDispatchResult{}, err
	}
	if err := s.auth.Authorize(ctx, sess, "devices.update_agent", dev.GroupID); err != nil {
		return domain.AgentUpdateDispatchResult{}, err
	}
	if s.releases == nil {
		return domain.AgentUpdateDispatchResult{}, fmt.Errorf("%w: proveedor de releases no disponible", domain.ErrNotFound)
	}
	meta, err := s.releases.GetLatestReleaseMeta(ctx)
	if err != nil {
		return domain.AgentUpdateDispatchResult{}, err
	}

	already, err := s.store.HasActiveUpdateWatcherCommand(ctx, dev.ID, meta.VersionCode)
	if err != nil {
		return domain.AgentUpdateDispatchResult{}, err
	}
	if already {
		if s.hub != nil {
			s.hub.WakeDevice(dev.ID, "update_watcher")
		}
		return domain.AgentUpdateDispatchResult{
			DeviceID:    dev.ID,
			AlreadySent: true,
			VersionCode: meta.VersionCode,
			VersionName: meta.VersionName,
		}, nil
	}

	payload, _ := json.Marshal(map[string]any{
		"path":        "/public/watcher-latest.apk",
		"sha256":      strings.ToLower(meta.SHA256),
		"versionCode": meta.VersionCode,
		"versionName": meta.VersionName,
	})

	var cmd domain.DeviceCommand
	err = s.store.InTx(ctx, func(tx *store.Store) error {
		var err error
		cmd, err = tx.CreateCommand(ctx, dev.ID, sess.User.ID, "update_watcher", payload, time.Now().UTC().Add(updateCommandTTL))
		if err != nil {
			return err
		}
		if err := tx.MarkDevicesAgentUpdateQueued(ctx, []string{dev.ID}, meta.VersionCode); err != nil {
			return err
		}
		return tx.InsertAdminAudit(ctx, sess.User, "enqueue_update_watcher", dev.ID, ip, map[string]any{
			"commandId":   cmd.ID,
			"groupId":     dev.GroupID,
			"versionCode": meta.VersionCode,
			"versionName": meta.VersionName,
		})
	})
	if err != nil {
		return domain.AgentUpdateDispatchResult{}, err
	}
	if s.hub != nil {
		s.hub.WakeDevice(dev.ID, "update_watcher")
	}

	return domain.AgentUpdateDispatchResult{
		DeviceID:    dev.ID,
		CommandID:   cmd.ID,
		VersionCode: meta.VersionCode,
		VersionName: meta.VersionName,
	}, nil
}

func (s *FleetService) EnqueueGroupAgentUpdate(ctx context.Context, sess domain.AdminSession, groupID string, ip string) (domain.GroupAgentUpdateResult, error) {
	if err := s.auth.Authorize(ctx, sess, "devices.update_agent", groupID); err != nil {
		return domain.GroupAgentUpdateResult{}, err
	}
	exists, err := s.store.GroupExists(ctx, groupID)
	if err != nil {
		return domain.GroupAgentUpdateResult{}, err
	}
	if !exists {
		return domain.GroupAgentUpdateResult{}, domain.ErrNotFound
	}
	if s.releases == nil {
		return domain.GroupAgentUpdateResult{}, fmt.Errorf("%w: proveedor de releases no disponible", domain.ErrNotFound)
	}
	meta, err := s.releases.GetLatestReleaseMeta(ctx)
	if err != nil {
		return domain.GroupAgentUpdateResult{}, err
	}

	candidates, err := s.store.ListGroupDevicesForAgentUpdate(ctx, groupID)
	if err != nil {
		return domain.GroupAgentUpdateResult{}, err
	}

	publishMeta := PublishMeta{
		VersionCode: meta.VersionCode,
		VersionName: meta.VersionName,
		SHA256:      meta.SHA256,
	}
	ids := make([]string, 0, len(candidates))
	for _, c := range candidates {
		if !needsUpdate(c.WatcherVersion, c.VersionCode, publishMeta) {
			continue
		}
		active, err := s.store.HasActiveUpdateWatcherCommand(ctx, c.DeviceID, meta.VersionCode)
		if err != nil {
			return domain.GroupAgentUpdateResult{}, err
		}
		if !active {
			ids = append(ids, c.DeviceID)
		}
	}

	queued := 0
	if len(ids) > 0 {
		payload, _ := json.Marshal(map[string]any{
			"path":        "/public/watcher-latest.apk",
			"sha256":      strings.ToLower(meta.SHA256),
			"versionCode": meta.VersionCode,
			"versionName": meta.VersionName,
		})
		err = s.store.InTx(ctx, func(tx *store.Store) error {
			var err error
			queued, err = tx.EnqueueCommandBatch(ctx, "update_watcher", fmt.Sprintf("WatcherMDM %s", meta.VersionName), ids, payload, updateCommandTTL)
			if err != nil {
				return err
			}
			if err := tx.MarkDevicesAgentUpdateQueued(ctx, ids, meta.VersionCode); err != nil {
				return err
			}
			return tx.InsertAdminAudit(ctx, sess.User, "enqueue_group_update_watcher", groupID, ip, map[string]any{
				"versionCode":  meta.VersionCode,
				"versionName":  meta.VersionName,
				"totalDevices": len(candidates),
				"queued":       queued,
			})
		})
		if err != nil {
			return domain.GroupAgentUpdateResult{}, err
		}
		if s.hub != nil {
			for _, id := range ids {
				s.hub.WakeDevice(id, "update_watcher")
			}
		}
	}

	return domain.GroupAgentUpdateResult{
		GroupID:      groupID,
		TotalDevices: len(candidates),
		Queued:       queued,
		Skipped:      len(candidates) - queued,
		VersionCode:  meta.VersionCode,
		VersionName:  meta.VersionName,
	}, nil
}

type ReleasesStatusResult struct {
	Latest *LatestReleaseMeta          `json:"latest,omitempty"`
	Groups []domain.GroupReleaseStatus `json:"groups"`
}

func (s *FleetService) GetReleasesStatus(ctx context.Context, sess domain.AdminSession) (ReleasesStatusResult, error) {
	all, allowed := sess.AllowedGroupIDs("groups.read")
	if !all && len(allowed) == 0 {
		return ReleasesStatusResult{}, domain.ErrForbidden
	}
	groups, err := s.store.ListGroupReleaseStatus(ctx, all, allowed)
	if err != nil {
		return ReleasesStatusResult{}, err
	}
	var latestPtr *LatestReleaseMeta
	if s.releases != nil {
		if meta, err := s.releases.GetLatestReleaseMeta(ctx); err == nil {
			latestPtr = &meta
		}
	}
	return ReleasesStatusResult{Latest: latestPtr, Groups: groups}, nil
}

func (s *FleetService) PromoteReleaseToGroup(ctx context.Context, sess domain.AdminSession, groupID, ip string) (domain.GroupAgentUpdateResult, error) {
	if err := s.auth.Authorize(ctx, sess, "devices.update_agent", groupID); err != nil {
		return domain.GroupAgentUpdateResult{}, err
	}
	if s.releases == nil {
		return domain.GroupAgentUpdateResult{}, fmt.Errorf("%w: proveedor de releases no disponible", domain.ErrNotFound)
	}
	meta, err := s.releases.GetLatestReleaseMeta(ctx)
	if err != nil {
		return domain.GroupAgentUpdateResult{}, err
	}
	err = s.store.InTx(ctx, func(tx *store.Store) error {
		if err := tx.SetGroupTargetAgentVersion(ctx, groupID, meta.VersionCode, meta.VersionName, strings.ToLower(meta.SHA256)); err != nil {
			return err
		}
		return tx.InsertAdminAudit(ctx, sess.User, "promote_agent_release", groupID, ip, map[string]any{
			"versionCode": meta.VersionCode,
			"versionName": meta.VersionName,
		})
	})
	if err != nil {
		return domain.GroupAgentUpdateResult{}, err
	}
	return s.EnqueueGroupAgentUpdate(ctx, sess, groupID, ip)
}