package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/tercia/watcher-backend/internal/auth"
	"github.com/tercia/watcher-backend/internal/domain"
	"github.com/tercia/watcher-backend/internal/store"
)

const (
	SessionTTL   = 12 * time.Hour
	ReauthWindow = 5 * time.Minute
)

type AdminAuthService struct {
	store *store.Store
	local auth.Authenticator
}

func NewAdminAuthService(st *store.Store) *AdminAuthService {
	return &AdminAuthService{
		store: st,
		local: auth.LocalAuthenticator{},
	}
}

// BootstrapSuperAdmin crea el primer super_admin solo si la tabla admin_users está vacía.
func (s *AdminAuthService) BootstrapSuperAdmin(ctx context.Context, username, password string) (bool, error) {
	n, err := s.store.CountAdminUsers(ctx)
	if err != nil {
		return false, fmt.Errorf("contando administradores: %w", err)
	}
	if n > 0 {
		return false, nil
	}

	hash, err := auth.HashPassword(password)
	if err != nil {
		return false, fmt.Errorf("generando hash inicial: %w", err)
	}
	if err := s.store.CreateBootstrapSuperAdmin(ctx, strings.TrimSpace(username), "Super Administrador", hash); err != nil {
		return false, fmt.Errorf("creando super_admin inicial: %w", err)
	}
	return true, nil
}

func (s *AdminAuthService) Login(ctx context.Context, in domain.LoginInput) (domain.LoginResult, error) {
	username := strings.TrimSpace(in.Username)
	if username == "" || in.Password == "" {
		return domain.LoginResult{}, domain.ErrUnauthorized
	}

	user, err := s.store.GetAdminByUsername(ctx, username)
	if err != nil {
		return domain.LoginResult{}, domain.ErrUnauthorized
	}
	if !user.IsActive {
		return domain.LoginResult{}, domain.ErrUserInactive
	}

	if err := s.local.Verify(ctx, user, in.Password); err != nil {
		return domain.LoginResult{}, domain.ErrUnauthorized
	}

	rawToken, err := auth.GenerateToken()
	if err != nil {
		return domain.LoginResult{}, fmt.Errorf("generando token de sesión: %w", err)
	}
	tokenHash := auth.HashToken(rawToken)
	expiresAt := time.Now().UTC().Add(SessionTTL)

	var grants []domain.PermissionGrant
	err = s.store.InTx(ctx, func(tx *store.Store) error {
		if err := tx.CreateAdminSession(ctx, tokenHash, user.ID, in.IPAddress, in.UserAgent, expiresAt); err != nil {
			return err
		}
		grants, err = tx.GetAdminGrants(ctx, user.ID)
		if err != nil {
			return err
		}
		_ = tx.InsertAdminAudit(ctx, user, "admin_login", user.Username, in.IPAddress, map[string]string{
			"provider": user.AuthProvider,
		})
		return nil
	})
	if err != nil {
		return domain.LoginResult{}, err
	}

	return domain.LoginResult{
		Token:       rawToken,
		ExpiresAt:   expiresAt,
		User:        user,
		Permissions: grants,
	}, nil
}

func (s *AdminAuthService) Reauth(ctx context.Context, sess domain.AdminSession, password, ip string) (time.Time, error) {
	if err := s.local.Verify(ctx, sess.User, password); err != nil {
		return time.Time{}, domain.ErrUnauthorized
	}
	if err := s.store.TouchSessionReauth(ctx, sess.TokenHash); err != nil {
		return time.Time{}, err
	}
	_ = s.store.InsertAdminAudit(ctx, sess.User, "admin_reauth", sess.User.Username, ip, map[string]any{})
	return time.Now().UTC().Add(ReauthWindow), nil
}

// VerifyAdvancedAccess valida la contraseña actual del usuario en sesión y exige permiso policies.write o super admin.
// Registra auditoría tanto de éxito como de fallo.
func (s *AdminAuthService) VerifyAdvancedAccess(ctx context.Context, sess domain.AdminSession, password, ip string) error {
	if !sess.User.IsSuperAdmin && !sess.HasPermission("policies.write", "") {
		return domain.ErrForbidden
	}
	if err := s.local.Verify(ctx, sess.User, password); err != nil {
		if s.store != nil {
			_ = s.store.InsertAdminAudit(ctx, sess.User, "verify_password_failed", "advanced_policy_json", ip, map[string]any{})
		}
		return domain.ErrUnauthorized
	}
	if s.store != nil {
		_ = s.store.InsertAdminAudit(ctx, sess.User, "unlock_advanced_policy_json", "advanced_policy_json", ip, map[string]any{})
	}
	return nil
}

func (s *AdminAuthService) Logout(ctx context.Context, sess domain.AdminSession, ip string) error {
	if err := s.store.RevokeAdminSession(ctx, sess.TokenHash); err != nil {
		return err
	}
	_ = s.store.InsertAdminAudit(ctx, sess.User, "admin_logout", sess.User.Username, ip, map[string]any{})
	return nil
}

// Authorize comprueba permiso con alcance de grupo y exige reautenticación reciente si es peligroso.
func (s *AdminAuthService) Authorize(ctx context.Context, sess domain.AdminSession, permission, groupID string) error {
	if !sess.HasPermission(permission, groupID) {
		return domain.ErrForbidden
	}
	dangerous, err := s.store.IsPermissionDangerous(ctx, permission)
	if err != nil {
		return err
	}
	if dangerous && !sess.HasRecentReauth(ReauthWindow) {
		return domain.ErrReauthRequired
	}
	return nil
}