package service

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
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
	s.enrichAndSanitizeCommands(ctx, dev.ID, cmds)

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
	case "unenroll":
		return "devices.unenroll", true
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
	if cmdType == "unenroll" {
		return domain.DeviceCommand{}, fmt.Errorf("%w: usa POST /api/v1/admin/devices/{id}/unenroll", domain.ErrBadInput)
	}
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
	if dev.EnrollmentStatus == "unenrolled" {
		return domain.DeviceCommand{}, fmt.Errorf("%w: el equipo está desvinculado", domain.ErrConflict)
	}

	payload := in.Payload
	if cmdType == "install_app" || cmdType == "uninstall_app" {
		payload = s.enrichAppCommandPayload(ctx, dev.ID, payload)
	}

	ttl := 24 * time.Hour
	if in.TTLSeconds > 0 {
		ttl = time.Duration(in.TTLSeconds) * time.Second
	}
	expiresAt := time.Now().UTC().Add(ttl)

	var created domain.DeviceCommand
	err = s.store.InTx(ctx, func(tx *store.Store) error {
		var err error
		created, err = tx.CreateCommand(ctx, dev.ID, sess.User.ID, cmdType, payload, expiresAt)
		if err != nil {
			return err
		}
		return tx.InsertAdminAudit(ctx, sess.User, "enqueue_command", dev.ID, ip, map[string]any{
			"commandId": created.ID,
			"type":      cmdType,
			"groupId":   dev.GroupID,
		})
	})
	if err == nil {
		s.enrichAndSanitizeCommands(ctx, dev.ID, []domain.DeviceCommand{created})
		if s.hub != nil {
			s.hub.WakeDevice(dev.ID, "command")
		}
	}
	return created, err
}

// UnenrollStore abstrae las operaciones de BD necesarias para desvincular un equipo (testeable sin Postgres).
type UnenrollStore interface {
	MarkDeviceUnenrolling(ctx context.Context, deviceID string) error
	FindActiveUnenrollCommand(ctx context.Context, deviceID string) (string, bool, error)
	CreateCommand(ctx context.Context, deviceID, createdBy, cmdType string, payload json.RawMessage, expiresAt time.Time) (domain.DeviceCommand, error)
	FinalizeDeviceUnenroll(ctx context.Context, deviceID, reason string) (time.Time, error)
	InsertAdminAudit(ctx context.Context, user domain.AdminUser, action, target, ip string, detail any) error
}

// UnenrollNotifier despierta o desconecta al dispositivo del hub SSE.
type UnenrollNotifier interface {
	WakeDevice(deviceID, reason string) bool
	Disconnect(deviceID, reason string)
}

const unenrollCommandTTL = 7 * 24 * time.Hour

