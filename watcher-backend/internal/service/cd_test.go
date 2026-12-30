package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tercia/watcher-backend/internal/store"
)

// fakeCatalog implementa CatalogStore sin base de datos.
type fakeCatalog struct {
	apps        map[string]string // package -> id
	groups      map[string]bool
	candidates  []store.UpdateCandidate
	enqueuedIDs []string
	batchType   string
	batchCount  int
	appSources  []string
	lastGroup   string // grupo usado en la última ListWatcherUpdateCandidates
	pilotCode   int64
}

func newFakeCatalog() *fakeCatalog {
	return &fakeCatalog{
		apps:   map[string]string{},
		groups: map[string]bool{"Piloto": true},
	}
}

func (f *fakeCatalog) UpsertApplication(_ context.Context, pkg, _ /*title*/, source string) (string, error) {
	f.appSources = append(f.appSources, source)
	if id, ok := f.apps[pkg]; ok {
		return id, nil
	}
	id := "app-1"
	f.apps[pkg] = id
	return id, nil
}

func (f *fakeCatalog) UpsertApplicationVersion(_ context.Context, _ string, _ int64, _ string, _ int, _ json.RawMessage) (string, error) {
	return "ver-1", nil
}

func (f *fakeCatalog) GroupExistsByName(_ context.Context, name string) (bool, error) {
	return f.groups[name], nil
}

func (f *fakeCatalog) UpdatePilotTargetAgentVersion(_ context.Context, versionCode int64, _, _ string) error {
	f.pilotCode = versionCode
	return nil
}

func (f *fakeCatalog) ListWatcherUpdateCandidates(_ context.Context, groupName, _ string, _ time.Duration) ([]store.UpdateCandidate, error) {
	f.lastGroup = groupName
	return f.candidates, nil
}

func (f *fakeCatalog) EnqueueCommandBatch(_ context.Context, kind, _ string, ids []string, _ json.RawMessage, _ time.Duration) (int, error) {
	f.batchType = kind
	f.batchCount++
	f.enqueuedIDs = append(f.enqueuedIDs, ids...)
	return len(ids), nil
}

func stage(t *testing.T, svc *CDService, content []byte) (*StagedAPK, string) {
	t.Helper()
	staged, err := svc.StageAPK(bytes.NewReader(content))
	if err != nil {
		t.Fatalf("StageAPK: %v", err)
	}
	sum := sha256.Sum256(content)
	if staged.SHA256 != hex.EncodeToString(sum[:]) {
		t.Fatalf("SHA256 calculado %s != %s", staged.SHA256, hex.EncodeToString(sum[:]))
	}
	return staged, hex.EncodeToString(sum[:])
}

