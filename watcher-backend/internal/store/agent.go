package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/tercia/watcher-backend/internal/domain"
)

func (s *Store) AuthenticateDevice(ctx context.Context, tokenHash []byte) (domain.DeviceIdentity, error) {
	var id domain.DeviceIdentity
	err := s.q.QueryRow(ctx, `
		SELECT id::text, group_id::text, mode
		FROM devices
		WHERE token_hash = $1
		  AND COALESCE(enrollment_status, 'enrolled') <> 'unenrolled'
	`, tokenHash).Scan(&id.DeviceID, &id.GroupID, &id.Mode)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.DeviceIdentity{}, domain.ErrUnauthorized
	}
	if err != nil {
		return domain.DeviceIdentity{}, fmt.Errorf("autenticando dispositivo: %w", err)
	}
	return id, nil
}

// ConsumeEnrollmentToken bloquea la fila, valida vigencia/usos e incrementa uses_count atómicamente.
func (s *Store) ConsumeEnrollmentToken(ctx context.Context, tokenHash []byte) (string, error) {
	var groupID string
	var maxUses, usesCount int
	var expiresAt time.Time
	var revokedAt *time.Time

	err := s.q.QueryRow(ctx, `
		SELECT group_id::text, max_uses, uses_count, expires_at, revoked_at
		FROM enrollment_tokens
		WHERE token_hash = $1
		FOR UPDATE
	`, tokenHash).Scan(&groupID, &maxUses, &usesCount, &expiresAt, &revokedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", domain.ErrInvalidToken
	}
	if err != nil {
		return "", fmt.Errorf("consultando token de enrolamiento: %w", err)
	}
	if revokedAt != nil || time.Now().After(expiresAt) {
		return "", domain.ErrTokenExpired
	}
	if usesCount >= maxUses {
		return "", domain.ErrTokenExhausted
	}

	if _, err := s.q.Exec(ctx, `
		UPDATE enrollment_tokens
		SET uses_count = uses_count + 1, last_used_at = now()
		WHERE token_hash = $1
	`, tokenHash); err != nil {
		return "", fmt.Errorf("actualizando uso de token: %w", err)
	}
	return groupID, nil
}

// UpsertDeviceOnEnroll registra el equipo o renueva su token si se re-enrola el mismo hardware_id.
func (s *Store) UpsertDeviceOnEnroll(ctx context.Context, groupID string, tokenHash []byte, in domain.EnrollInput) (string, error) {
	abis := in.ABIs
	if abis == nil {
		abis = []string{}
	}

	var deviceID string
	var err error
	if in.HardwareID != "" {
		err = s.q.QueryRow(ctx, `
			INSERT INTO devices (
				group_id, display_name, hardware_id, token_hash,
				manufacturer, model, sdk, abis, watcher_version, watcher_version_code, is_device_owner, last_seen_at
			)
			VALUES ($1::uuid, NULLIF($2, ''), $3, $4, NULLIF($5, ''), NULLIF($6, ''), NULLIF($7, 0), $8, NULLIF($9, ''), $10, $11, now())
			ON CONFLICT (hardware_id) DO UPDATE SET
				group_id             = EXCLUDED.group_id,
				display_name         = COALESCE(EXCLUDED.display_name, devices.display_name),
				token_hash           = EXCLUDED.token_hash,
				manufacturer         = COALESCE(EXCLUDED.manufacturer, devices.manufacturer),
				model                = COALESCE(EXCLUDED.model, devices.model),
				sdk                  = COALESCE(EXCLUDED.sdk, devices.sdk),
				abis                 = EXCLUDED.abis,
				watcher_version      = COALESCE(EXCLUDED.watcher_version, devices.watcher_version),
				watcher_version_code = CASE WHEN EXCLUDED.watcher_version_code > 0 THEN EXCLUDED.watcher_version_code ELSE devices.watcher_version_code END,
				is_device_owner      = EXCLUDED.is_device_owner,
				enrollment_status    = 'enrolled',
				unenrolled_at        = NULL,
				last_seen_at         = now()
			RETURNING id::text
		`, groupID, in.DisplayName, in.HardwareID, tokenHash, in.Manufacturer, in.Model, in.SDK, abis, in.WatcherVersion, in.WatcherVersionCode, in.IsDeviceOwner).Scan(&deviceID)
	} else {
		err = s.q.QueryRow(ctx, `
			INSERT INTO devices (
				group_id, display_name, token_hash,
				manufacturer, model, sdk, abis, watcher_version, watcher_version_code, is_device_owner, last_seen_at
			)
			VALUES ($1::uuid, NULLIF($2, ''), $3, NULLIF($4, ''), NULLIF($5, ''), NULLIF($6, 0), $7, NULLIF($8, ''), $9, $10, now())
			RETURNING id::text
		`, groupID, in.DisplayName, tokenHash, in.Manufacturer, in.Model, in.SDK, abis, in.WatcherVersion, in.WatcherVersionCode, in.IsDeviceOwner).Scan(&deviceID)
	}
	if err != nil {
		return "", fmt.Errorf("guardando dispositivo enrolado: %w", err)
	}
	return deviceID, nil
}

