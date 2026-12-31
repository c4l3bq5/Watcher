package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/tercia/watcher-backend/internal/domain"
)

func (s *Store) GroupExists(ctx context.Context, groupID string) (bool, error) {
	var exists bool
	err := s.q.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM groups WHERE id::text = $1)`, groupID).Scan(&exists)
	return exists, err
}

func (s *Store) ListGroups(ctx context.Context, allGroups bool, allowedGroupIDs []string) ([]domain.GroupSummary, error) {
	query := `
		SELECT g.id::text, g.parent_id::text, g.kind, g.name, g.description,
		       COALESCE(g.release_channel, 'stable'),
		       COALESCE(g.target_agent_version_code, 0),
		       COALESCE(g.target_agent_version_name, ''),
		       g.policy_hash, g.policy_version, g.sync_contacts,
		       COUNT(d.id)::int AS device_count, g.updated_at
		FROM groups g
		LEFT JOIN devices d ON d.group_id = g.id
	`
	var args []any
	if !allGroups {
		query += ` WHERE g.id::text = ANY($1)`
		args = append(args, allowedGroupIDs)
	}
	query += ` GROUP BY g.id ORDER BY g.name ASC`

	rows, err := s.q.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("listando grupos: %w", err)
	}
	defer rows.Close()

	out := []domain.GroupSummary{}
	for rows.Next() {
		var g domain.GroupSummary
		if err := rows.Scan(
			&g.ID, &g.ParentID, &g.Kind, &g.Name, &g.Description,
			&g.ReleaseChannel, &g.TargetAgentVersionCode, &g.TargetAgentVersionName,
			&g.PolicyHash, &g.PolicyVersion, &g.SyncContacts, &g.DeviceCount, &g.UpdatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (s *Store) SetGroupTargetAgentVersion(ctx context.Context, groupID string, versionCode int64, versionName, sha256 string) error {
	tag, err := s.q.Exec(ctx, `
		UPDATE groups
		SET target_agent_version_code = $2,
		    target_agent_version_name = $3,
		    target_agent_sha256       = $4,
		    updated_at                = now()
		WHERE id = $1::uuid
	`, groupID, versionCode, versionName, sha256)
	if err != nil {
		return fmt.Errorf("promoviendo versión objetivo del grupo: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) ListGroupReleaseStatus(ctx context.Context, allGroups bool, allowedGroupIDs []string) ([]domain.GroupReleaseStatus, error) {
	query := `
		SELECT g.id::text, g.name, COALESCE(g.release_channel, 'stable'),
		       COALESCE(g.target_agent_version_code, 0), COALESCE(g.target_agent_version_name, ''),
		       COUNT(d.id) FILTER (WHERE COALESCE(d.enrollment_status, 'enrolled') = 'enrolled')::int AS total_devices,
		       COUNT(d.id) FILTER (
		           WHERE COALESCE(d.enrollment_status, 'enrolled') = 'enrolled'
		             AND g.target_agent_version_code > 0
		             AND GREATEST(COALESCE(d.watcher_version_code, 0), COALESCE(da.version_code, 0)) >= g.target_agent_version_code
		       )::int AS up_to_date_count,
		       COUNT(d.id) FILTER (
		           WHERE COALESCE(d.enrollment_status, 'enrolled') = 'enrolled'
		             AND g.target_agent_version_code > 0
		             AND GREATEST(COALESCE(d.watcher_version_code, 0), COALESCE(da.version_code, 0)) < g.target_agent_version_code
		             AND COALESCE(d.agent_update_status, 'idle') IN ('pending', 'updating')
		       )::int AS pending_count,
		       COUNT(d.id) FILTER (
		           WHERE COALESCE(d.enrollment_status, 'enrolled') = 'enrolled'
		             AND g.target_agent_version_code > 0
		             AND GREATEST(COALESCE(d.watcher_version_code, 0), COALESCE(da.version_code, 0)) < g.target_agent_version_code
		             AND COALESCE(d.agent_update_status, 'idle') = 'failed'
		       )::int AS failed_count,
		       COUNT(d.id) FILTER (
		           WHERE COALESCE(d.enrollment_status, 'enrolled') = 'enrolled'
		             AND g.target_agent_version_code > 0
		             AND GREATEST(COALESCE(d.watcher_version_code, 0), COALESCE(da.version_code, 0)) < g.target_agent_version_code
		       )::int AS outdated_count
		FROM groups g
		LEFT JOIN devices d ON d.group_id = g.id
		LEFT JOIN device_apps da ON da.device_id = d.id AND da.package = 'com.tercia.watchermdm'
	`
	var args []any
	if !allGroups {
		query += ` WHERE g.id::text = ANY($1)`
		args = append(args, allowedGroupIDs)
	}
	query += ` GROUP BY g.id ORDER BY CASE WHEN g.release_channel = 'pilot' THEN 0 ELSE 1 END, g.name ASC`

	rows, err := s.q.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("listando estado de releases por grupo: %w", err)
	}
	defer rows.Close()

	out := []domain.GroupReleaseStatus{}
	for rows.Next() {
		var r domain.GroupReleaseStatus
		if err := rows.Scan(
			&r.GroupID, &r.GroupName, &r.ReleaseChannel,
			&r.TargetVersionCode, &r.TargetVersionName,
			&r.TotalDevices, &r.UpToDateCount, &r.PendingCount, &r.FailedCount, &r.OutdatedCount,
		); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) ListDevices(ctx context.Context, allGroups bool, allowedGroupIDs []string, filterGroupID, search string) ([]domain.DeviceSummary, error) {
	var conds []string
	var args []any

	if !allGroups {
		args = append(args, allowedGroupIDs)
		conds = append(conds, fmt.Sprintf("d.group_id::text = ANY($%d)", len(args)))
	}
	if filterGroupID != "" {
		args = append(args, filterGroupID)
		conds = append(conds, fmt.Sprintf("d.group_id::text = $%d", len(args)))
	}
	if search != "" {
		args = append(args, "%"+search+"%")
		n := len(args)
		conds = append(conds, fmt.Sprintf(
			"(COALESCE(d.display_name, '') ILIKE $%d OR COALESCE(d.model, '') ILIKE $%d OR COALESCE(d.hardware_id, '') ILIKE $%d)",
			n, n, n,
		))
	}

	sqlQuery := `
		SELECT d.id::text, d.group_id::text, g.name, d.display_name, d.assigned_user, d.assigned_email, d.hardware_id,
		       d.manufacturer, d.model, d.sdk, d.abis, d.watcher_version,
		       GREATEST(COALESCE(d.watcher_version_code, 0), COALESCE(da.version_code, 0)),
		       COALESCE(d.agent_update_status, 'idle'), COALESCE(d.agent_update_target_code, 0),
		       COALESCE(d.agent_update_attempts, 0), d.agent_update_last_error,
		       d.is_device_owner, COALESCE(d.enrollment_status, 'enrolled'), d.unenrolled_at,
		       d.mode, d.battery_level, d.applied_policy_hash,
		       (d.applied_policy_hash <> '' AND d.applied_policy_hash = g.policy_hash) AS policy_in_sync,
		       d.enrolled_at, d.last_seen_at
		FROM devices d
		JOIN groups g ON g.id = d.group_id
		LEFT JOIN device_apps da ON da.device_id = d.id AND da.package = 'com.tercia.watchermdm'
	`
	if len(conds) > 0 {
		sqlQuery += " WHERE " + strings.Join(conds, " AND ")
	}
	sqlQuery += " ORDER BY CASE WHEN COALESCE(d.enrollment_status, 'enrolled') = 'unenrolled' THEN 1 ELSE 0 END, d.last_seen_at DESC NULLS LAST, d.enrolled_at DESC LIMIT 500"

	rows, err := s.q.Query(ctx, sqlQuery, args...)
	if err != nil {
		return nil, fmt.Errorf("listando dispositivos: %w", err)
	}
	defer rows.Close()

	out := []domain.DeviceSummary{}
	for rows.Next() {
		var d domain.DeviceSummary
		if err := rows.Scan(
			&d.ID, &d.GroupID, &d.GroupName, &d.DisplayName, &d.AssignedUser, &d.AssignedEmail, &d.HardwareID,
			&d.Manufacturer, &d.Model, &d.SDK, &d.ABIs, &d.WatcherVersion,
			&d.WatcherVersionCode, &d.AgentUpdateStatus, &d.AgentUpdateTargetCode,
			&d.AgentUpdateAttempts, &d.AgentUpdateLastError,
			&d.IsDeviceOwner, &d.EnrollmentStatus, &d.UnenrolledAt,
			&d.Mode, &d.BatteryLevel, &d.AppliedPolicyHash,
			&d.PolicyInSync, &d.EnrolledAt, &d.LastSeenAt,
		); err != nil {
			return nil, err
		}
		if d.ABIs == nil {
			d.ABIs = []string{}
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *Store) GetDeviceSummary(ctx context.Context, deviceID string) (domain.DeviceSummary, error) {
	var d domain.DeviceSummary
	err := s.q.QueryRow(ctx, `
		SELECT d.id::text, d.group_id::text, g.name, d.display_name, d.assigned_user, d.assigned_email, d.hardware_id,
		       d.manufacturer, d.model, d.sdk, d.abis, d.watcher_version,
		       GREATEST(COALESCE(d.watcher_version_code, 0), COALESCE(da.version_code, 0)),
		       COALESCE(d.agent_update_status, 'idle'), COALESCE(d.agent_update_target_code, 0),
		       COALESCE(d.agent_update_attempts, 0), d.agent_update_last_error,
		       d.is_device_owner, COALESCE(d.enrollment_status, 'enrolled'), d.unenrolled_at,
		       d.mode, d.battery_level, d.applied_policy_hash,
		       (d.applied_policy_hash <> '' AND d.applied_policy_hash = g.policy_hash) AS policy_in_sync,
		       d.enrolled_at, d.last_seen_at
		FROM devices d
		JOIN groups g ON g.id = d.group_id
		LEFT JOIN device_apps da ON da.device_id = d.id AND da.package = 'com.tercia.watchermdm'
		WHERE d.id::text = $1
	`, deviceID).Scan(
		&d.ID, &d.GroupID, &d.GroupName, &d.DisplayName, &d.AssignedUser, &d.AssignedEmail, &d.HardwareID,
		&d.Manufacturer, &d.Model, &d.SDK, &d.ABIs, &d.WatcherVersion,
		&d.WatcherVersionCode, &d.AgentUpdateStatus, &d.AgentUpdateTargetCode,
		&d.AgentUpdateAttempts, &d.AgentUpdateLastError,
		&d.IsDeviceOwner, &d.EnrollmentStatus, &d.UnenrolledAt,
		&d.Mode, &d.BatteryLevel, &d.AppliedPolicyHash,
		&d.PolicyInSync, &d.EnrolledAt, &d.LastSeenAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.DeviceSummary{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.DeviceSummary{}, fmt.Errorf("consultando dispositivo: %w", err)
	}
	if d.ABIs == nil {
		d.ABIs = []string{}
	}
	return d, nil
}

func (s *Store) ListDeviceApps(ctx context.Context, deviceID string) ([]domain.DeviceApp, error) {
	rows, err := s.q.Query(ctx, `
		SELECT package, version_code, version_name, app_label, is_system, is_launchable, is_hidden
		FROM device_apps
		WHERE device_id = $1::uuid
		ORDER BY package ASC
	`, deviceID)
	if err != nil {
		return nil, fmt.Errorf("listando apps del equipo: %w", err)
	}
	defer rows.Close()

	apps := []domain.DeviceApp{}
	for rows.Next() {
		var a domain.DeviceApp
		if err := rows.Scan(&a.Package, &a.VersionCode, &a.VersionName, &a.AppLabel, &a.IsSystem, &a.IsLaunchable, &a.IsHidden); err != nil {
			return nil, err
		}
		apps = append(apps, a)
	}
	return apps, rows.Err()
}

// ResolveAppName busca el nombre legible de un paquete en el catálogo o en las apps instaladas del equipo.
func (s *Store) ResolveAppName(ctx context.Context, deviceID, packageName string) (string, error) {
	if packageName == "" {
		return "", nil
	}
	var name string
	err := s.q.QueryRow(ctx, `
		SELECT title FROM applications WHERE package = $1 LIMIT 1
	`, packageName).Scan(&name)
	if err == nil && strings.TrimSpace(name) != "" {
		return strings.TrimSpace(name), nil
	}
	if deviceID != "" {
		err = s.q.QueryRow(ctx, `
			SELECT COALESCE(app_label, '') FROM device_apps
			WHERE device_id = $1::uuid AND package = $2
			LIMIT 1
		`, deviceID, packageName).Scan(&name)
		if err == nil && strings.TrimSpace(name) != "" {
			return strings.TrimSpace(name), nil
		}
	}
	return "", nil
}

// LookupAppNamesByPackages resuelve nombres visibles para múltiples paquetes usando catálogo y device_apps.
func (s *Store) LookupAppNamesByPackages(ctx context.Context, deviceID string, packages []string) (map[string]string, error) {
	out := make(map[string]string, len(packages))
	if len(packages) == 0 {
		return out, nil
	}
	if deviceID != "" {
		rows, err := s.q.Query(ctx, `
			SELECT package, app_label
			FROM device_apps
			WHERE device_id = $1::uuid
			  AND package = ANY($2::text[])
			  AND NULLIF(BTRIM(COALESCE(app_label, '')), '') IS NOT NULL
		`, deviceID, packages)
		if err == nil {
			for rows.Next() {
				var pkg, label string
				if rows.Scan(&pkg, &label) == nil && strings.TrimSpace(label) != "" {
					out[pkg] = strings.TrimSpace(label)
				}
			}
			rows.Close()
		}
	}
	// El catálogo tiene prioridad sobre la etiqueta local
	rows, err := s.q.Query(ctx, `
		SELECT package, title
		FROM applications
		WHERE package = ANY($1::text[])
		  AND NULLIF(BTRIM(COALESCE(title, '')), '') IS NOT NULL
	`, packages)
	if err == nil {
		for rows.Next() {
			var pkg, title string
			if rows.Scan(&pkg, &title) == nil && strings.TrimSpace(title) != "" {
				out[pkg] = strings.TrimSpace(title)
			}
		}
		rows.Close()
	}
	return out, nil
}

func (s *Store) ListDeviceCommands(ctx context.Context, deviceID string, limit int) ([]domain.DeviceCommand, error) {
	rows, err := s.q.Query(ctx, `
		SELECT id::text, device_id::text, type, payload, status, attempts,
		       expires_at, created_at, delivered_at, finished_at, result
		FROM commands
		WHERE device_id = $1::uuid
		ORDER BY created_at DESC
		LIMIT $2
	`, deviceID, limit)
	if err != nil {
		return nil, fmt.Errorf("listando comandos del equipo: %w", err)
	}
	defer rows.Close()

	cmds := []domain.DeviceCommand{}
	for rows.Next() {
		var c domain.DeviceCommand
		if err := rows.Scan(
			&c.ID, &c.DeviceID, &c.Type, &c.Payload, &c.Status, &c.Attempts,
			&c.ExpiresAt, &c.CreatedAt, &c.DeliveredAt, &c.FinishedAt, &c.Result,
		); err != nil {
			return nil, err
		}
		cmds = append(cmds, c)
	}
	return cmds, rows.Err()
}

func (s *Store) UpdateDevice(ctx context.Context, deviceID string, displayName *string, groupID string, assignedUser, assignedEmail *string) error {
	_, err := s.q.Exec(ctx, `
		UPDATE devices
		SET display_name   = COALESCE($2, display_name),
		    group_id       = COALESCE(NULLIF($3, '')::uuid, group_id),
		    assigned_user  = COALESCE($4, assigned_user),
		    assigned_email = COALESCE($5, assigned_email)
		WHERE id = $1::uuid
	`, deviceID, displayName, groupID, assignedUser, assignedEmail)
	if err != nil {
		return fmt.Errorf("actualizando dispositivo: %w", err)
	}
	return nil
}

func (s *Store) DeleteDevice(ctx context.Context, deviceID string) error {
	tag, err := s.q.Exec(ctx, `DELETE FROM devices WHERE id = $1::uuid`, deviceID)
	if err != nil {
		return fmt.Errorf("eliminando dispositivo: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) ListDevicePolicyOutcomes(ctx context.Context, deviceID string) ([]domain.PolicyRuleOutcome, error) {
	rows, err := s.q.Query(ctx, `
		SELECT rule_key, status, error_class, error_message, policy_hash, updated_at
		FROM device_policy_outcomes
		WHERE device_id = $1::uuid
		ORDER BY CASE WHEN status = 'failed' THEN 0 ELSE 1 END, rule_key ASC
	`, deviceID)
	if err != nil {
		return nil, fmt.Errorf("listando resultados de política del equipo: %w", err)
	}
	defer rows.Close()

	out := []domain.PolicyRuleOutcome{}
	for rows.Next() {
		var o domain.PolicyRuleOutcome
		if err := rows.Scan(&o.RuleKey, &o.Status, &o.ErrorClass, &o.ErrorMessage, &o.PolicyHash, &o.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func (s *Store) ListDeviceDiagnostics(ctx context.Context, deviceID string, limit int) ([]domain.DeviceDiagnostic, error) {
	if limit <= 0 || limit > 50 {
		limit = 10
	}
	rows, err := s.q.Query(ctx, `
		SELECT id::text, device_id::text, payload, size_bytes, created_at
		FROM device_diagnostics
		WHERE device_id = $1::uuid
		ORDER BY created_at DESC
		LIMIT $2
	`, deviceID, limit)
	if err != nil {
		return nil, fmt.Errorf("listando diagnósticos del equipo: %w", err)
	}
	defer rows.Close()

	out := []domain.DeviceDiagnostic{}
	for rows.Next() {
		var d domain.DeviceDiagnostic
		if err := rows.Scan(&d.ID, &d.DeviceID, &d.Payload, &d.SizeBytes, &d.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// HasActiveUpdateWatcherCommand indica si ya existe una orden update_watcher activa para el equipo/versión.
func (s *Store) HasActiveUpdateWatcherCommand(ctx context.Context, deviceID string, versionCode int64) (bool, error) {
	var exists bool
	err := s.q.QueryRow(ctx, `
		SELECT EXISTS(
			SELECT 1 FROM commands
			WHERE device_id = $1::uuid
			  AND type = 'update_watcher'
			  AND status IN ('pending', 'delivered')
			  AND (expires_at IS NULL OR expires_at > now())
			  AND ($2 = 0 OR payload->>'versionCode' = $2::text)
		)
	`, deviceID, versionCode).Scan(&exists)
	return exists, err
}

// MarkDevicesAgentUpdateQueued reinicia el estado de actualización al encolar manualmente.
func (s *Store) MarkDevicesAgentUpdateQueued(ctx context.Context, deviceIDs []string, targetCode int64) error {
	if len(deviceIDs) == 0 {
		return nil
	}
	_, err := s.q.Exec(ctx, `
		UPDATE devices
		SET agent_update_status          = 'pending',
		    agent_update_target_code     = $2,
		    agent_update_attempts        = 0,
		    agent_update_next_attempt_at = NULL,
		    agent_update_last_error      = NULL
		WHERE id::text = ANY($1::text[])
	`, deviceIDs, targetCode)
	return err
}

// ListGroupDevicesForAgentUpdate devuelve los equipos de un grupo con su versionCode actual de WatcherMDM.
func (s *Store) ListGroupDevicesForAgentUpdate(ctx context.Context, groupID string) ([]UpdateCandidate, error) {
	rows, err := s.q.Query(ctx, `
		SELECT d.id::text, COALESCE(d.watcher_version, ''),
		       GREATEST(COALESCE(d.watcher_version_code, 0), COALESCE(da.version_code, 0))
		FROM devices d
		LEFT JOIN device_apps da ON da.device_id = d.id AND da.package = 'com.tercia.watchermdm'
		WHERE d.group_id = $1::uuid
		  AND COALESCE(d.enrollment_status, 'enrolled') = 'enrolled'
		ORDER BY d.id
	`, groupID)
	if err != nil {
		return nil, fmt.Errorf("listando equipos del grupo para actualización: %w", err)
	}
	defer rows.Close()

	out := []UpdateCandidate{}
	for rows.Next() {
		var c UpdateCandidate
		if err := rows.Scan(&c.DeviceID, &c.WatcherVersion, &c.VersionCode); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) CreateCommand(ctx context.Context, deviceID, createdBy, cmdType string, payload json.RawMessage, expiresAt time.Time) (domain.DeviceCommand, error) {
	if len(payload) == 0 {
		payload = json.RawMessage(`{}`)
	}
	var c domain.DeviceCommand
	err := s.q.QueryRow(ctx, `
		INSERT INTO commands (device_id, created_by, type, payload, expires_at)
		VALUES ($1::uuid, $2::uuid, $3, $4::jsonb, $5)
		RETURNING id::text, device_id::text, type, payload, status, attempts,
		          expires_at, created_at, delivered_at, finished_at, result
	`, deviceID, createdBy, cmdType, string(payload), expiresAt).Scan(
		&c.ID, &c.DeviceID, &c.Type, &c.Payload, &c.Status, &c.Attempts,
		&c.ExpiresAt, &c.CreatedAt, &c.DeliveredAt, &c.FinishedAt, &c.Result,
	)
	if err != nil {
		return domain.DeviceCommand{}, fmt.Errorf("encolando comando: %w", err)
	}
	return c, nil
}

func (s *Store) CreateEnrollmentToken(ctx context.Context, tokenHash []byte, groupID, label string, maxUses int, expiresAt time.Time, createdBy string) error {
	_, err := s.q.Exec(ctx, `
		INSERT INTO enrollment_tokens (token_hash, group_id, label, max_uses, expires_at, created_by)
		VALUES ($1, $2::uuid, NULLIF($3, ''), $4, $5, $6::uuid)
	`, tokenHash, groupID, label, maxUses, expiresAt, createdBy)
	if err != nil {
		return fmt.Errorf("creando token de enrolamiento: %w", err)
	}
	return nil
}

func (s *Store) ListEnrollmentTokens(ctx context.Context, allGroups bool, allowedGroupIDs []string) ([]domain.EnrollmentTokenSummary, error) {
	query := `
		SELECT encode(t.token_hash, 'hex'), t.group_id::text, g.name, t.label,
		       t.max_uses, t.uses_count, t.expires_at, t.revoked_at, t.created_at, t.last_used_at
		FROM enrollment_tokens t
		JOIN groups g ON g.id = t.group_id
	`
	var args []any
	if !allGroups {
		query += ` WHERE t.group_id::text = ANY($1)`
		args = append(args, allowedGroupIDs)
	}
	query += ` ORDER BY t.created_at DESC LIMIT 200`

	rows, err := s.q.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("listando tokens de enrolamiento: %w", err)
	}
	defer rows.Close()

	out := []domain.EnrollmentTokenSummary{}
	for rows.Next() {
		var t domain.EnrollmentTokenSummary
		if err := rows.Scan(
			&t.TokenHash, &t.GroupID, &t.GroupName, &t.Label,
			&t.MaxUses, &t.UsesCount, &t.ExpiresAt, &t.RevokedAt, &t.CreatedAt, &t.LastUsedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) GetEnrollmentTokenGroup(ctx context.Context, tokenHash []byte) (string, error) {
	var groupID string
	err := s.q.QueryRow(ctx, `SELECT group_id::text FROM enrollment_tokens WHERE token_hash = $1`, tokenHash).Scan(&groupID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", domain.ErrNotFound
	}
	return groupID, err
}

func (s *Store) RevokeEnrollmentToken(ctx context.Context, tokenHash []byte) error {
	tag, err := s.q.Exec(ctx, `
		UPDATE enrollment_tokens
		SET revoked_at = now()
		WHERE token_hash = $1 AND revoked_at IS NULL
	`, tokenHash)
	if err != nil {
		return fmt.Errorf("revocando token: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}