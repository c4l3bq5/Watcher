package domain

import (
	"encoding/json"
	"errors"
	"time"
)

var (
	ErrUnauthorized   = errors.New("no autorizado")
	ErrInvalidToken   = errors.New("token inválido")
	ErrTokenExpired   = errors.New("token expirado o revocado")
	ErrTokenExhausted = errors.New("token sin usos disponibles")
	ErrNotFound       = errors.New("recurso no encontrado")
)

type DeviceIdentity struct {
	DeviceID string
	GroupID  string
	Mode     string
}

type DeviceApp struct {
	Package      string  `json:"package"`
	VersionCode  int64   `json:"versionCode"`
	VersionName  *string `json:"versionName,omitempty"`
	AppLabel     *string `json:"appLabel,omitempty"`
	IsSystem     *bool   `json:"isSystem,omitempty"`
	IsLaunchable *bool   `json:"isLaunchable,omitempty"`
	IsHidden     *bool   `json:"isHidden,omitempty"`
}

type Command struct {
	ID      string          `json:"id"`
	Type    string          `json:"type"`
	Payload json.RawMessage `json:"payload"`
}

type CommandResult struct {
	CommandID string          `json:"commandId"`
	Status    string          `json:"status"` // ok | failed
	Result    json.RawMessage `json:"result,omitempty"`
}

type PolicyRuleOutcome struct {
	RuleKey      string    `json:"ruleKey"`
	Status       string    `json:"status"` // ok | failed | skipped
	ErrorClass   string    `json:"errorClass,omitempty"`
	ErrorMessage string    `json:"errorMessage,omitempty"`
	PolicyHash   string    `json:"policyHash,omitempty"`
	UpdatedAt    time.Time `json:"updatedAt,omitempty"`
}

type EnrollInput struct {
	EnrollmentToken    string   `json:"enrollmentToken"`
	HardwareID         string   `json:"hardwareId"`
	DisplayName        string   `json:"displayName"`
	Manufacturer       string   `json:"manufacturer"`
	Model              string   `json:"model"`
	SDK                int      `json:"sdk"`
	ABIs               []string `json:"abis"`
	WatcherVersion     string   `json:"watcherVersion"`
	WatcherVersionCode int64    `json:"watcherVersionCode"`
	IsDeviceOwner      bool     `json:"isDeviceOwner"`
	RemoteIP           string   `json:"-"`
}

type EnrollResult struct {
	DeviceID    string          `json:"deviceId"`
	DeviceToken string          `json:"deviceToken"`
	GroupID     string          `json:"groupId"`
	PolicyHash  string          `json:"policyHash"`
	Policy      json.RawMessage `json:"policy"`
	ServerTime  time.Time       `json:"serverTime"`
}

type CheckinInput struct {
	BatteryLevel       *int16              `json:"batteryLevel"`
	WatcherVersion     string              `json:"watcherVersion"`
	WatcherVersionCode int64               `json:"watcherVersionCode"`
	IsDeviceOwner      *bool               `json:"isDeviceOwner"`
	SDK                *int                `json:"sdk"`
	ABIs               []string            `json:"abis"`
	AppliedPolicyHash  string              `json:"appliedPolicyHash"`
	AppsHash           string              `json:"appsHash"`
	Apps               []DeviceApp         `json:"apps"` // nil = sin cambios; [] = lista explícita
	ContactsHash       string              `json:"contactsHash"`
	DeviceTimeUnix     *int64              `json:"deviceTimeUnix"`
	CommandResults     []CommandResult     `json:"commandResults"`
	PolicyOutcomes     []PolicyRuleOutcome `json:"policyOutcomes"`
}

type CheckinResult struct {
	ServerTime            time.Time       `json:"serverTime"`
	Mode                  string          `json:"mode"`
	DisplayName           string          `json:"displayName,omitempty"`
	GroupName             string          `json:"groupName,omitempty"`
	AssignedUser          string          `json:"assignedUser,omitempty"`
	AssignedEmail         string          `json:"assignedEmail,omitempty"`
	PolicyHash            string          `json:"policyHash"`
	Policy                json.RawMessage `json:"policy,omitempty"` // solo se envía si cambió el hash
	ContactsSyncEnabled   bool            `json:"contactsSyncEnabled"`
	ContactsSyncAvailable bool            `json:"contactsSyncAvailable"`
	LatestContactsSyncID  int64           `json:"latestContactsSyncId"`
	Commands              []Command       `json:"commands"`
}