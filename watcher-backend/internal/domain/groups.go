package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"
)

var ErrConflict = errors.New("el recurso ya existe")

type GroupAncestor struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
}

type PolicyVersion struct {
	ID              string          `json:"id"`
	Version         int             `json:"version"`
	Policy          json.RawMessage `json:"policy"`
	PolicyHash      string          `json:"policyHash"`
	IsLastKnownGood bool            `json:"isLastKnownGood"`
	CreatedAt       time.Time       `json:"createdAt"`
}

type GroupDetail struct {
	GroupSummary
	Policy            json.RawMessage `json:"policy"`
	InheritedPolicy   json.RawMessage `json:"inheritedPolicy,omitempty"`
	EffectivePolicy   json.RawMessage `json:"effectivePolicy,omitempty"`
	Ancestors         []GroupAncestor `json:"ancestors,omitempty"`
	MaintenanceWindow json.RawMessage `json:"maintenanceWindow"`
	Versions          []PolicyVersion `json:"versions"`
}

// MergePolicyChain fusiona políticas desde la raíz hasta el nodo hijo (Carpeta -> Subcarpeta -> Perfil).
// Los objetos anidados (p. ej. launcher.texts) se combinan recursivamente; los valores escalares y
// arreglos del hijo sobrescriben a los del padre. Devuelve el JSON canónico y su hash SHA-256.
func MergePolicyChain(chain []json.RawMessage) (json.RawMessage, string, error) {
	merged := map[string]any{}
	for _, raw := range chain {
		if len(raw) == 0 {
			continue
		}
		var obj map[string]any
		if err := json.Unmarshal(raw, &obj); err != nil {
			return nil, "", err
		}
		if obj == nil {
			continue
		}
		deepMergeMap(merged, obj)
	}
	canonical, err := json.Marshal(merged)
	if err != nil {
		return nil, "", err
	}
	sum := sha256.Sum256(canonical)
	return canonical, hex.EncodeToString(sum[:]), nil
}

func deepMergeMap(dst, src map[string]any) {
	for k, sv := range src {
		if svMap, ok := sv.(map[string]any); ok {
			if dvMap, ok2 := dst[k].(map[string]any); ok2 {
				deepMergeMap(dvMap, svMap)
				continue
			}
			clone := map[string]any{}
			deepMergeMap(clone, svMap)
			dst[k] = clone
			continue
		}
		dst[k] = sv
	}
}

type CreateGroupInput struct {
	Name         string          `json:"name"`
	Description  string          `json:"description"`
	ParentID     *string         `json:"parentId"`
	Kind         string          `json:"kind"`
	SyncContacts *bool           `json:"syncContacts"`
	Policy       json.RawMessage `json:"policy"`
}

type UpdateGroupInput struct {
	Name         *string `json:"name"`
	Description  *string `json:"description"`
	ParentID     *string `json:"parentId"`
	ClearParent  bool    `json:"clearParent"`
	Kind         *string `json:"kind"`
	SyncContacts *bool   `json:"syncContacts"`
}

type UpdatePolicyInput struct {
	Policy            json.RawMessage `json:"policy"`
	MarkLastKnownGood bool            `json:"markLastKnownGood"`
}

type UpdatePolicyResult struct {
	GroupID       string   `json:"groupId"`
	PolicyVersion int      `json:"policyVersion"`
	PolicyHash    string   `json:"policyHash"`
	Warnings      []string `json:"warnings"`
}

type RollbackPolicyInput struct {
	Version int `json:"version"`
}