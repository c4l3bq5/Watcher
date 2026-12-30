package store

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/tercia/watcher-backend/internal/domain"
)

// auditSelect es la proyección común de audit_log (columnas ya existentes en
// 00001_init_v2.sql; no hay que migrar nada).
const auditSelect = `
	SELECT id, at, actor_type, COALESCE(actor_username, ''), COALESCE(actor_role, ''),
	       action, COALESCE(target, ''), COALESCE(ip_address, ''), detail
	FROM audit_log`

// ListAuditLogs devuelve las entradas de auditoría más recientes paginadas
// por offset. `at DESC, id DESC` usa idx_audit_log_at.
func (s *Store) ListAuditLogs(ctx context.Context, limit, offset int) ([]domain.AuditEntry, error) {
	rows, err := s.q.Query(ctx, auditSelect+`
		ORDER BY at DESC, id DESC
		LIMIT $1 OFFSET $2`, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("listando audit_log: %w", err)
	}
	defer rows.Close()

	out := []domain.AuditEntry{}
	for rows.Next() {
		var (
			e      domain.AuditEntry
			detail []byte
		)
		if err := rows.Scan(
			&e.ID, &e.At, &e.ActorType, &e.ActorUsername, &e.ActorRole,
			&e.Action, &e.Target, &e.IPAddress, &detail,
		); err != nil {
			return nil, fmt.Errorf("escaneando audit_log: %w", err)
		}
		if detail != nil {
			e.Detail = json.RawMessage(detail)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// CountAuditLogs devuelve el total de entradas de auditoría para la paginación.
func (s *Store) CountAuditLogs(ctx context.Context) (int64, error) {
	var n int64
	if err := s.q.QueryRow(ctx, "SELECT COUNT(*) FROM audit_log").Scan(&n); err != nil {
		return 0, fmt.Errorf("contando audit_log: %w", err)
	}
	return n, nil
}
