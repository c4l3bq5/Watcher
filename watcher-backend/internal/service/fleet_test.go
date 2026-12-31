package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/tercia/watcher-backend/internal/domain"
)

type fakeUnenrollStore struct {
	markedUnenrolling int
	activeCmdID       string
	createdCmds       []string
	finalizedReason   string
	finalizedAt       time.Time
	auditActions      []string
}

func (f *fakeUnenrollStore) MarkDeviceUnenrolling(_ context.Context, _ string) error {
	f.markedUnenrolling++
	return nil
}

func (f *fakeUnenrollStore) FindActiveUnenrollCommand(_ context.Context, _ string) (string, bool, error) {
	if f.activeCmdID != "" {
		return f.activeCmdID, true, nil
	}
	return "", false, nil
}

func (f *fakeUnenrollStore) CreateCommand(_ context.Context, deviceID, _ string, cmdType string, _ json.RawMessage, _ time.Time) (domain.DeviceCommand, error) {
	id := "cmd-unenroll-1"
	f.activeCmdID = id
	f.createdCmds = append(f.createdCmds, cmdType)
	return domain.DeviceCommand{ID: id, DeviceID: deviceID, Type: cmdType, Status: "pending"}, nil
}

func (f *fakeUnenrollStore) FinalizeDeviceUnenroll(_ context.Context, _ string, reason string) (time.Time, error) {
	f.finalizedReason = reason
	f.finalizedAt = time.Date(2026, 12, 31, 13, 0, 0, 0, time.UTC)
	return f.finalizedAt, nil
}

func (f *fakeUnenrollStore) InsertAdminAudit(_ context.Context, _ domain.AdminUser, action, _, _ string, _ any) error {
	f.auditActions = append(f.auditActions, action)
	return nil
}

type fakeUnenrollNotifier struct {
	woken        []string
	disconnected []string
}

func (n *fakeUnenrollNotifier) WakeDevice(deviceID, _ string) bool {
	n.woken = append(n.woken, deviceID)
	return true
}

func (n *fakeUnenrollNotifier) Disconnect(deviceID, _ string) {
	n.disconnected = append(n.disconnected, deviceID)
}

func TestExecuteUnenroll_RemoteAndIdempotent(t *testing.T) {
	st := &fakeUnenrollStore{}
	nt := &fakeUnenrollNotifier{}
	user := domain.AdminUser{ID: "admin-1", Username: "admin"}
	dev := domain.DeviceSummary{ID: "dev-1", GroupID: "grp-1", EnrollmentStatus: "enrolled"}

	// Primera solicitud remota: marca unenrolling, encola orden y despierta SSE
	res, err := ExecuteUnenroll(context.Background(), st, nt, user, dev, false, "127.0.0.1")
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if res.EnrollmentStatus != "unenrolling" || res.Mode != "remote" || res.AlreadyPending {
		t.Fatalf("unexpected result: %+v", res)
	}
	if len(st.createdCmds) != 1 || st.createdCmds[0] != "unenroll" {
		t.Fatalf("debió crear 1 orden unenroll, got %v", st.createdCmds)
	}
	if len(nt.woken) != 1 || nt.woken[0] != "dev-1" {
		t.Fatalf("debió despertar SSE para dev-1, got %v", nt.woken)
	}
	if len(st.auditActions) != 1 || st.auditActions[0] != "unenroll_device" {
		t.Fatalf("auditoría inesperada: %v", st.auditActions)
	}

	// Segunda solicitud remota: NO duplica la orden pendiente
	dev.EnrollmentStatus = "unenrolling"
	res2, err := ExecuteUnenroll(context.Background(), st, nt, user, dev, false, "127.0.0.1")
	if err != nil {
		t.Fatalf("unexpected err2: %v", err)
	}
	if !res2.AlreadyPending || res2.CommandID != res.CommandID {
		t.Fatalf("debió ser idempotente, got %+v", res2)
	}
	if len(st.createdCmds) != 1 {
		t.Fatalf("no debió duplicar la orden unenroll, got %d", len(st.createdCmds))
	}
}

