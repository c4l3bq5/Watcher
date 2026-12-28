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

func (s *Store) CountAdminUsers(ctx context.Context) (int, error) {
	var n int
	err := s.q.QueryRow(ctx, `SELECT COUNT(*) FROM admin_users`).Scan(&n)
	return n, err
}

func (s *Store) CreateBootstrapSuperAdmin(ctx context.Context, username, displayName, passwordHash string) error {
	_, err := s.q.Exec(ctx, `
		INSERT INTO admin_users (username, display_name, auth_provider, password_hash, is_super_admin, is_active)
		VALUES ($1, $2, 'local', $3, true, true)
		ON CONFLICT DO NOTHING
	`, username, displayName, passwordHash)
	return err
}

func (s *Store) GetAdminByUsername(ctx context.Context, username string) (domain.AdminUser, error) {
	var u domain.AdminUser
	err := s.q.QueryRow(ctx, `
		SELECT id::text, username, display_name, email, auth_provider, password_hash, is_super_admin, is_active
		FROM admin_users
		WHERE lower(username) = lower($1)
	`, username).Scan(
		&u.ID, &u.Username, &u.DisplayName, &u.Email,
		&u.AuthProvider, &u.PasswordHash, &u.IsSuperAdmin, &u.IsActive,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.AdminUser{}, domain.ErrUnauthorized
	}
	if err != nil {
		return domain.AdminUser{}, fmt.Errorf("buscando admin: %w", err)
	}
	return u, nil
}

func (s *Store) GetAdminGrants(ctx context.Context, userID string) ([]domain.PermissionGrant, error) {
	rows, err := s.q.Query(ctx, `
		SELECT DISTINCT rp.permission, COALESCE(ur.group_id::text, '')
		FROM user_roles ur
		JOIN role_permissions rp ON rp.role_id = ur.role_id
		WHERE ur.user_id = $1::uuid
		ORDER BY rp.permission ASC
	`, userID)
	if err != nil {
		return nil, fmt.Errorf("cargando permisos del usuario: %w", err)
	}
	defer rows.Close()

	grants := []domain.PermissionGrant{}
	for rows.Next() {
		var g domain.PermissionGrant
		if err := rows.Scan(&g.Permission, &g.GroupID); err != nil {
			return nil, err
		}
		grants = append(grants, g)
	}
	return grants, rows.Err()
}

func (s *Store) CreateAdminSession(ctx context.Context, tokenHash []byte, userID, ip, ua string, expiresAt time.Time) error {
	_, err := s.q.Exec(ctx, `
		INSERT INTO admin_sessions (token_hash, user_id, ip_address, user_agent, expires_at)
		VALUES ($1, $2::uuid, NULLIF($3, ''), NULLIF($4, ''), $5)
	`, tokenHash, userID, ip, ua, expiresAt)
	if err != nil {
		return fmt.Errorf("creando sesión de admin: %w", err)
	}
	_, _ = s.q.Exec(ctx, `UPDATE admin_users SET last_login_at = now() WHERE id = $1::uuid`, userID)
	return nil
}

func (s *Store) GetAdminSession(ctx context.Context, tokenHash []byte) (domain.AdminSession, error) {
	var sess domain.AdminSession
	sess.TokenHash = tokenHash

	err := s.q.QueryRow(ctx, `
		SELECT u.id::text, u.username, u.display_name, u.email, u.auth_provider,
		       u.password_hash, u.is_super_admin, u.is_active, s.reauth_at, s.expires_at
		FROM admin_sessions s
		JOIN admin_users u ON u.id = s.user_id
		WHERE s.token_hash = $1
		  AND s.revoked_at IS NULL
		  AND s.expires_at > now()
	`, tokenHash).Scan(
		&sess.User.ID, &sess.User.Username, &sess.User.DisplayName, &sess.User.Email,
		&sess.User.AuthProvider, &sess.User.PasswordHash, &sess.User.IsSuperAdmin,
		&sess.User.IsActive, &sess.ReauthAt, &sess.ExpiresAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.AdminSession{}, domain.ErrUnauthorized
	}
	if err != nil {
		return domain.AdminSession{}, fmt.Errorf("validando sesión de admin: %w", err)
	}
	if !sess.User.IsActive {
		return domain.AdminSession{}, domain.ErrUserInactive
	}

	grants, err := s.GetAdminGrants(ctx, sess.User.ID)
	if err != nil {
		return domain.AdminSession{}, err
	}
	sess.Grants = grants
	return sess, nil
}

func (s *Store) RevokeAdminSession(ctx context.Context, tokenHash []byte) error {
	_, err := s.q.Exec(ctx, `
		UPDATE admin_sessions
		SET revoked_at = now()
		WHERE token_hash = $1 AND revoked_at IS NULL
	`, tokenHash)
	return err
}

func (s *Store) TouchSessionReauth(ctx context.Context, tokenHash []byte) error {
	_, err := s.q.Exec(ctx, `
		UPDATE admin_sessions
		SET reauth_at = now()
		WHERE token_hash = $1 AND revoked_at IS NULL
	`, tokenHash)
	return err
}

func (s *Store) IsPermissionDangerous(ctx context.Context, code string) (bool, error) {
	var dangerous bool
	err := s.q.QueryRow(ctx, `SELECT dangerous FROM permissions WHERE code = $1`, code).Scan(&dangerous)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return dangerous, err
}

func (s *Store) InsertAdminAudit(ctx context.Context, u domain.AdminUser, action, target, ip string, detail any) error {
	raw, _ := json.Marshal(detail)
	roleLabel := "scoped"
	if u.IsSuperAdmin {
		roleLabel = "super_admin"
	}
	_, err := s.q.Exec(ctx, `
		INSERT INTO audit_log (actor_type, actor_user_id, actor_username, actor_role, action, target, ip_address, detail)
		VALUES ('admin', $1::uuid, $2, $3, $4, NULLIF($5, ''), NULLIF($6, ''), $7::jsonb)
	`, u.ID, u.Username, roleLabel, action, target, ip, string(raw))
	return err
}