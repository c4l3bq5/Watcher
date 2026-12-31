package domain

import (
	"encoding/json"
	"errors"
	"time"
)

var ErrBadInput = errors.New("datos de entrada inválidos")

type GroupSummary struct {
	ID                     string    `json:"id"`
	ParentID               *string   `json:"parentId,omitempty"`
	Kind                   string    `json:"kind"`
	Name                   string    `json:"name"`
	Description            *string   `json:"description,omitempty"`
	ReleaseChannel         string    `json:"releaseChannel,omitempty"`
	TargetAgentVersionCode int64     `json:"targetAgentVersionCode,omitempty"`
	TargetAgentVersionName string    `json:"targetAgentVersionName,omitempty"`
	PolicyHash             string    `json:"policyHash"`
	PolicyVersion          int       `json:"policyVersion"`
	SyncContacts           bool      `json:"syncContacts"`
	DeviceCount            int       `json:"deviceCount"`
	UpdatedAt              time.Time `json:"updatedAt"`
}

type GroupReleaseStatus struct {
	GroupID           string `json:"groupId"`
	GroupName         string `json:"groupName"`
	ReleaseChannel    string `json:"releaseChannel"`
	TargetVersionCode int64  `json:"targetVersionCode"`
	TargetVersionName string `json:"targetVersionName"`
	TotalDevices      int    `json:"totalDevices"`
	UpToDateCount     int    `json:"upToDateCount"`
	PendingCount      int    `json:"pendingCount"`
	FailedCount       int    `json:"failedCount"`
	OutdatedCount     int    `json:"outdatedCount"`
}

type DeviceSummary struct {
	ID                   string     `json:"id"`
	GroupID              string     `json:"groupId"`
	GroupName            string     `json:"groupName"`
	DisplayName          *string    `json:"displayName,omitempty"`
	AssignedUser         *string    `json:"assignedUser,omitempty"`
	AssignedEmail        *string    `json:"assignedEmail,omitempty"`
	HardwareID           *string    `json:"hardwareId,omitempty"`
	Manufacturer         *string    `json:"manufacturer,omitempty"`
	Model                *string    `json:"model,omitempty"`
	SDK                  *int       `json:"sdk,omitempty"`
	ABIs                  []string   `json:"abis"`
	WatcherVersion        *string    `json:"watcherVersion,omitempty"`
	WatcherVersionCode    int64      `json:"watcherVersionCode"`
	AgentUpdateStatus     string     `json:"agentUpdateStatus,omitempty"`
	AgentUpdateTargetCode int64      `json:"agentUpdateTargetCode,omitempty"`
	AgentUpdateAttempts   int        `json:"agentUpdateAttempts,omitempty"`
	AgentUpdateLastError  *string    `json:"agentUpdateLastError,omitempty"`
	IsDeviceOwner         bool       `json:"isDeviceOwner"`
	EnrollmentStatus      string     `json:"enrollmentStatus"`
	UnenrolledAt          *time.Time `json:"unenrolledAt,omitempty"`
	Mode                  string     `json:"mode"`
	BatteryLevel         *int16     `json:"batteryLevel,omitempty"`
	AppliedPolicyHash    string     `json:"appliedPolicyHash"`
	PolicyInSync         bool       `json:"policyInSync"`
	OnlineNow            bool       `json:"onlineNow"`
	StreamConnectedAt    *time.Time `json:"streamConnectedAt,omitempty"`
	LastDisconnectAt     *time.Time `json:"lastDisconnectAt,omitempty"`
	LastDisconnectReason *string    `json:"lastDisconnectReason,omitempty"`
	EnrolledAt           time.Time  `json:"enrolledAt"`
	LastSeenAt           *time.Time `json:"lastSeenAt,omitempty"`
}

type DeviceCommand struct {
	ID          string          `json:"id"`
	DeviceID    string          `json:"deviceId"`
	Type        string          `json:"type"`
	Payload     json.RawMessage `json:"payload"`
	AppName     *string         `json:"appName,omitempty"`
	PackageName *string         `json:"packageName,omitempty"`
	Status      string          `json:"status"`
	Attempts    int             `json:"attempts"`
	ExpiresAt   *time.Time      `json:"expiresAt,omitempty"`
	CreatedAt   time.Time       `json:"createdAt"`
	DeliveredAt *time.Time      `json:"deliveredAt,omitempty"`
	FinishedAt  *time.Time      `json:"finishedAt,omitempty"`
	Result      json.RawMessage `json:"result,omitempty"`
}

