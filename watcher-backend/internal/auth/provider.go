package auth

import (
	"context"

	"github.com/tercia/watcher-backend/internal/domain"
)

type Authenticator interface {
	Verify(ctx context.Context, user domain.AdminUser, password string) error
}

type LocalAuthenticator struct{}

func (LocalAuthenticator) Verify(_ context.Context, user domain.AdminUser, password string) error {
	if user.AuthProvider != "local" || user.PasswordHash == nil {
		return domain.ErrUnauthorized
	}
	if !CheckPassword(*user.PasswordHash, password) {
		return domain.ErrUnauthorized
	}
	return nil
}