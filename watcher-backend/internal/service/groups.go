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
	if err := domain.NormalizeAndValidateCorporateLinks(obj); err != nil {
		return nil, "", nil, fmt.Errorf("%w: %v", domain.ErrBadInput, err)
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

// NormalizeGroupKind unifica los tipos de nodo en 'folder' (Carpeta/Subcarpeta) o 'profile' (Perfil).
// Los registros legados 'group' se tratan como perfiles hoja para mantener compatibilidad.
func NormalizeGroupKind(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "folder":
		return "folder"
	default:
		return "profile"
	}
}

// ValidateHierarchyParent impide anidar nodos dentro de un perfil o crear auto-referencias.
func ValidateHierarchyParent(parentID, parentKind, selfID string) error {
	pID := strings.TrimSpace(parentID)
	if pID == "" {
		return nil
	}
	if selfID != "" && pID == selfID {
		return fmt.Errorf("%w: una carpeta no puede ser su propio padre", domain.ErrBadInput)
	}
	if strings.ToLower(strings.TrimSpace(parentKind)) != "folder" {
		return fmt.Errorf("%w: no se pueden crear carpetas ni perfiles dentro de un perfil", domain.ErrBadInput)
	}
	return nil
}

func (s *GroupsService) CreateGroup(ctx context.Context, sess domain.AdminSession, in domain.CreateGroupInput, ip string) (domain.GroupDetail, error) {
	if err := s.auth.Authorize(ctx, sess, "groups.write", ""); err != nil {
		return domain.GroupDetail{}, err
	}

	name := strings.TrimSpace(in.Name)
	if name == "" {
		return domain.GroupDetail{}, fmt.Errorf("%w: name requerido", domain.ErrBadInput)
	}
	kind := NormalizeGroupKind(in.Kind)

	var cleanParentID *string
	if in.ParentID != nil && strings.TrimSpace(*in.ParentID) != "" {
		pID := strings.TrimSpace(*in.ParentID)
		parentKind, err := s.store.GetGroupKind(ctx, pID)
		if err != nil {
			return domain.GroupDetail{}, err
		}
		if err := ValidateHierarchyParent(pID, parentKind, ""); err != nil {
			return domain.GroupDetail{}, err
		}
		cleanParentID = &pID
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
		groupID, err = tx.CreateGroup(ctx, name, strings.TrimSpace(in.Description), cleanParentID, kind, pol, hash, syncContacts, sess.User.ID)
		if err != nil {
			return err
		}
		if err := tx.InsertPolicyVersion(ctx, groupID, 1, pol, hash, true, sess.User.ID); err != nil {
			return err
		}
		return tx.InsertAdminAudit(ctx, sess.User, "create_group", groupID, ip, map[string]any{
			"name":     name,
			"parentId": cleanParentID,
			"kind":     kind,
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
	if in.Kind != nil && strings.TrimSpace(*in.Kind) != "" {
		normalized := NormalizeGroupKind(*in.Kind)
		in.Kind = &normalized
		if normalized != "folder" {
			descendants, err := s.store.ListDescendantGroupIDs(ctx, groupID)
			if err != nil {
				return domain.GroupDetail{}, err
			}
			if len(descendants) > 0 {
				return domain.GroupDetail{}, fmt.Errorf("%w: no se puede convertir a perfil una carpeta que contiene subcarpetas o perfiles", domain.ErrBadInput)
			}
		}
	}
	if !in.ClearParent && in.ParentID != nil && strings.TrimSpace(*in.ParentID) != "" {
		pID := strings.TrimSpace(*in.ParentID)
		parentKind, err := s.store.GetGroupKind(ctx, pID)
		if err != nil {
			return domain.GroupDetail{}, err
		}
		if err := ValidateHierarchyParent(pID, parentKind, groupID); err != nil {
			return domain.GroupDetail{}, err
		}
		descendants, err := s.store.ListDescendantGroupIDs(ctx, groupID)
		if err != nil {
			return domain.GroupDetail{}, err
		}
		for _, d := range descendants {
			if d == pID {
				return domain.GroupDetail{}, fmt.Errorf("%w: no se puede mover una carpeta dentro de uno de sus descendientes", domain.ErrBadInput)
			}
		}
		in.ParentID = &pID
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
	if s.hub != nil {
		s.wakeGroupTree(ctx, groupID)
	}
	return s.GetGroupDetail(ctx, sess, groupID)
}

func (s *GroupsService) wakeGroupTree(ctx context.Context, groupID string) {
	if s.hub == nil {
		return
	}
	s.hub.WakeGroup(groupID, "policy")
	if descendants, err := s.store.ListDescendantGroupIDs(ctx, groupID); err == nil {
		for _, id := range descendants {
			s.hub.WakeGroup(id, "policy")
		}
	}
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

	if chain, err := s.store.GetGroupPolicyChain(ctx, detail.ID); err == nil && len(chain) > 0 {
		if len(chain) > 1 {
			ancestors := make([]domain.GroupAncestor, 0, len(chain)-1)
			parentRaws := make([]json.RawMessage, 0, len(chain)-1)
			inheritedLinks := make([]domain.InheritedCorporateLink, 0)
			seenLinkURL := map[string]int{}
			for _, n := range chain[:len(chain)-1] {
				ancestors = append(ancestors, domain.GroupAncestor{
					ID:   n.ID,
					Name: n.Name,
					Kind: n.Kind,
				})
				parentRaws = append(parentRaws, n.Policy)
				for _, l := range domain.ExtractCorporateLinks(n.Policy) {
					key := strings.ToLower(l.URL)
					entry := domain.InheritedCorporateLink{
						ID:              l.ID,
						Name:            l.Name,
						URL:             l.URL,
						SourceGroupID:   n.ID,
						SourceGroupName: n.Name,
					}
					if idx, exists := seenLinkURL[key]; exists {
						inheritedLinks[idx] = entry
					} else {
						seenLinkURL[key] = len(inheritedLinks)
						inheritedLinks = append(inheritedLinks, entry)
					}
				}
			}
			detail.Ancestors = ancestors
			if len(inheritedLinks) > 0 {
				detail.InheritedLinks = inheritedLinks
			}
			if inherited, _, err := domain.MergePolicyChain(parentRaws); err == nil {
				detail.InheritedPolicy = inherited
			}
		}
		allRaws := make([]json.RawMessage, len(chain))
		for i, n := range chain {
			allRaws[i] = n.Policy
		}
		if effective, _, err := domain.MergePolicyChain(allRaws); err == nil {
			detail.EffectivePolicy = effective
		}
	}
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
		s.wakeGroupTree(ctx, groupID)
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
		s.wakeGroupTree(ctx, groupID)
	}

	return domain.UpdatePolicyResult{
		GroupID:       groupID,
		PolicyVersion: nextVer,
		PolicyHash:    hash,
		Warnings:      warnings,
	}, nil
}