package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
)

var ErrConflict = errors.New("el recurso ya existe")

type CorporateLink struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	URL  string `json:"url"`
}

type InheritedCorporateLink struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	URL             string `json:"url"`
	SourceGroupID   string `json:"sourceGroupId"`
	SourceGroupName string `json:"sourceGroupName"`
}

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
	Policy            json.RawMessage          `json:"policy"`
	InheritedPolicy   json.RawMessage          `json:"inheritedPolicy,omitempty"`
	EffectivePolicy   json.RawMessage          `json:"effectivePolicy,omitempty"`
	Ancestors         []GroupAncestor          `json:"ancestors,omitempty"`
	InheritedLinks    []InheritedCorporateLink `json:"inheritedLinks,omitempty"`
	MaintenanceWindow json.RawMessage          `json:"maintenanceWindow"`
	Versions          []PolicyVersion          `json:"versions"`
}

// MergePolicyChain fusiona políticas desde la raíz hasta el nodo hijo (Carpeta -> Subcarpeta -> Perfil).
// Los objetos anidados (p. ej. launcher.texts) se combinan recursivamente; los enlaces corporativos
// (corporateLinks.items / bookmarks legado) se heredan y acumulan sin duplicar URL.
func MergePolicyChain(chain []json.RawMessage) (json.RawMessage, string, error) {
	merged := map[string]any{}
	mergedLinks := make([]CorporateLink, 0)
	seenLinkURL := map[string]int{}
	hasCorporateLinks := false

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
		if _, ok := obj["corporateLinks"]; ok {
			hasCorporateLinks = true
			for _, link := range ExtractCorporateLinksFromMap(obj) {
				key := strings.ToLower(link.URL)
				if idx, exists := seenLinkURL[key]; exists {
					mergedLinks[idx] = link
				} else {
					seenLinkURL[key] = len(mergedLinks)
					mergedLinks = append(mergedLinks, link)
				}
			}
		}
		deepMergeMap(merged, obj)
	}

	if hasCorporateLinks {
		corpSection, ok := merged["corporateLinks"].(map[string]any)
		if !ok || corpSection == nil {
			corpSection = map[string]any{}
		}
		items := make([]map[string]any, 0, len(mergedLinks))
		for _, l := range mergedLinks {
			items = append(items, map[string]any{
				"id":   l.ID,
				"name": l.Name,
				"url":  l.URL,
			})
		}
		corpSection["items"] = items
		delete(corpSection, "bookmarks")
		merged["corporateLinks"] = corpSection
	}

	canonical, err := json.Marshal(merged)
	if err != nil {
		return nil, "", err
	}
	sum := sha256.Sum256(canonical)
	return canonical, hex.EncodeToString(sum[:]), nil
}

// ExtractCorporateLinks lee los enlaces corporativos desde un JSON de política (items o bookmarks legado).
func ExtractCorporateLinks(raw json.RawMessage) []CorporateLink {
	if len(raw) == 0 {
		return nil
	}
	var obj map[string]any
	if json.Unmarshal(raw, &obj) != nil || obj == nil {
		return nil
	}
	return ExtractCorporateLinksFromMap(obj)
}

// ExtractCorporateLinksFromMap extrae y deduplica enlaces desde corporateLinks.items (y bookmarks legado).
func ExtractCorporateLinksFromMap(obj map[string]any) []CorporateLink {
	section, ok := obj["corporateLinks"].(map[string]any)
	if !ok || section == nil {
		return nil
	}
	out := make([]CorporateLink, 0)
	seen := map[string]struct{}{}
	for _, key := range []string{"items", "bookmarks"} {
		arr, ok := section[key].([]any)
		if !ok {
			continue
		}
		for _, entry := range arr {
			m, ok := entry.(map[string]any)
			if !ok {
				continue
			}
			name, _ := m["name"].(string)
			rawURL, _ := m["url"].(string)
			id, _ := m["id"].(string)
			name = strings.TrimSpace(name)
			rawURL = strings.TrimSpace(rawURL)
			if name == "" || rawURL == "" {
				continue
			}
			lowerURL := strings.ToLower(rawURL)
			if _, exists := seen[lowerURL]; exists {
				continue
			}
			seen[lowerURL] = struct{}{}
			if strings.TrimSpace(id) == "" {
				id = stableLinkID(rawURL)
			}
			out = append(out, CorporateLink{
				ID:   strings.TrimSpace(id),
				Name: name,
				URL:  rawURL,
			})
		}
	}
	return out
}

// NormalizeAndValidateCorporateLinks sanea espacios, valida URLs http/https y unifica en corporateLinks.items.
func NormalizeAndValidateCorporateLinks(obj map[string]any) error {
	rawSection, exists := obj["corporateLinks"]
	if !exists || rawSection == nil {
		return nil
	}
	section, ok := rawSection.(map[string]any)
	if !ok {
		return fmt.Errorf("corporateLinks debe ser un objeto JSON")
	}

	normalized := make([]map[string]any, 0)
	seen := map[string]struct{}{}

	for _, key := range []string{"items", "bookmarks"} {
		rawArr, present := section[key]
		if !present || rawArr == nil {
			continue
		}
		arr, ok := rawArr.([]any)
		if !ok {
			return fmt.Errorf("corporateLinks.%s debe ser una lista", key)
		}
		for _, entry := range arr {
			m, ok := entry.(map[string]any)
			if !ok {
				return fmt.Errorf("cada enlace corporativo debe ser un objeto")
			}
			name, _ := m["name"].(string)
			rawURL, _ := m["url"].(string)
			id, _ := m["id"].(string)
			name = strings.TrimSpace(name)
			rawURL = strings.TrimSpace(rawURL)
			if name == "" {
				return fmt.Errorf("todos los enlaces corporativos requieren un título")
			}
			parsed, err := url.Parse(rawURL)
			if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
				return fmt.Errorf("URL inválida para el enlace %q: debe iniciar con http:// o https://", name)
			}
			lowerURL := strings.ToLower(rawURL)
			if _, dup := seen[lowerURL]; dup {
				continue
			}
			seen[lowerURL] = struct{}{}
			if strings.TrimSpace(id) == "" {
				id = stableLinkID(rawURL)
			}
			normalized = append(normalized, map[string]any{
				"id":   strings.TrimSpace(id),
				"name": name,
				"url":  rawURL,
			})
		}
	}

	section["items"] = normalized
	delete(section, "bookmarks")
	obj["corporateLinks"] = section
	return nil
}

func stableLinkID(rawURL string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(rawURL))))
	return "corp_" + hex.EncodeToString(sum[:4])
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