type GroupPolicySnapshot struct {
	Policy       json.RawMessage
	PolicyHash   string
	SyncContacts bool
}

func (s *Store) GetGroupPolicy(ctx context.Context, groupID string) (GroupPolicySnapshot, error) {
	var syncContacts bool
	err := s.q.QueryRow(ctx, `
		SELECT sync_contacts
		FROM groups
		WHERE id = $1::uuid
	`, groupID).Scan(&syncContacts)
	if errors.Is(err, pgx.ErrNoRows) {
		return GroupPolicySnapshot{}, domain.ErrNotFound
	}
	if err != nil {
		return GroupPolicySnapshot{}, fmt.Errorf("leyendo política de grupo: %w", err)
	}

	chain, err := s.GetGroupPolicyChain(ctx, groupID)
	if err != nil {
		return GroupPolicySnapshot{}, err
	}
	raws := make([]json.RawMessage, len(chain))
	for i, n := range chain {
		raws[i] = n.Policy
	}
	merged, hash, err := domain.MergePolicyChain(raws)
	if err != nil {
		return GroupPolicySnapshot{}, fmt.Errorf("fusionando cadena de políticas: %w", err)
	}
	return GroupPolicySnapshot{
		Policy:       merged,
		PolicyHash:   hash,
		SyncContacts: syncContacts,
	}, nil
}

type DeviceCheckinIdentity struct {
	DisplayName   string
	GroupName     string
	AssignedUser  string
	AssignedEmail string
}

func (s *Store) GetDeviceCheckinIdentity(ctx context.Context, deviceID string) (DeviceCheckinIdentity, error) {
	var id DeviceCheckinIdentity
	err := s.q.QueryRow(ctx, `
		SELECT COALESCE(d.display_name, ''), COALESCE(g.name, ''),
		       COALESCE(d.assigned_user, ''), COALESCE(d.assigned_email, '')
		FROM devices d
		JOIN groups g ON g.id = d.group_id
		WHERE d.id = $1::uuid
	`, deviceID).Scan(&id.DisplayName, &id.GroupName, &id.AssignedUser, &id.AssignedEmail)
	if errors.Is(err, pgx.ErrNoRows) {
		return DeviceCheckinIdentity{}, domain.ErrNotFound
	}
	if err != nil {
		return DeviceCheckinIdentity{}, fmt.Errorf("leyendo identidad de dispositivo: %w", err)
	}
	return id, nil
}

func (s *Store) UpdateDeviceCheckin(ctx context.Context, deviceID string, in domain.CheckinInput, clockOffset *int) error {
	var abisArg any
	if in.ABIs != nil {
		abisArg = in.ABIs
	}
	_, err := s.q.Exec(ctx, `
		UPDATE devices SET
			battery_level        = COALESCE($2, battery_level),
			watcher_version      = COALESCE(NULLIF($3, ''), watcher_version),
			watcher_version_code = CASE WHEN $11 > 0 THEN $11 ELSE watcher_version_code END,
			is_device_owner      = COALESCE($4, is_device_owner),
			sdk                  = COALESCE($5, sdk),
			abis                 = COALESCE($6, abis),
			applied_policy_hash  = CASE WHEN $7 <> '' THEN $7 ELSE applied_policy_hash END,
			apps_hash            = CASE WHEN $8 <> '' THEN $8 ELSE apps_hash END,
			contacts_hash        = CASE WHEN $9 <> '' THEN $9 ELSE contacts_hash END,
			clock_offset_sec     = COALESCE($10, clock_offset_sec),
			last_seen_at         = now()
		WHERE id = $1::uuid
	`, deviceID, in.BatteryLevel, in.WatcherVersion, in.IsDeviceOwner, in.SDK, abisArg,
		in.AppliedPolicyHash, in.AppsHash, in.ContactsHash, clockOffset, in.WatcherVersionCode)
	if err != nil {
		return fmt.Errorf("actualizando estado de check-in: %w", err)
	}
	return nil
}