// ExecuteUnenroll encapsula la máquina de estados de desvinculación remota vs forzada.
func ExecuteUnenroll(
	ctx context.Context,
	st UnenrollStore,
	notifier UnenrollNotifier,
	user domain.AdminUser,
	dev domain.DeviceSummary,
	force bool,
	ip string,
) (domain.UnenrollDeviceResult, error) {
	if dev.EnrollmentStatus == "unenrolled" {
		return domain.UnenrollDeviceResult{
			DeviceID:         dev.ID,
			EnrollmentStatus: "unenrolled",
			UnenrolledAt:     dev.UnenrolledAt,
			Mode:             "force",
		}, nil
	}

	if force {
		unenrolledAt, err := st.FinalizeDeviceUnenroll(ctx, dev.ID, "device_unenrolled_force")
		if err != nil {
			return domain.UnenrollDeviceResult{}, err
		}
		if err := st.InsertAdminAudit(ctx, user, "unenroll_device_force", dev.ID, ip, map[string]any{
			"groupId":      dev.GroupID,
			"force":        true,
			"previous":     dev.EnrollmentStatus,
			"unenrolledAt": unenrolledAt,
		}); err != nil {
			return domain.UnenrollDeviceResult{}, err
		}
		if notifier != nil {
			notifier.Disconnect(dev.ID, "unenrolled")
		}
		return domain.UnenrollDeviceResult{
			DeviceID:         dev.ID,
			EnrollmentStatus: "unenrolled",
			UnenrolledAt:     &unenrolledAt,
			Mode:             "force",
		}, nil
	}

	// Modo remoto: idempotente si ya hay una orden unenroll activa.
	if err := st.MarkDeviceUnenrolling(ctx, dev.ID); err != nil {
		return domain.UnenrollDeviceResult{}, err
	}
	existingID, exists, err := st.FindActiveUnenrollCommand(ctx, dev.ID)
	if err != nil {
		return domain.UnenrollDeviceResult{}, err
	}
	if exists {
		if notifier != nil {
			notifier.WakeDevice(dev.ID, "command")
		}
		return domain.UnenrollDeviceResult{
			DeviceID:         dev.ID,
			EnrollmentStatus: "unenrolling",
			CommandID:        existingID,
			AlreadyPending:   true,
			Mode:             "remote",
		}, nil
	}

	payload, _ := json.Marshal(map[string]any{"mode": "remote"})
	cmd, err := st.CreateCommand(ctx, dev.ID, user.ID, "unenroll", payload, time.Now().UTC().Add(unenrollCommandTTL))
	if err != nil {
		return domain.UnenrollDeviceResult{}, err
	}
	if err := st.InsertAdminAudit(ctx, user, "unenroll_device", dev.ID, ip, map[string]any{
		"commandId": cmd.ID,
		"groupId":   dev.GroupID,
		"force":     false,
	}); err != nil {
		return domain.UnenrollDeviceResult{}, err
	}
	if notifier != nil {
		notifier.WakeDevice(dev.ID, "command")
	}
	return domain.UnenrollDeviceResult{
		DeviceID:         dev.ID,
		EnrollmentStatus: "unenrolling",
		CommandID:        cmd.ID,
		Mode:             "remote",
	}, nil
}

func (s *FleetService) UnenrollDevice(ctx context.Context, sess domain.AdminSession, deviceID string, force bool, ip string) (domain.UnenrollDeviceResult, error) {
	dev, err := s.store.GetDeviceSummary(ctx, deviceID)
	if err != nil {
		return domain.UnenrollDeviceResult{}, err
	}
	if err := s.auth.Authorize(ctx, sess, "devices.unenroll", dev.GroupID); err != nil {
		return domain.UnenrollDeviceResult{}, err
	}

	var result domain.UnenrollDeviceResult
	err = s.store.InTx(ctx, func(tx *store.Store) error {
		var txErr error
		// El notifier se invoca después del commit para no despertar antes de que la transacción sea visible.
		result, txErr = ExecuteUnenroll(ctx, tx, nil, sess.User, dev, force, ip)
		return txErr
	})
	if err != nil {
		return domain.UnenrollDeviceResult{}, err
	}
	if s.hub != nil && dev.EnrollmentStatus != "unenrolled" {
		if force {
			s.hub.Disconnect(dev.ID, "unenrolled")
		} else {
			s.hub.WakeDevice(dev.ID, "command")
		}
	}
	return result, nil
}

func (s *FleetService) enrichAppCommandPayload(ctx context.Context, deviceID string, raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return raw
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
		return raw
	}
	if existing := firstNonEmpty(strVal(obj["appName"]), strVal(obj["title"])); existing != "" {
		return raw
	}
	pkg := firstNonEmpty(strVal(obj["packageName"]), strVal(obj["package"]))
	if pkg == "" {
		return raw
	}
	name, err := s.store.ResolveAppName(ctx, deviceID, pkg)
	if err != nil || name == "" {
		return raw
	}
	obj["appName"] = name
	b, err := json.Marshal(obj)
	if err != nil {
		return raw
	}
	return b
}

