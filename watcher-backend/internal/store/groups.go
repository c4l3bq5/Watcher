package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/tercia/watcher-backend/internal/domain"
)

func (s *Store) CreateGroup(ctx context.Context, name, desc string, parentID *string, kind string, policy json.RawMessage, policyHash string, syncContacts bool, createdBy string) (string, error) {
	if kind == "" {
		kind = "group"
	}
	var id string
	err := s.q.QueryRow(ctx, `
		INSERT INTO groups (name, description, parent_id, kind, policy, policy_hash, policy_version, sync_contacts, created_by, updated_by)
		VALUES ($1, NULLIF($2, ''), NULLIF($3, '')::uuid, $4, $5::jsonb, $6, 1, $7, $8::uuid, $8::uuid)
		RETURNING id::text
	`, name, desc, derefStr(parentID), kind, string(policy), policyHash, syncContacts, createdBy).Scan(&id)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return "", domain.ErrConflict
		}
		return "", fmt.Errorf("creando grupo: %w", err)
	}
	return id, nil
}

func derefStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func (s *Store) UpdateGroup(ctx context.Context, groupID string, in domain.UpdateGroupInput, updatedBy string) error {
	_, err := s.q.Exec(ctx, `
		UPDATE groups
		SET name          = COALESCE(NULLIF($2, ''), name),
		    description   = COALESCE($3, description),
		    parent_id     = CASE WHEN $4 THEN NULL WHEN NULLIF($5, '') IS NOT NULL THEN $5::uuid ELSE parent_id END,
		    kind          = COALESCE(NULLIF($6, ''), kind),
		    sync_contacts = COALESCE($7, sync_contacts),
		    updated_by    = $8::uuid,
		    updated_at    = now()
		WHERE id = $1::uuid
	`, groupID, derefStr(in.Name), in.Description, in.ClearParent, derefStr(in.ParentID), derefStr(in.Kind), in.SyncContacts, updatedBy)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return domain.ErrConflict
		}
		return fmt.Errorf("actualizando grupo: %w", err)
	}
	return nil
}