type UnenrollDeviceInput struct {
	Force bool `json:"force"`
}

type UnenrollDeviceResult struct {
	DeviceID         string     `json:"deviceId"`
	EnrollmentStatus string     `json:"enrollmentStatus"`
	UnenrolledAt     *time.Time `json:"unenrolledAt,omitempty"`
	CommandID        string     `json:"commandId,omitempty"`
	AlreadyPending   bool       `json:"alreadyPending,omitempty"`
	Mode             string     `json:"mode"` // remote | force
}

type UpdateDeviceInput struct {
	DisplayName   *string `json:"displayName"`
	GroupID       *string `json:"groupId"`
	AssignedUser  *string `json:"assignedUser"`
	AssignedEmail *string `json:"assignedEmail"`
}

type EnqueueCommandInput struct {
	Type       string          `json:"type"`
	Payload    json.RawMessage `json:"payload"`
	TTLSeconds int             `json:"ttlSeconds"`
}

type AgentUpdateDispatchResult struct {
	DeviceID    string `json:"deviceId"`
	CommandID   string `json:"commandId,omitempty"`
	AlreadySent bool   `json:"alreadySent,omitempty"`
	VersionCode int64  `json:"versionCode"`
	VersionName string `json:"versionName"`
}

type GroupAgentUpdateResult struct {
	GroupID      string `json:"groupId"`
	TotalDevices int    `json:"totalDevices"`
	Queued       int    `json:"queued"`
	Skipped      int    `json:"skipped"`
	VersionCode  int64  `json:"versionCode"`
	VersionName  string `json:"versionName"`
}

type EnrollmentTokenSummary struct {
	TokenHash  string     `json:"tokenHash"`
	GroupID    string     `json:"groupId"`
	GroupName  string     `json:"groupName"`
	Label      *string    `json:"label,omitempty"`
	MaxUses    int        `json:"maxUses"`
	UsesCount  int        `json:"usesCount"`
	ExpiresAt  time.Time  `json:"expiresAt"`
	RevokedAt  *time.Time `json:"revokedAt,omitempty"`
	CreatedAt  time.Time  `json:"createdAt"`
	LastUsedAt *time.Time `json:"lastUsedAt,omitempty"`
}

type CreateEnrollmentTokenInput struct {
	GroupID  string `json:"groupId"`
	Label    string `json:"label"`
	MaxUses  int    `json:"maxUses"`
	TTLHours int    `json:"ttlHours"`
}

type CreateEnrollmentTokenResult struct {
	Token     string    `json:"token"`
	TokenHash string    `json:"tokenHash"`
	GroupID   string    `json:"groupId"`
	MaxUses   int       `json:"maxUses"`
	ExpiresAt time.Time `json:"expiresAt"`
}

type DeviceLocation struct {
	Lat        float64   `json:"lat"`
	Lon        float64   `json:"lon"`
	Accuracy   *float64  `json:"accuracy,omitempty"`
	Battery    *int16    `json:"battery,omitempty"`
	RecordedAt time.Time `json:"recordedAt"`
	ReceivedAt time.Time `json:"receivedAt,omitempty"`
}

type DeviceDiagnostic struct {
	ID        string          `json:"id"`
	DeviceID  string          `json:"deviceId"`
	Payload   json.RawMessage `json:"payload"`
	SizeBytes int             `json:"sizeBytes"`
	CreatedAt time.Time       `json:"createdAt"`
}

type DeviceDetail struct {
	DeviceSummary
	Apps           []DeviceApp         `json:"apps"`
	RecentCommands []DeviceCommand     `json:"recentCommands"`
	LatestLocation *DeviceLocation     `json:"latestLocation,omitempty"`
	PolicyOutcomes []PolicyRuleOutcome `json:"policyOutcomes"`
}