func TestCompareVersionNames(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.0.0", "1.0.0", 0},
		{"1.0.0", "1.0.1", -1},
		{"1.10.0", "1.9.0", 1}, // numérico, no lexicográfico
		{"0.5.6", "0.5.10", -1},
		{"1.0", "1.0.0", -1},
		{"1.0.0-rc1", "1.0.0", -1}, // preversión < release
		{"2.0.0", "1.9.9", 1},
	}
	for _, c := range cases {
		if got := compareVersionNames(c.a, c.b); got != c.want {
			t.Errorf("compareVersionNames(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestPublishHappyPath(t *testing.T) {
	dir := t.TempDir()
	fake := newFakeCatalog()
	fake.candidates = []store.UpdateCandidate{
		{DeviceID: "d-old-code", WatcherVersion: "1.0.0", VersionCode: 1},
		{DeviceID: "d-same-code", VersionCode: 5},
		{DeviceID: "d-old-name", WatcherVersion: "1.0.0"}, // sin versionCode reportado
		{DeviceID: "d-newer", WatcherVersion: "9.9.9"},
		{DeviceID: "d-unknown"}, // sin versión conocida => se actualiza
	}
	svc := NewCDService(fake, dir, nil)

	content := []byte("apk-de-prueba")
	staged, sum := stage(t, svc, content)

	res, err := svc.Publish(context.Background(), staged, PublishMeta{
		VersionCode: 5,
		VersionName: "1.2.3",
		SHA256:      sum,
		MinSDK:      26,
		DeployGroup: "Piloto",
	})
	if err != nil {
		t.Fatalf("Publish: %v", err)
	}

	// Archivos públicos
	final := filepath.Join(dir, "watcher-mdm-v1.2.3.apk")
	if _, err := os.Stat(final); err != nil {
		t.Errorf("falta %s: %v", final, err)
	}
	latest, err := os.ReadFile(filepath.Join(dir, "watcher-latest.apk"))
	if err != nil || !bytes.Equal(latest, content) {
		t.Errorf("watcher-latest.apk incorrecto: %v", err)
	}
	var doc map[string]any
	raw, err := os.ReadFile(filepath.Join(dir, "watcher-latest.json"))
	if err != nil {
		t.Fatalf("falta watcher-latest.json: %v", err)
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("watcher-latest.json inválido: %v", err)
	}
	if doc["package"] != WatcherPackage || doc["sha256"] != sum ||
		int64(doc["versionCode"].(float64)) != 5 || doc["versionName"] != "1.2.3" {
		t.Errorf("metadatos inesperados: %+v", doc)
	}

	// No quedan temporales huérfanos
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if e.Name()[0] == '.' {
			t.Errorf("quedó un archivo temporal: %s", e.Name())
		}
	}

	// Catálogo
	if len(fake.appSources) != 1 || fake.appSources[0] != "pack" {
		t.Errorf("source del catálogo = %v, quiere ['pack']", fake.appSources)
	}

	// Solo los equipos desactualizados
	want := map[string]bool{"d-old-code": true, "d-old-name": true, "d-unknown": true}
	if len(fake.enqueuedIDs) != len(want) {
		t.Fatalf("encolados = %v, quiere %v", fake.enqueuedIDs, want)
	}
	for _, id := range fake.enqueuedIDs {
		if !want[id] {
			t.Errorf("no debería encolar %s", id)
		}
	}
	if fake.batchType != "update_watcher" {
		t.Errorf("tipo de lote = %q", fake.batchType)
	}
	if fake.lastGroup != "Piloto" {
		t.Errorf("grupo consultado = %q, quiere %q (sin canario configurado)", fake.lastGroup, "Piloto")
	}
	if res.QueuedUpdates != 3 || res.DeployGroup != "Piloto" {
		t.Errorf("resultado inesperado: %+v", res)
	}
	if fake.pilotCode != 5 {
		t.Errorf("pilotCode = %d, quiere 5", fake.pilotCode)
	}
}

func TestPublishChecksumMismatch(t *testing.T) {
	dir := t.TempDir()
	svc := NewCDService(newFakeCatalog(), dir, nil)
	staged, _ := stage(t, svc, []byte("contenido"))

	_, err := svc.Publish(context.Background(), staged, PublishMeta{
		VersionCode: 1,
		VersionName: "1.0.0",
		SHA256:      strings.Repeat("a", 64),
	})
	if !errors.Is(err, ErrChecksumMismatch) {
		t.Fatalf("error = %v, quiere ErrChecksumMismatch", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "watcher-latest.apk")); !os.IsNotExist(err) {
		t.Error("no debería publicarse watcher-latest.apk con hash distinto")
	}
	// El staging temporal queda limpio por Discard del handler; aquí solo verificamos
	// que Publish no renombró nada.
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if e.Name() == "watcher-mdm-v1.0.0.apk" {
			t.Error("no debería existir la versión publicada")
		}
	}
}

func TestPublishInvalidMeta(t *testing.T) {
	dir := t.TempDir()
	svc := NewCDService(newFakeCatalog(), dir, nil)
	staged, sum := stage(t, svc, []byte("contenido"))

	if _, err := svc.Publish(context.Background(), staged, PublishMeta{
		VersionCode: 1, VersionName: "../../evil", SHA256: sum,
	}); !errors.Is(err, ErrInvalidMeta) {
		t.Errorf("versionName con path traversal: err = %v, quiere ErrInvalidMeta", err)
	}
	if _, err := svc.Publish(context.Background(), staged, PublishMeta{
		VersionCode: 0, VersionName: "1.0.0", SHA256: sum,
	}); !errors.Is(err, ErrInvalidMeta) {
		t.Errorf("versionCode 0: err = %v, quiere ErrInvalidMeta", err)
	}
	if _, err := svc.Publish(context.Background(), staged, PublishMeta{
		VersionCode: 1, VersionName: "1.0.0", SHA256: "no-es-hex",
	}); !errors.Is(err, ErrInvalidMeta) {
		t.Errorf("sha256 corto: err = %v, quiere ErrInvalidMeta", err)
	}
}

func TestResolveDeployGroup(t *testing.T) {
	fake := newFakeCatalog()
	svc := NewCDService(fake, t.TempDir(), nil)
	ctx := context.Background()

	// Por defecto usa "Piloto" si existe
	got, err := svc.resolveDeployGroup(ctx, "")
	if err != nil || got != "Piloto" {
		t.Errorf("default = (%q, %v), quiere ('Piloto', nil)", got, err)
	}

	// Explícito off/no despliega
	for _, off := range []string{"off", "none", "OFF"} {
		got, err := svc.resolveDeployGroup(ctx, off)
		if err != nil || got != "" {
			t.Errorf("%q = (%q, %v), quiere ('', nil)", off, got, err)
		}
	}

	// Grupo inexistente explícito => error
	if _, err := svc.resolveDeployGroup(ctx, "NoExiste"); !errors.Is(err, ErrGroupNotFound) {
		t.Errorf("err = %v, quiere ErrGroupNotFound", err)
	}

	// Sin Piloto y sin petición explícita => no despliega (sin error)
	fake.groups = map[string]bool{}
	got, err = svc.resolveDeployGroup(ctx, "")
	if err != nil || got != "" {
		t.Errorf("sin Piloto = (%q, nil) espera ('', nil), err=%v", got, err)
	}
}

