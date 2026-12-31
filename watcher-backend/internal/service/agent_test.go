package service

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/tercia/watcher-backend/internal/domain"
	"github.com/tercia/watcher-backend/internal/store"
)

type fakeReconcileStore struct {
	row            store.DeviceAgentReconcileRow
	failedReasons  map[string]string
	enqueued       []json.RawMessage
	updatedStatus  string
	updatedTarget  int64
	updatedAttempt int
	updatedNextAt  *time.Time
	updatedErr     string
}

func (f *fakeReconcileStore) GetDeviceAgentReconcileState(_ context.Context, _ string) (store.DeviceAgentReconcileRow, error) {
	return f.row, nil
}

func (f *fakeReconcileStore) UpdateDeviceAgentReconcileState(_ context.Context, _ string, status string, targetCode int64, attempts int, nextAttemptAt *time.Time, lastError string) error {
	f.updatedStatus = status
	f.updatedTarget = targetCode
	f.updatedAttempt = attempts
	f.updatedNextAt = nextAttemptAt
	f.updatedErr = lastError
	f.row.UpdateStatus = status
	f.row.TrackedTargetCode = targetCode
	f.row.Attempts = attempts
	f.row.NextAttemptAt = nextAttemptAt
	f.row.LastError = lastError
	return nil
}

func (f *fakeReconcileStore) EnqueueAutoAgentUpdate(_ context.Context, _ string, payload json.RawMessage, _ time.Duration) error {
	f.enqueued = append(f.enqueued, payload)
	f.row.HasActiveUpdateCmd = true
	return nil
}

func (f *fakeReconcileStore) FindFailedUpdateWatcherReason(_ context.Context, _ string, commandIDs []string) (string, error) {
	for _, id := range commandIDs {
		if r, ok := f.failedReasons[id]; ok {
			return r, nil
		}
	}
	return "", nil
}

func TestReconcileAgentUpdate_EnqueuesAndDoesNotDuplicate(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	st := &fakeReconcileStore{
		row: store.DeviceAgentReconcileRow{
			DeviceID:           "dev-1",
			ReleaseChannel:     "pilot",
			GroupTargetCode:    25,
			GroupTargetName:    "1.4.1",
			GroupTargetSHA256:  "abc123",
			CurrentVersionCode: 20,
			UpdateStatus:       "idle",
		},
	}

	// Primer check-in: debe encolar
	enqueued, err := ReconcileAgentUpdate(context.Background(), st, "dev-1", nil, now)
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if !enqueued || len(st.enqueued) != 1 {
		t.Fatalf("debió encolar 1 orden; enqueued=%v count=%d", enqueued, len(st.enqueued))
	}
	if st.updatedAttempt != 1 || st.updatedStatus != "pending" {
		t.Errorf("estado inesperado: status=%s attempts=%d", st.updatedStatus, st.updatedAttempt)
	}

	// Segundo check-in con orden aún activa: NO debe duplicar
	enqueued2, err := ReconcileAgentUpdate(context.Background(), st, "dev-1", nil, now.Add(time.Minute))
	if err != nil {
		t.Fatalf("err2 = %v", err)
	}
	if enqueued2 || len(st.enqueued) != 1 {
		t.Fatalf("no debió duplicar orden activa; count=%d", len(st.enqueued))
	}
}

func TestReconcileAgentUpdate_RespectsChannelTargetZero(t *testing.T) {
	now := time.Now().UTC()
	st := &fakeReconcileStore{
		row: store.DeviceAgentReconcileRow{
			DeviceID:           "dev-stable",
			ReleaseChannel:     "stable",
			GroupTargetCode:    0, // aún no promovido al canal estable
			CurrentVersionCode: 20,
		},
	}

	enqueued, err := ReconcileAgentUpdate(context.Background(), st, "dev-stable", nil, now)
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if enqueued || len(st.enqueued) != 0 {
		t.Fatalf("grupo estable sin versión objetivo no debe encolar")
	}
}

