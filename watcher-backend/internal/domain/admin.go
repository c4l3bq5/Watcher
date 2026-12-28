package domain

import (
	"errors"
	"time"
)

var (
	ErrForbidden      = errors.New("permiso denegado")
	ErrReauthRequired = errors.New("reautenticación requerida para esta acción")
	ErrUserInactive   = errors.New("usuario inactivo")
)

type AdminUser struct {
	ID           string  `json:"id"`
	Username     string  `json:"username"`
	DisplayName  string  `json:"displayName"`
	Email        *string `json:"email,omitempty"`
	AuthProvider string  `json:"authProvider"` // local | ad
	PasswordHash *string `json:"-"`
	IsSuperAdmin bool    `json:"isSuperAdmin"`
	IsActive     bool    `json:"isActive"`
}

type PermissionGrant struct {
	Permission string `json:"permission"`
	GroupID    string `json:"groupId,omitempty"` // vacío = alcance global
}

type AdminSession struct {
	TokenHash []byte
	User      AdminUser
	Grants    []PermissionGrant
	ReauthAt  *time.Time
	ExpiresAt time.Time
}

// HasPermission valida si la sesión tiene perm a nivel global o sobre groupID.
// Si groupID es "", verifica si el usuario posee el permiso en al menos algún ámbito.
func (s AdminSession) HasPermission(perm, groupID string) bool {
	if s.User.IsSuperAdmin {
		return true
	}
	for _, g := range s.Grants {
		if g.Permission != perm {
			continue
		}
		if g.GroupID == "" || groupID == "" || g.GroupID == groupID {
			return true
		}
	}
	return false
}

// AllowedGroupIDs devuelve (true, nil) si tiene alcance global para perm,
// o (false, listaDeGrupos) cuando su rol está acotado a grupos específicos.
func (s AdminSession) AllowedGroupIDs(perm string) (bool, []string) {
	if s.User.IsSuperAdmin {
		return true, nil
	}
	seen := map[string]struct{}{}
	out := []string{}
	for _, g := range s.Grants {
		if g.Permission != perm {
			continue
		}
		if g.GroupID == "" {
			return true, nil
		}
		if _, ok := seen[g.GroupID]; !ok {
			seen[g.GroupID] = struct{}{}
			out = append(out, g.GroupID)
		}
	}
	return false, out
}

func (s AdminSession) HasRecentReauth(window time.Duration) bool {
	return s.ReauthAt != nil && time.Since(*s.ReauthAt) <= window
}

type LoginInput struct {
	Username  string `json:"username"`
	Password  string `json:"password"`
	IPAddress string `json:"-"`
	UserAgent string `json:"-"`
}

type LoginResult struct {
	Token       string            `json:"token"`
	ExpiresAt   time.Time         `json:"expiresAt"`
	User        AdminUser         `json:"user"`
	Permissions []PermissionGrant `json:"permissions"`
}