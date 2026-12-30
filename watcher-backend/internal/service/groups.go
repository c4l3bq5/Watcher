package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/tercia/watcher-backend/internal/domain"
	"github.com/tercia/watcher-backend/internal/doorbell"
	"github.com/tercia/watcher-backend/internal/store"
)

type GroupsService struct {
	store *store.Store
	auth  *AdminAuthService
	hub   *doorbell.Hub
}

func NewGroupsService(st *store.Store, authSvc *AdminAuthService, hub *doorbell.Hub) *GroupsService {
	return &GroupsService{store: st, auth: authSvc, hub: hub}
}

func canonicalizePolicy(raw json.RawMessage) (json.RawMessage, string, []string, error) {
	if len(strings.TrimSpace(string(raw))) == 0 {
		raw = json.RawMessage(`{}`)
	}

	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
		return nil, "", nil, fmt.Errorf("%w: policy debe ser un objeto JSON válido", domain.ErrBadInput)
	}

	canonical, err := json.Marshal(obj)
	if err != nil {
		return nil, "", nil, fmt.Errorf("serializando política: %w", err)
	}
	sum := sha256.Sum256(canonical)
	hash := hex.EncodeToString(sum[:])

	warnings := []string{}
	if vpnOn, ok := obj["vpn_filter_enabled"].(bool); ok && vpnOn {
		warnings = append(warnings, "vpn_filter_enabled activo: Android solo permite una VPN activa por equipo; verifica convivencia con Kaspersky u otra VPN corporativa.")
	}
	return canonical, hash, warnings, nil
}

func (s *GroupsService) CreateGroup(ctx context.Context, sess domain.AdminSession, in domain.CreateGroupInput, ip string) (domain.GroupDetail, error) {
	if err := s.auth.Authorize(ctx, sess, "groups.write", ""); err != nil {
		return domain.GroupDetail{}, err
	}

	name := strings.TrimSpace(in.Name)
	if name == "" {
		return domain.GroupDetail{}, fmt.Errorf("%w: name requerido", domain.ErrBadInput)
	}
	syncContacts := true
	if in.SyncContacts != nil {
		syncContacts = *in.SyncContacts
	}

	pol, hash, _, err := canonicalizePolicy(in.Policy)
	if err != nil {
		return domain.GroupDetail{}, err
	}

	var groupID string
	err = s.store.InTx(ctx, func(tx *store.Store) error {
		var err error
		groupID, err = tx.CreateGroup(ctx, name, strings.TrimSpace(in.Description), in.ParentID, strings.TrimSpace(in.Kind), pol, hash, syncContacts, sess.User.ID)
		if err != nil {
			return err
		}
		if err := tx.InsertPolicyVersion(ctx, groupID, 1, pol, hash, true, sess.User.ID); err != nil {
			return err
		}
		return tx.InsertAdminAudit(ctx, sess.User, "create_group", groupID, ip, map[string]any{
			"name":     name,
			"parentId": in.ParentID,
			"kind":     in.Kind,
		})
	})
	if err != nil {
		return domain.GroupDetail{}, err
	}
	return s.GetGroupDetail(ctx, sess, groupID)
}

func (s *GroupsService) UpdateGroup(ctx context.Context, sess domain.AdminSession, groupID string, in domain.UpdateGroupInput, ip string) (domain.GroupDetail, error) {
	if err := s.auth.Authorize(ctx, sess, "groups.write", groupID); err != nil {
		return domain.GroupDetail{}, err
	}
	err := s.store.InTx(ctx, func(tx *store.Store) error {
		if err := tx.UpdateGroup(ctx, groupID, in, sess.User.ID); err != nil {
			return err
		}
		return tx.InsertAdminAudit(ctx, sess.User, "update_group", groupID, ip, in)
	})
	if err != nil {
		return domain.GroupDetail{}, err
	}
	return s.GetGroupDetail(ctx, sess, groupID)
}