func TestReconcileAgentUpdate_RespectsMax3RetriesAndBackoff(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	st := &fakeReconcileStore{
		row: store.DeviceAgentReconcileRow{
			DeviceID:           "dev-1",
			ReleaseChannel:     "pilot",
			GroupTargetCode:    25,
			GroupTargetName:    "1.4.1",
			GroupTargetSHA256:  "abc123",
			CurrentVersionCode: 20,
			TrackedTargetCode:  25,
			UpdateStatus:       "pending",
			Attempts:           1,
			HasActiveUpdateCmd: false,
		},
		failedReasons: map[string]string{
			"cmd-1": "sha256_mismatch",
		},
	}

	// Intento 1 falla -> programa backoff (5 min), no reencola de inmediato
	enq, err := ReconcileAgentUpdate(context.Background(), st, "dev-1", []domain.CommandResult{
		{CommandID: "cmd-1", Status: "failed"},
	}, now)
	if err != nil || enq {
		t.Fatalf("no debe reencolar inmediatamente tras fallo (enq=%v, err=%v)", enq, err)
	}
	if st.updatedNextAt == nil || !st.updatedNextAt.After(now) {
		t.Fatalf("debió programar backoff, got %v", st.updatedNextAt)
	}

	// Antes del backoff: no encola
	enqBefore, _ := ReconcileAgentUpdate(context.Background(), st, "dev-1", nil, now.Add(2*time.Minute))
	if enqBefore {
		t.Fatalf("no debe encolar antes de vencer el backoff")
	}

	// Después del backoff: encola intento 2
	enqAfter, _ := ReconcileAgentUpdate(context.Background(), st, "dev-1", nil, now.Add(6*time.Minute))
	if !enqAfter || st.updatedAttempt != 2 {
		t.Fatalf("debió encolar intento 2 (enq=%v attempts=%d)", enqAfter, st.updatedAttempt)
	}

	// Simula alcanzar límite de 3 intentos y fallar en intento 3 -> marca failed y no insiste
	st.row.HasActiveUpdateCmd = false
	st.row.Attempts = 3
	enqFail, _ := ReconcileAgentUpdate(context.Background(), st, "dev-1", []domain.CommandResult{
		{CommandID: "cmd-1", Status: "failed"},
	}, now.Add(30*time.Minute))
	if enqFail || st.updatedStatus != "failed" {
		t.Fatalf("debió marcar failed tras 3 intentos (status=%s enq=%v)", st.updatedStatus, enqFail)
	}

	// Check-in posterior con status=failed -> no insiste en bucle
	enqLoop, _ := ReconcileAgentUpdate(context.Background(), st, "dev-1", nil, now.Add(2*time.Hour))
	if enqLoop {
		t.Fatalf("no debe reintentar en bucle cuando status=failed")
	}
}

func TestReconcileAgentUpdate_MarksUpToDate(t *testing.T) {
	st := &fakeReconcileStore{
		row: store.DeviceAgentReconcileRow{
			DeviceID:           "dev-1",
			GroupTargetCode:    25,
			CurrentVersionCode: 25,
			TrackedTargetCode:  25,
			UpdateStatus:       "pending",
			Attempts:           1,
		},
	}

	enq, err := ReconcileAgentUpdate(context.Background(), st, "dev-1", nil, time.Now().UTC())
	if err != nil || enq {
		t.Fatalf("no debe encolar si ya alcanzó target (enq=%v, err=%v)", enq, err)
	}
	if st.updatedStatus != "up_to_date" || st.updatedAttempt != 0 {
		t.Errorf("debió marcar up_to_date y limpiar intentos: status=%s attempts=%d", st.updatedStatus, st.updatedAttempt)
	}
}

func TestReconcileAgentUpdate_ExcludesUnenrolledAndUnenrolling(t *testing.T) {
	now := time.Now().UTC()
	for _, status := range []string{"unenrolled", "unenrolling"} {
		st := &fakeReconcileStore{
			row: store.DeviceAgentReconcileRow{
				DeviceID:           "dev-" + status,
				EnrollmentStatus:   status,
				ReleaseChannel:     "pilot",
				GroupTargetCode:    30,
				GroupTargetName:    "1.5.0",
				GroupTargetSHA256:  "deadbeef",
				CurrentVersionCode: 20,
				UpdateStatus:       "idle",
			},
		}
		enq, err := ReconcileAgentUpdate(context.Background(), st, st.row.DeviceID, nil, now)
		if err != nil {
			t.Fatalf("status=%s err=%v", status, err)
		}
		if enq || len(st.enqueued) != 0 {
			t.Errorf("equipo %s no debe recibir update_watcher automático", status)
		}
	}
}

func TestDeviceApp_PreservesLaunchableAndHiddenFields(t *testing.T) {
	launchable := true
	hidden := false
	orig := domain.DeviceApp{
		Package:      "com.microsoft.teams",
		VersionCode:  12345,
		IsLaunchable: &launchable,
		IsHidden:     &hidden,
	}
	raw, err := json.Marshal(orig)
	if err != nil {
		t.Fatalf("marshal error: %v", err)
	}
	var decoded domain.DeviceApp
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal error: %v", err)
	}
	if decoded.IsLaunchable == nil || !*decoded.IsLaunchable {
		t.Errorf("se esperaba isLaunchable=true, got %v", decoded.IsLaunchable)
	}
	if decoded.IsHidden == nil || *decoded.IsHidden {
		t.Errorf("se esperaba isHidden=false, got %v", decoded.IsHidden)
	}
}