func (s *Store) ReplaceDeviceApps(ctx context.Context, deviceID string, apps []domain.DeviceApp) error {
	if _, err := s.q.Exec(ctx, `DELETE FROM device_apps WHERE device_id = $1::uuid`, deviceID); err != nil {
		return fmt.Errorf("limpiando inventario de apps: %w", err)
	}
	if len(apps) == 0 {
		return nil
	}

	idxByPkg := make(map[string]int, len(apps))
	pkgs := make([]string, 0, len(apps))
	codes := make([]int64, 0, len(apps))
	names := make([]*string, 0, len(apps))
	labels := make([]*string, 0, len(apps))
	sysFlags := make([]*bool, 0, len(apps))
	launchFlags := make([]*bool, 0, len(apps))
	hiddenFlags := make([]*bool, 0, len(apps))
	for _, a := range apps {
		if a.Package == "" {
			continue
		}
		if idx, exists := idxByPkg[a.Package]; exists {
			codes[idx] = a.VersionCode
			names[idx] = a.VersionName
			labels[idx] = a.AppLabel
			sysFlags[idx] = a.IsSystem
			launchFlags[idx] = a.IsLaunchable
			hiddenFlags[idx] = a.IsHidden
			continue
		}
		idxByPkg[a.Package] = len(pkgs)
		pkgs = append(pkgs, a.Package)
		codes = append(codes, a.VersionCode)
		names = append(names, a.VersionName)
		labels = append(labels, a.AppLabel)
		sysFlags = append(sysFlags, a.IsSystem)
		launchFlags = append(launchFlags, a.IsLaunchable)
		hiddenFlags = append(hiddenFlags, a.IsHidden)
	}
	if len(pkgs) == 0 {
		return nil
	}

	if _, err := s.q.Exec(ctx, `
		INSERT INTO device_apps (device_id, package, version_code, version_name, app_label, is_system, is_launchable, is_hidden, updated_at)
		SELECT $1::uuid, u.package, u.version_code, u.version_name, u.app_label, u.is_system, u.is_launchable, u.is_hidden, now()
		FROM unnest($2::text[], $3::bigint[], $4::text[], $5::text[], $6::boolean[], $7::boolean[], $8::boolean[])
		  AS u(package, version_code, version_name, app_label, is_system, is_launchable, is_hidden)
		ON CONFLICT (device_id, package) DO UPDATE SET
			version_code  = EXCLUDED.version_code,
			version_name  = EXCLUDED.version_name,
			app_label     = EXCLUDED.app_label,
			is_system     = EXCLUDED.is_system,
			is_launchable = EXCLUDED.is_launchable,
			is_hidden     = EXCLUDED.is_hidden,
			updated_at    = now()
	`, deviceID, pkgs, codes, names, labels, sysFlags, launchFlags, hiddenFlags); err != nil {
		return fmt.Errorf("guardando inventario de apps (%d): %w", len(pkgs), err)
	}
	return nil
}

func (s *Store) ApplyCommandResults(ctx context.Context, deviceID string, results []domain.CommandResult) error {
	for _, res := range results {
		if res.CommandID == "" || (res.Status != "ok" && res.Status != "failed") {
			continue
		}
		payload := res.Result
		if len(payload) == 0 {
			payload = json.RawMessage(`{}`)
		}
		if _, err := s.q.Exec(ctx, `
			UPDATE commands
			SET status = $3, result = $4::jsonb, finished_at = now()
			WHERE id = $1::uuid
			  AND device_id = $2::uuid
			  AND status IN ('pending', 'delivered')
		`, res.CommandID, deviceID, res.Status, string(payload)); err != nil {
			return fmt.Errorf("cerrando comando %s: %w", res.CommandID, err)
		}
	}
	return nil
}