func TestPublishWithCanaryGroup(t *testing.T) {
	dir := t.TempDir()
	fake := newFakeCatalog()
	fake.candidates = []store.UpdateCandidate{
		{DeviceID: "d-canary-1", WatcherVersion: "1.0.0", VersionCode: 1},
		{DeviceID: "d-canary-2", VersionCode: 4},  // desactualizado (se publica el 5)
		{DeviceID: "d-canary-3", VersionCode: 99}, // ya actualizado: NO se encola
	}

	// Grupo canario configurado en la INSTANCIA (sin estado global compartido
	// entre tests): con esto, Piloto se desvía al canario.
	svc := NewCDService(fake, dir, nil).WithCanaryGroup("canary-grupo-id")
	content := []byte("apk-canary")
	staged, sum := stage(t, svc, content)

	res, err := svc.Publish(context.Background(), staged, PublishMeta{
		VersionCode: 5,
		VersionName: "2.0.0",
		SHA256:      sum,
		MinSDK:      26,
		DeployGroup: "Piloto", // solicita Piloto, pero el canario debería desviar
	})
	if err != nil {
		t.Fatalf("Publish: %v", err)
	}

	// Las órdenes deberían ir al grupo canario, no a Piloto
	if fake.batchType != "update_watcher" {
		t.Errorf("tipo de lote = %q, quiere update_watcher", fake.batchType)
	}
	if fake.lastGroup != "canary-grupo-id" {
		t.Errorf("grupo consultado = %q, quiere %q", fake.lastGroup, "canary-grupo-id")
	}
	want := map[string]bool{"d-canary-1": true, "d-canary-2": true}
	if len(fake.enqueuedIDs) != len(want) {
		t.Fatalf("enqueuedIDs = %v, quiere %v", fake.enqueuedIDs, want)
	}
	for _, id := range fake.enqueuedIDs {
		if !want[id] {
			t.Errorf("dispositivo inesperado encolado: %s (solo los desactualizados del canario)", id)
		}
	}
	if res.ActiveDevices != 3 || res.QueuedUpdates != 2 {
		t.Errorf("ActiveDevices=%d QueuedUpdates=%d, quiere 3/2", res.ActiveDevices, res.QueuedUpdates)
	}
	// res.DeployGroup debe reflejar el grupo canario efectivo
	if res.DeployGroup != "canary-grupo-id" {
		t.Errorf("DeployGroup = %q, quiere %q", res.DeployGroup, "canary-grupo-id")
	}
}

func TestPublishWithoutCanaryGroup(t *testing.T) {
	dir := t.TempDir()
	fake := newFakeCatalog()
	fake.candidates = []store.UpdateCandidate{
		{DeviceID: "d-piloto-1", WatcherVersion: "1.0.0", VersionCode: 1},
	}

	// Sin WithCanaryGroup no hay desvío: por defecto la instancia no tiene
	// grupo canario (antes se limpiaba una variable global con defer).
	svc := NewCDService(fake, dir, nil)
	content := []byte("apk-no-canary")
	staged, sum := stage(t, svc, content)

	res, err := svc.Publish(context.Background(), staged, PublishMeta{
		VersionCode: 5,
		VersionName: "2.0.0",
		SHA256:      sum,
		MinSDK:      26,
		DeployGroup: "Piloto",
	})
	if err != nil {
		t.Fatalf("Publish: %v", err)
	}

	if fake.batchType != "update_watcher" {
		t.Errorf("tipo de lote = %q, quiere update_watcher", fake.batchType)
	}
	if fake.lastGroup != "Piloto" {
		t.Errorf("grupo consultado = %q, quiere Piloto (sin canario)", fake.lastGroup)
	}
	if len(fake.enqueuedIDs) != 1 || fake.enqueuedIDs[0] != "d-piloto-1" {
		t.Errorf("enqueuedIDs = %v, quiere [d-piloto-1]", fake.enqueuedIDs)
	}
	if res.DeployGroup != "Piloto" {
		t.Errorf("DeployGroup = %q, quiere Piloto", res.DeployGroup)
	}
}