func TestExecuteUnenroll_Force(t *testing.T) {
	st := &fakeUnenrollStore{}
	nt := &fakeUnenrollNotifier{}
	user := domain.AdminUser{ID: "admin-1", Username: "admin"}
	dev := domain.DeviceSummary{ID: "dev-2", GroupID: "grp-1", EnrollmentStatus: "enrolled"}

	res, err := ExecuteUnenroll(context.Background(), st, nt, user, dev, true, "127.0.0.1")
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if res.EnrollmentStatus != "unenrolled" || res.Mode != "force" || res.UnenrolledAt == nil {
		t.Fatalf("resultado inesperado en force: %+v", res)
	}
	if st.finalizedReason != "device_unenrolled_force" {
		t.Errorf("razón inesperada: %s", st.finalizedReason)
	}
	if len(st.createdCmds) != 0 {
		t.Errorf("force no debe encolar orden remota, got %v", st.createdCmds)
	}
	if len(nt.disconnected) != 1 || nt.disconnected[0] != "dev-2" {
		t.Errorf("debió desconectar SSE, got %v", nt.disconnected)
	}
	if len(st.auditActions) != 1 || st.auditActions[0] != "unenroll_device_force" {
		t.Errorf("auditoría force inesperada: %v", st.auditActions)
	}
}

func TestExecuteUnenroll_AlreadyUnenrolledIsNoOp(t *testing.T) {
	st := &fakeUnenrollStore{}
	nt := &fakeUnenrollNotifier{}
	ts := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	dev := domain.DeviceSummary{ID: "dev-3", GroupID: "grp-1", EnrollmentStatus: "unenrolled", UnenrolledAt: &ts}

	res, err := ExecuteUnenroll(context.Background(), st, nt, domain.AdminUser{ID: "admin-1"}, dev, false, "127.0.0.1")
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if res.EnrollmentStatus != "unenrolled" || len(st.createdCmds) != 0 || st.finalizedReason != "" {
		t.Fatalf("debió ser no-op: res=%+v store=%+v", res, st)
	}
}

func TestEnrichCommandList_ResolvesAppNameAndSanitizesPayload(t *testing.T) {
	cmds := []domain.DeviceCommand{
		{
			ID:      "c1",
			Type:    "install_app",
			Payload: json.RawMessage(`{"packageName":"com.microsoft.teams","url":"https://r2.example.com/apps/teams.apk?X-Amz-Signature=secret123","token":"top-secret"}`),
		},
		{
			ID:      "c2",
			Type:    "uninstall_app",
			Payload: json.RawMessage(`{"packageName":"com.example.custom","title":"Mi App Interna"}`),
		},
		{
			ID:      "c3",
			Type:    "update_watcher",
			Payload: json.RawMessage(`{"versionName":"1.5.0","versionCode":30,"sha256":"abc","password":"nope"}`),
		},
	}

	EnrichCommandList(cmds, map[string]string{
		"com.microsoft.teams": "Microsoft Teams",
	})

	if cmds[0].AppName == nil || *cmds[0].AppName != "Microsoft Teams" {
		t.Errorf("esperaba Microsoft Teams en c1, got %v", cmds[0].AppName)
	}
	if cmds[0].PackageName == nil || *cmds[0].PackageName != "com.microsoft.teams" {
		t.Errorf("esperaba packageName en c1, got %v", cmds[0].PackageName)
	}
	raw0 := string(cmds[0].Payload)
	if strings.Contains(raw0, "secret123") || strings.Contains(raw0, "top-secret") || strings.Contains(raw0, "X-Amz-Signature") {
		t.Errorf("payload no saneado en c1: %s", raw0)
	}
	if !strings.Contains(raw0, "https://r2.example.com/apps/teams.apk") {
		t.Errorf("perdió URL base en c1: %s", raw0)
	}

	if cmds[1].AppName == nil || *cmds[1].AppName != "Mi App Interna" {
		t.Errorf("esperaba preservar title en c2, got %v", cmds[1].AppName)
	}

	raw2 := string(cmds[2].Payload)
	if strings.Contains(raw2, "password") || !strings.Contains(raw2, `"versionName":"1.5.0"`) {
		t.Errorf("payload inesperado en c3: %s", raw2)
	}
}