func (s *Store) DeliverPendingCommands(ctx context.Context, deviceID string) ([]domain.Command, error) {
	// Marca primero órdenes expiradas de este dispositivo
	if _, err := s.q.Exec(ctx, `
		UPDATE commands
		SET status = 'expired', finished_at = now()
		WHERE device_id = $1::uuid
		  AND status IN ('pending', 'delivered')
		  AND expires_at IS NOT NULL
		  AND expires_at <= now()
	`, deviceID); err != nil {
		return nil, fmt.Errorf("expirando comandos vencidos: %w", err)
	}

	rows, err := s.q.Query(ctx, `
		UPDATE commands
		SET status = 'delivered', attempts = attempts + 1, delivered_at = now()
		WHERE id IN (
			SELECT id FROM commands
			WHERE device_id = $1::uuid
			  AND status = 'pending'
			  AND (not_before IS NULL OR not_before <= now())
			  AND (expires_at IS NULL OR expires_at > now())
			ORDER BY created_at ASC
			LIMIT 20
			FOR UPDATE SKIP LOCKED
		)
		RETURNING id::text, type, payload
	`, deviceID)
	if err != nil {
		return nil, fmt.Errorf("obteniendo comandos pendientes: %w", err)
	}
	defer rows.Close()

	cmds := []domain.Command{}
	for rows.Next() {
		var c domain.Command
		if err := rows.Scan(&c.ID, &c.Type, &c.Payload); err != nil {
			return nil, err
		}
		cmds = append(cmds, c)
	}
	return cmds, rows.Err()
}

func (s *Store) GetLatestContactsMeta(ctx context.Context) (int64, string, error) {
	var id int64
	var hash string
	err := s.q.QueryRow(ctx, `
		SELECT id, contacts_hash FROM contacts_sync_meta ORDER BY id DESC LIMIT 1
	`).Scan(&id, &hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, "", nil
	}
	return id, hash, err
}

func (s *Store) InsertDeviceAudit(ctx context.Context, deviceID, action, target, ip string, detail any) error {
	raw, _ := json.Marshal(detail)
	_, err := s.q.Exec(ctx, `
		INSERT INTO audit_log (actor_type, actor_username, action, target, ip_address, detail)
		VALUES ('device', $1, $2, $3, NULLIF($4, ''), $5::jsonb)
	`, deviceID, action, target, ip, string(raw))
	return err
}

func (s *Store) ReplaceDevicePolicyOutcomes(ctx context.Context, deviceID, policyHash string, outcomes []domain.PolicyRuleOutcome) error {
	if _, err := s.q.Exec(ctx, `DELETE FROM device_policy_outcomes WHERE device_id = $1::uuid`, deviceID); err != nil {
		return fmt.Errorf("limpiando resultados de política: %w", err)
	}
	if len(outcomes) == 0 {
		return nil
	}
	seen := make(map[string]int, len(outcomes))
	keys := make([]string, 0, len(outcomes))
	statuses := make([]string, 0, len(outcomes))
	classes := make([]string, 0, len(outcomes))
	msgs := make([]string, 0, len(outcomes))
	for _, o := range outcomes {
		if o.RuleKey == "" {
			continue
		}
		st := o.Status
		if st != "ok" && st != "failed" && st != "skipped" {
			st = "ok"
		}
		if idx, ok := seen[o.RuleKey]; ok {
			statuses[idx] = st
			classes[idx] = o.ErrorClass
			msgs[idx] = o.ErrorMessage
			continue
		}
		seen[o.RuleKey] = len(keys)
		keys = append(keys, o.RuleKey)
		statuses = append(statuses, st)
		classes = append(classes, o.ErrorClass)
		msgs = append(msgs, o.ErrorMessage)
	}
	if len(keys) == 0 {
		return nil
	}
	_, err := s.q.Exec(ctx, `
		INSERT INTO device_policy_outcomes (device_id, rule_key, status, error_class, error_message, policy_hash, updated_at)
		SELECT $1::uuid, u.rule_key, u.status, u.error_class, u.error_message, $2, now()
		FROM unnest($3::text[], $4::text[], $5::text[], $6::text[])
		  AS u(rule_key, status, error_class, error_message)
		ON CONFLICT (device_id, rule_key) DO UPDATE SET
			status        = EXCLUDED.status,
			error_class   = EXCLUDED.error_class,
			error_message = EXCLUDED.error_message,
			policy_hash   = EXCLUDED.policy_hash,
			updated_at    = now()
	`, deviceID, policyHash, keys, statuses, classes, msgs)
	if err != nil {
		return fmt.Errorf("guardando resultados de política: %w", err)
	}
	return nil
}

