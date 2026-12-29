package integrations

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/tercia/watcher-backend/internal/domain"
)

type fakeContactStore struct {
	created     int
	updated     int
	deactivated int
	deviceIDs   []string
	enqueued    int
	lastKind    string
}

func (f *fakeContactStore) SyncCorporateContacts(_ context.Context, _ bool, _ []domain.ADSyncContactInput) (int, int, int, error) {
	return f.created, f.updated, f.deactivated, nil
}

func (f *fakeContactStore) ListAllDeviceIDs(_ context.Context) ([]string, error) {
	return f.deviceIDs, nil
}

func (f *fakeContactStore) EnqueueCommandBatch(_ context.Context, kind, _ string, ids []string, _ json.RawMessage, _ time.Duration) (int, error) {
	f.lastKind = kind
	f.enqueued = len(ids)
	return len(ids), nil
}

func TestADSyncHandlerAuthAndEnqueue(t *testing.T) {
	body := `{"fullSync":true,"contacts":[{"externalId":"u1","fullName":"Ana Perez","phone":"+59170000001"}]}`

	// Empty token => 503
	hEmpty := NewADSyncHandler("", &fakeContactStore{}, nil, nil)
	req503 := httptest.NewRequest(http.MethodPost, "/api/v1/integrations/ad/sync", bytes.NewBufferString(body))
	rec503 := httptest.NewRecorder()
	hEmpty.handleSync(rec503, req503)
	if rec503.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d", rec503.Code)
	}

	// Wrong token => 401
	st := &fakeContactStore{created: 1, deviceIDs: []string{"dev-1", "dev-2"}}
	h := NewADSyncHandler("secret-ad-token", st, nil, nil)
	req401 := httptest.NewRequest(http.MethodPost, "/api/v1/integrations/ad/sync", bytes.NewBufferString(body))
	req401.Header.Set("Authorization", "Bearer wrong")
	rec401 := httptest.NewRecorder()
	h.handleSync(rec401, req401)
	if rec401.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec401.Code)
	}

	// Valid token with changes => 200 and enqueues sync_contacts
	reqOK := httptest.NewRequest(http.MethodPost, "/api/v1/integrations/ad/sync", bytes.NewBufferString(body))
	reqOK.Header.Set("Authorization", "Bearer secret-ad-token")
	recOK := httptest.NewRecorder()
	h.handleSync(recOK, reqOK)
	if recOK.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", recOK.Code, recOK.Body.String())
	}
	var res domain.ADSyncResult
	if err := json.NewDecoder(recOK.Body).Decode(&res); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if res.Created != 1 || res.EnqueuedDevices != 2 || st.lastKind != "sync_contacts" {
		t.Fatalf("unexpected result: %+v, lastKind=%s", res, st.lastKind)
	}

	// Valid token with NO changes => 200 and does NOT enqueue
	stNoChange := &fakeContactStore{deviceIDs: []string{"dev-1"}}
	hNoChange := NewADSyncHandler("secret-ad-token", stNoChange, nil, nil)
	reqNoChange := httptest.NewRequest(http.MethodPost, "/api/v1/integrations/ad/sync", bytes.NewBufferString(body))
	reqNoChange.Header.Set("Authorization", "Bearer secret-ad-token")
	recNoChange := httptest.NewRecorder()
	hNoChange.handleSync(recNoChange, reqNoChange)
	if recNoChange.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", recNoChange.Code)
	}
	if stNoChange.enqueued != 0 {
		t.Fatalf("expected 0 enqueued when no changes, got %d", stNoChange.enqueued)
	}
}
