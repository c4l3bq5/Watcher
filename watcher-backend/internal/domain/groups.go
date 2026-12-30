package domain

import (
	"encoding/json"
	"errors"
	"time"
)

var ErrConflict = errors.New("el recurso ya existe")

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
	MaintenanceWindow json.RawMessage `json:"maintenanceWindow"`
	Versions          []PolicyVersion `json:"versions"`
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