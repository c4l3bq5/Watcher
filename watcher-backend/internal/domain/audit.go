package domain

import (
	"encoding/json"
	"time"
)

// AuditEntry es una fila de audit_log lista para exponer en la consola.
// La tabla (y sus índices idx_audit_log_at / idx_audit_log_actor) ya existe
// desde 00001_init_v2.sql: no requiere migración.
type AuditEntry struct {
	ID            int64           `json:"id"`
	At            time.Time       `json:"at"`
	ActorType     string          `json:"actorType"`           // admin | device | system
	ActorUsername string          `json:"actorUsername"`       // 'device:<id>' o 'system' si no es admin
	ActorRole     string          `json:"actorRole,omitempty"` // rol en ese momento (sin FK)
	Action        string          `json:"action"`
	Target        string          `json:"target,omitempty"`
	IPAddress     string          `json:"ipAddress,omitempty"`
	Detail        json.RawMessage `json:"detail,omitempty"` // jsonb o null
}