func (s *Store) GetGroupDetail(ctx context.Context, groupID string) (domain.GroupDetail, error) {
	var g domain.GroupDetail
	err := s.q.QueryRow(ctx, `
		SELECT g.id::text, g.parent_id::text, g.kind, g.name, g.description, g.policy, g.policy_hash, g.policy_version,
		       g.maintenance_window, g.sync_contacts, COUNT(d.id)::int AS device_count, g.updated_at
		FROM groups g
		LEFT JOIN devices d ON d.group_id = g.id
		WHERE g.id::text = $1
		GROUP BY g.id
	`, groupID).Scan(
		&g.ID, &g.ParentID, &g.Kind, &g.Name, &g.Description, &g.Policy, &g.PolicyHash, &g.PolicyVersion,
		&g.MaintenanceWindow, &g.SyncContacts, &g.DeviceCount, &g.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.GroupDetail{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.GroupDetail{}, fmt.Errorf("consultando grupo: %w", err)
	}
	return g, nil
}

func (s *Store) ListPolicyVersions(ctx context.Context, groupID string) ([]domain.PolicyVersion, error) {
	rows, err := s.q.Query(ctx, `
		SELECT id::text, version, policy, policy_hash, is_last_known_good, created_at
		FROM policy_versions
		WHERE group_id = $1::uuid
		ORDER BY version DESC
		LIMIT 50
	`, groupID)
	if err != nil {
		return nil, fmt.Errorf("listando historial de políticas: %w", err)
	}
	defer rows.Close()

	out := []domain.PolicyVersion{}
	for rows.Next() {
		var v domain.PolicyVersion
		if err := rows.Scan(&v.ID, &v.Version, &v.Policy, &v.PolicyHash, &v.IsLastKnownGood, &v.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Store) GetPolicyVersion(ctx context.Context, groupID string, version int) (domain.PolicyVersion, error) {
	var v domain.PolicyVersion
	err := s.q.QueryRow(ctx, `
		SELECT id::text, version, policy, policy_hash, is_last_known_good, created_at
		FROM policy_versions
		WHERE group_id = $1::uuid AND version = $2
	`, groupID, version).Scan(&v.ID, &v.Version, &v.Policy, &v.PolicyHash, &v.IsLastKnownGood, &v.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.PolicyVersion{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.PolicyVersion{}, fmt.Errorf("consultando versión de política: %w", err)
	}
	return v, nil
}

func (s *Store) UpdateGroupPolicy(ctx context.Context, groupID string, policy json.RawMessage, policyHash, updatedBy string) (int, error) {
	var nextVersion int
	err := s.q.QueryRow(ctx, `
		UPDATE groups
		SET policy         = $2::jsonb,
		    policy_hash    = $3,
		    policy_version = policy_version + 1,
		    updated_by     = $4::uuid,
		    updated_at     = now()
		WHERE id = $1::uuid
		RETURNING policy_version
	`, groupID, string(policy), policyHash, updatedBy).Scan(&nextVersion)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, domain.ErrNotFound
	}
	if err != nil {
		return 0, fmt.Errorf("actualizando política de grupo: %w", err)
	}
	return nextVersion, nil
}

func (s *Store) InsertPolicyVersion(ctx context.Context, groupID string, version int, policy json.RawMessage, policyHash string, isLKG bool, createdBy string) error {
	if isLKG {
		_, _ = s.q.Exec(ctx, `
			UPDATE policy_versions
			SET is_last_known_good = false
			WHERE group_id = $1::uuid AND is_last_known_good = true
		`, groupID)
	}
	_, err := s.q.Exec(ctx, `
		INSERT INTO policy_versions (group_id, version, policy, policy_hash, is_last_known_good, created_by)
		VALUES ($1::uuid, $2, $3::jsonb, $4, $5, $6::uuid)
	`, groupID, version, string(policy), policyHash, isLKG, createdBy)
	if err != nil {
		return fmt.Errorf("registrando versión de política: %w", err)
	}
	return nil
}

func (s *Store) GetGroupKind(ctx context.Context, groupID string) (string, error) {
	var kind string
	err := s.q.QueryRow(ctx, `SELECT kind FROM groups WHERE id::text = $1`, groupID).Scan(&kind)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", domain.ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("consultando tipo de grupo: %w", err)
	}
	return kind, nil
}

// GroupHierarchyNode representa un nodo dentro de la cadena de herencia padre -> hijo.
type GroupHierarchyNode struct {
	ID     string
	Name   string
	Kind   string
	Policy json.RawMessage
}

// GetGroupPolicyChain devuelve la cadena ordenada desde la carpeta raíz hasta groupID.
func (s *Store) GetGroupPolicyChain(ctx context.Context, groupID string) ([]GroupHierarchyNode, error) {
	rows, err := s.q.Query(ctx, `
		WITH RECURSIVE chain AS (
			SELECT id, parent_id, name, kind, policy, 0 AS depth
			FROM groups
			WHERE id::text = $1
			UNION ALL
			SELECT g.id, g.parent_id, g.name, g.kind, g.policy, c.depth + 1
			FROM groups g
			JOIN chain c ON g.id = c.parent_id
			WHERE c.depth < 16
		)
		SELECT id::text, name, kind, policy
		FROM chain
		ORDER BY depth DESC
	`, groupID)
	if err != nil {
		return nil, fmt.Errorf("consultando cadena de políticas: %w", err)
	}
	defer rows.Close()

	out := []GroupHierarchyNode{}
	for rows.Next() {
		var n GroupHierarchyNode
		if err := rows.Scan(&n.ID, &n.Name, &n.Kind, &n.Policy); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, domain.ErrNotFound
	}
	return out, nil
}

// ListDescendantGroupIDs devuelve todos los IDs descendientes (subcarpetas y perfiles) de groupID.
func (s *Store) ListDescendantGroupIDs(ctx context.Context, groupID string) ([]string, error) {
	rows, err := s.q.Query(ctx, `
		WITH RECURSIVE tree AS (
			SELECT id, 0 AS depth
			FROM groups
			WHERE parent_id::text = $1
			UNION ALL
			SELECT g.id, t.depth + 1
			FROM groups g
			JOIN tree t ON g.parent_id = t.id
			WHERE t.depth < 16
		)
		SELECT id::text FROM tree
	`, groupID)
	if err != nil {
		return nil, fmt.Errorf("listando descendientes de grupo: %w", err)
	}
	defer rows.Close()

	out := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// Métodos de mantenimiento para internal/jobs

func (s *Store) ExpireStaleCommands(ctx context.Context) (int64, error) {
	tag, err := s.q.Exec(ctx, `
		UPDATE commands
		SET status = 'expired', finished_at = now()
		WHERE status IN ('pending', 'delivered')
		  AND expires_at IS NOT NULL
		  AND expires_at <= now()
	`)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

func (s *Store) EndExpiredOverrides(ctx context.Context) (int64, error) {
	var closed int64
	err := s.InTx(ctx, func(tx *Store) error {
		rows, err := tx.q.Query(ctx, `
			UPDATE device_overrides
			SET ended_at = now()
			WHERE ended_at IS NULL AND expires_at <= now()
			RETURNING device_id::text
		`)
		if err != nil {
			return err
		}
		defer rows.Close()

		devIDs := []string{}
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				return err
			}
			devIDs = append(devIDs, id)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		closed = int64(len(devIDs))
		if closed == 0 {
			return nil
		}

		// Devuelve a 'managed' solo los equipos que ya no tienen ningún override activo
		_, err = tx.q.Exec(ctx, `
			UPDATE devices d
			SET mode = 'managed'
			WHERE d.id::text = ANY($1)
			  AND NOT EXISTS (
				SELECT 1 FROM device_overrides o
				WHERE o.device_id = d.id AND o.ended_at IS NULL
			  )
		`, devIDs)
		return err
	})
	return closed, err
}