func (s *GroupsService) GetGroupDetail(ctx context.Context, sess domain.AdminSession, groupID string) (domain.GroupDetail, error) {
	if err := s.auth.Authorize(ctx, sess, "policies.read", groupID); err != nil {
		return domain.GroupDetail{}, err
	}
	detail, err := s.store.GetGroupDetail(ctx, groupID)
	if err != nil {
		return domain.GroupDetail{}, err
	}
	versions, err := s.store.ListPolicyVersions(ctx, detail.ID)
	if err != nil {
		return domain.GroupDetail{}, err
	}
	detail.Versions = versions
	return detail, nil
}

func (s *GroupsService) UpdatePolicy(ctx context.Context, sess domain.AdminSession, groupID string, in domain.UpdatePolicyInput, ip string) (domain.UpdatePolicyResult, error) {
	if err := s.auth.Authorize(ctx, sess, "policies.write", groupID); err != nil {
		return domain.UpdatePolicyResult{}, err
	}

	pol, hash, warnings, err := canonicalizePolicy(in.Policy)
	if err != nil {
		return domain.UpdatePolicyResult{}, err
	}

	var nextVer int
	err = s.store.InTx(ctx, func(tx *store.Store) error {
		var err error
		nextVer, err = tx.UpdateGroupPolicy(ctx, groupID, pol, hash, sess.User.ID)
		if err != nil {
			return err
		}
		if err := tx.InsertPolicyVersion(ctx, groupID, nextVer, pol, hash, in.MarkLastKnownGood, sess.User.ID); err != nil {
			return err
		}
		return tx.InsertAdminAudit(ctx, sess.User, "update_group_policy", groupID, ip, map[string]any{
			"version":    nextVer,
			"policyHash": hash,
			"warnings":   warnings,
		})
	})
	if err != nil {
		return domain.UpdatePolicyResult{}, err
	}
	if s.hub != nil {
		s.hub.WakeGroup(groupID, "policy")
	}

	return domain.UpdatePolicyResult{
		GroupID:       groupID,
		PolicyVersion: nextVer,
		PolicyHash:    hash,
		Warnings:      warnings,
	}, nil
}

func (s *GroupsService) RollbackPolicy(ctx context.Context, sess domain.AdminSession, groupID string, targetVersion int, ip string) (domain.UpdatePolicyResult, error) {
	if targetVersion <= 0 {
		return domain.UpdatePolicyResult{}, fmt.Errorf("%w: version > 0 requerida", domain.ErrBadInput)
	}
	if err := s.auth.Authorize(ctx, sess, "policies.rollback", groupID); err != nil {
		return domain.UpdatePolicyResult{}, err
	}

	prev, err := s.store.GetPolicyVersion(ctx, groupID, targetVersion)
	if err != nil {
		return domain.UpdatePolicyResult{}, err
	}
	pol, hash, warnings, err := canonicalizePolicy(prev.Policy)
	if err != nil {
		return domain.UpdatePolicyResult{}, err
	}

	var nextVer int
	err = s.store.InTx(ctx, func(tx *store.Store) error {
		var err error
		nextVer, err = tx.UpdateGroupPolicy(ctx, groupID, pol, hash, sess.User.ID)
		if err != nil {
			return err
		}
		if err := tx.InsertPolicyVersion(ctx, groupID, nextVer, pol, hash, false, sess.User.ID); err != nil {
			return err
		}
		return tx.InsertAdminAudit(ctx, sess.User, "rollback_group_policy", groupID, ip, map[string]any{
			"rolledBackTo": targetVersion,
			"newVersion":   nextVer,
			"policyHash":   hash,
		})
	})
	if err != nil {
		return domain.UpdatePolicyResult{}, err
	}
	if s.hub != nil {
		s.hub.WakeGroup(groupID, "policy")
	}

	return domain.UpdatePolicyResult{
		GroupID:       groupID,
		PolicyVersion: nextVer,
		PolicyHash:    hash,
		Warnings:      warnings,
	}, nil
}