func (s *Store) InsertDeviceDiagnostics(ctx context.Context, deviceID string, payload json.RawMessage, sizeBytes int) (domain.DeviceDiagnostic, error) {
	var diag domain.DeviceDiagnostic
	err := s.q.QueryRow(ctx, `
		INSERT INTO device_diagnostics (device_id, payload, size_bytes)
		VALUES ($1::uuid, $2::jsonb, $3)
		RETURNING id::text, device_id::text, payload, size_bytes, created_at
	`, deviceID, string(payload), sizeBytes).Scan(
		&diag.ID, &diag.DeviceID, &diag.Payload, &diag.SizeBytes, &diag.CreatedAt,
	)
	if err != nil {
		return domain.DeviceDiagnostic{}, fmt.Errorf("guardando diagnóstico del equipo: %w", err)
	}
	return diag, nil
}

func (s *Store) DeleteExpiredDiagnostics(ctx context.Context, maxAge time.Duration) (int64, error) {
	cutoff := time.Now().UTC().Add(-maxAge)
	tag, err := s.q.Exec(ctx, `DELETE FROM device_diagnostics WHERE created_at < $1`, cutoff)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// DeviceAgentReconcileRow contiene el estado actual y deseado para reconciliar update_watcher en check-in.
type DeviceAgentReconcileRow struct {
	DeviceID           string
	GroupID            string
	EnrollmentStatus   string
	ReleaseChannel     string
	GroupTargetCode    int64
	GroupTargetName    string
	GroupTargetSHA256  string
	CurrentVersionCode int64
	CurrentVersionName string
	TrackedTargetCode  int64
	UpdateStatus       string
	Attempts           int
	NextAttemptAt      *time.Time
	LastError          string
	HasActiveUpdateCmd bool
}

func (s *Store) GetDeviceAgentReconcileState(ctx context.Context, deviceID string) (DeviceAgentReconcileRow, error) {
	var row DeviceAgentReconcileRow
	var lastErr *string
	err := s.q.QueryRow(ctx, `
		SELECT d.id::text, d.group_id::text, COALESCE(d.enrollment_status, 'enrolled'),
		       COALESCE(g.release_channel, 'stable'),
		       COALESCE(g.target_agent_version_code, 0), COALESCE(g.target_agent_version_name, ''),
		       COALESCE(g.target_agent_sha256, ''),
		       GREATEST(COALESCE(d.watcher_version_code, 0), COALESCE(da.version_code, 0)),
		       COALESCE(d.watcher_version, ''),
		       COALESCE(d.agent_update_target_code, 0),
		       COALESCE(d.agent_update_status, 'idle'),
		       COALESCE(d.agent_update_attempts, 0),
		       d.agent_update_next_attempt_at,
		       d.agent_update_last_error,
		       EXISTS(
		           SELECT 1 FROM commands c
		           WHERE c.device_id = d.id
		             AND c.type = 'update_watcher'
		             AND c.status IN ('pending', 'delivered')
		             AND (c.expires_at IS NULL OR c.expires_at > now())
		       )
		FROM devices d
		JOIN groups g ON g.id = d.group_id
		LEFT JOIN device_apps da ON da.device_id = d.id AND da.package = 'com.tercia.watchermdm'
		WHERE d.id = $1::uuid
	`, deviceID).Scan(
		&row.DeviceID, &row.GroupID, &row.EnrollmentStatus, &row.ReleaseChannel,
		&row.GroupTargetCode, &row.GroupTargetName, &row.GroupTargetSHA256,
		&row.CurrentVersionCode, &row.CurrentVersionName,
		&row.TrackedTargetCode, &row.UpdateStatus, &row.Attempts,
		&row.NextAttemptAt, &lastErr, &row.HasActiveUpdateCmd,
	)
	if err != nil {
		return DeviceAgentReconcileRow{}, fmt.Errorf("leyendo estado de actualización del equipo: %w", err)
	}
	if lastErr != nil {
		row.LastError = *lastErr
	}
	return row, nil
}

func (s *Store) UpdateDeviceAgentReconcileState(ctx context.Context, deviceID, status string, targetCode int64, attempts int, nextAttemptAt *time.Time, lastError string) error {
	_, err := s.q.Exec(ctx, `
		UPDATE devices
		SET agent_update_status          = $2,
		    agent_update_target_code     = $3,
		    agent_update_attempts        = $4,
		    agent_update_next_attempt_at = $5,
		    agent_update_last_error      = NULLIF($6, '')
		WHERE id = $1::uuid
	`, deviceID, status, targetCode, attempts, nextAttemptAt, lastError)
	if err != nil {
		return fmt.Errorf("actualizando estado de reconciliación OTA: %w", err)
	}
	return nil
}

func (s *Store) EnqueueAutoAgentUpdate(ctx context.Context, deviceID string, payload json.RawMessage, ttl time.Duration) error {
	expiresAt := time.Now().UTC().Add(ttl)
	_, err := s.q.Exec(ctx, `
		INSERT INTO commands (device_id, type, payload, expires_at)
		VALUES ($1::uuid, 'update_watcher', $2::jsonb, $3)
	`, deviceID, string(payload), expiresAt)
	if err != nil {
		return fmt.Errorf("encolando update_watcher automático: %w", err)
	}
	return nil
}

func (s *Store) FindFailedUpdateWatcherReason(ctx context.Context, deviceID string, commandIDs []string) (string, error) {
	if len(commandIDs) == 0 {
		return "", nil
	}
	var resRaw json.RawMessage
	err := s.q.QueryRow(ctx, `
		SELECT COALESCE(result, '{}'::jsonb)
		FROM commands
		WHERE device_id = $1::uuid
		  AND id::text = ANY($2::text[])
		  AND type = 'update_watcher'
		  AND status = 'failed'
		ORDER BY finished_at DESC NULLS LAST
		LIMIT 1
	`, deviceID, commandIDs).Scan(&resRaw)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	var obj map[string]any
	if json.Unmarshal(resRaw, &obj) == nil {
		if r, _ := obj["reason"].(string); r != "" {
			return r, nil
		}
	}
	return "update_watcher_failed", nil
}

// HasCompletedUnenrollCommand indica si alguno de los commandIDs reportados como ok corresponde a unenroll.
func (s *Store) HasCompletedUnenrollCommand(ctx context.Context, deviceID string, commandIDs []string) (bool, error) {
	if len(commandIDs) == 0 {
		return false, nil
	}
	var exists bool
	err := s.q.QueryRow(ctx, `
		SELECT EXISTS(
			SELECT 1 FROM commands
			WHERE device_id = $1::uuid
			  AND id::text = ANY($2::text[])
			  AND type = 'unenroll'
			  AND status = 'ok'
		)
	`, deviceID, commandIDs).Scan(&exists)
	return exists, err
}

// MarkDeviceUnenrolling marca un equipo como en proceso de desvinculación.
func (s *Store) MarkDeviceUnenrolling(ctx context.Context, deviceID string) error {
	tag, err := s.q.Exec(ctx, `
		UPDATE devices
		SET enrollment_status = 'unenrolling'
		WHERE id = $1::uuid
		  AND COALESCE(enrollment_status, 'enrolled') <> 'unenrolled'
	`, deviceID)
	if err != nil {
		return fmt.Errorf("marcando equipo en desvinculación: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// FindActiveUnenrollCommand devuelve el id de la orden unenroll pendiente/entregada si ya existe.
func (s *Store) FindActiveUnenrollCommand(ctx context.Context, deviceID string) (string, bool, error) {
	var id string
	err := s.q.QueryRow(ctx, `
		SELECT id::text FROM commands
		WHERE device_id = $1::uuid
		  AND type = 'unenroll'
		  AND status IN ('pending', 'delivered')
		  AND (expires_at IS NULL OR expires_at > now())
		ORDER BY created_at DESC
		LIMIT 1
	`, deviceID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return id, true, nil
}

// FinalizeDeviceUnenroll marca el equipo como unenrolled, revoca su token y cancela órdenes pendientes.
func (s *Store) FinalizeDeviceUnenroll(ctx context.Context, deviceID, reason string) (time.Time, error) {
	var unenrolledAt time.Time
	err := s.q.QueryRow(ctx, `
		UPDATE devices
		SET enrollment_status = 'unenrolled',
		    unenrolled_at     = COALESCE(unenrolled_at, now()),
		    token_hash        = NULL
		WHERE id = $1::uuid
		RETURNING unenrolled_at
	`, deviceID).Scan(&unenrolledAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, domain.ErrNotFound
	}
	if err != nil {
		return time.Time{}, fmt.Errorf("finalizando desvinculación del equipo: %w", err)
	}

	resRaw, _ := json.Marshal(map[string]string{"reason": reason})
	if _, err := s.q.Exec(ctx, `
		UPDATE commands
		SET status      = 'expired',
		    finished_at = now(),
		    result      = $2::jsonb
		WHERE device_id = $1::uuid
		  AND status IN ('pending', 'delivered')
	`, deviceID, string(resRaw)); err != nil {
		return time.Time{}, fmt.Errorf("cancelando órdenes pendientes: %w", err)
	}
	return unenrolledAt, nil
}