func (s *FleetService) enrichAndSanitizeCommands(ctx context.Context, deviceID string, cmds []domain.DeviceCommand) {
	if len(cmds) == 0 {
		return
	}
	missingPkgs := make([]string, 0)
	seen := make(map[string]struct{})
	for i := range cmds {
		pkg, name := extractCommandMeta(cmds[i].Payload)
		if pkg != "" {
			p := pkg
			cmds[i].PackageName = &p
		}
		if name != "" {
			n := name
			cmds[i].AppName = &n
		} else if pkg != "" && (cmds[i].Type == "install_app" || cmds[i].Type == "uninstall_app") {
			if _, ok := seen[pkg]; !ok {
				seen[pkg] = struct{}{}
				missingPkgs = append(missingPkgs, pkg)
			}
		}
	}

	var resolved map[string]string
	if len(missingPkgs) > 0 && s.store != nil {
		resolved, _ = s.store.LookupAppNamesByPackages(ctx, deviceID, missingPkgs)
	}
	EnrichCommandList(cmds, resolved)
}

// EnrichCommandList enriquece appName/packageName usando un mapa catálogo/device_apps y sanea payload.
func EnrichCommandList(cmds []domain.DeviceCommand, namesByPackage map[string]string) {
	for i := range cmds {
		pkg, name := extractCommandMeta(cmds[i].Payload)
		if pkg != "" && cmds[i].PackageName == nil {
			p := pkg
			cmds[i].PackageName = &p
		}
		if name != "" && cmds[i].AppName == nil {
			n := name
			cmds[i].AppName = &n
		}
		if cmds[i].AppName == nil && cmds[i].PackageName != nil && namesByPackage != nil {
			if looked, ok := namesByPackage[*cmds[i].PackageName]; ok && strings.TrimSpace(looked) != "" {
				n := strings.TrimSpace(looked)
				cmds[i].AppName = &n
			}
		}
		cmds[i].Payload = SanitizeCommandPayload(cmds[i].Payload)
	}
}

func extractCommandMeta(raw json.RawMessage) (pkg, appName string) {
	if len(raw) == 0 {
		return "", ""
	}
	var obj map[string]any
	if json.Unmarshal(raw, &obj) != nil || obj == nil {
		return "", ""
	}
	pkg = firstNonEmpty(strVal(obj["packageName"]), strVal(obj["package"]))
	appName = firstNonEmpty(strVal(obj["appName"]), strVal(obj["title"]))
	return pkg, appName
}

// SanitizeCommandPayload conserva solo metadatos operativos no sensibles (sin tokens ni query strings firmadas).
func SanitizeCommandPayload(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return json.RawMessage(`{}`)
	}
	var obj map[string]any
	if json.Unmarshal(raw, &obj) != nil || obj == nil {
		return json.RawMessage(`{}`)
	}
	safe := make(map[string]any)
	for _, key := range []string{"appName", "title", "packageName", "package", "versionName", "versionCode", "source", "mode", "reason", "path"} {
		if v, ok := obj[key]; ok && v != nil {
			safe[key] = v
		}
	}
	if rawURL := strVal(obj["url"]); rawURL != "" {
		if u, err := url.Parse(rawURL); err == nil {
			// Elimina firmas/tokens de query string en URLs prefirmadas (R2/S3).
			u.RawQuery = ""
			u.Fragment = ""
			safe["url"] = u.String()
		}
	}
	b, err := json.Marshal(safe)
	if err != nil {
		return json.RawMessage(`{}`)
	}
	return b
}

func strVal(v any) string {
	s, _ := v.(string)
	return strings.TrimSpace(s)
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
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
	if dev.EnrollmentStatus != "" && dev.EnrollmentStatus != "enrolled" {
		return domain.AgentUpdateDispatchResult{}, fmt.Errorf("%w: no se puede actualizar un equipo desvinculado o en desvinculación", domain.ErrConflict)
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