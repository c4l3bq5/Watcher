package console

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/tercia/watcher-backend/internal/api/middleware"
	"github.com/tercia/watcher-backend/internal/domain"
)

type fakeR2Storage struct {
	enabled   bool
	presigned string
	lastCT    string
	putKey    string
	putCT     string
	putBytes  []byte
}

func (f *fakeR2Storage) Enabled() bool { return f.enabled }

func (f *fakeR2Storage) PublicURL(objectKey string) string {
	return "https://r2.example.com/" + objectKey
}

func (f *fakeR2Storage) PresignPut(_ context.Context, objectKey, contentType string, _ time.Duration) (string, string, error) {
	f.lastCT = contentType
	return "https://upload.r2.example.com/" + objectKey, f.PublicURL(objectKey), nil
}

func (f *fakeR2Storage) PutObject(_ context.Context, objectKey, contentType string, body io.Reader, _ int64) (string, error) {
	f.putKey = objectKey
	f.putCT = contentType
	b, err := io.ReadAll(body)
	f.putBytes = b
	return `"etag"`, err
}

func buildMinimalTestAPK(t *testing.T, pkg string, vc int32, vn string) []byte {
	t.Helper()
	strs := []string{"versionCode", "versionName", "manifest", "package", pkg, vn}
	var strData bytes.Buffer
	offsets := make([]uint32, len(strs))
	for i, s := range strs {
		offsets[i] = uint32(strData.Len())
		b := []byte(s)
		strData.WriteByte(byte(len(b)))
		strData.WriteByte(byte(len(b)))
		strData.Write(b)
		strData.WriteByte(0)
	}
	for strData.Len()%4 != 0 {
		strData.WriteByte(0)
	}
	stringsStart := uint32(28 + len(strs)*4)
	poolSize := stringsStart + uint32(strData.Len())
	var pool bytes.Buffer
	_ = binary.Write(&pool, binary.LittleEndian, uint16(0x0001))
	_ = binary.Write(&pool, binary.LittleEndian, uint16(28))
	_ = binary.Write(&pool, binary.LittleEndian, poolSize)
	_ = binary.Write(&pool, binary.LittleEndian, uint32(len(strs)))
	_ = binary.Write(&pool, binary.LittleEndian, uint32(0))
	_ = binary.Write(&pool, binary.LittleEndian, uint32(1<<8))
	_ = binary.Write(&pool, binary.LittleEndian, stringsStart)
	_ = binary.Write(&pool, binary.LittleEndian, uint32(0))
	for _, off := range offsets {
		_ = binary.Write(&pool, binary.LittleEndian, off)
	}
	pool.Write(strData.Bytes())

	var resMap bytes.Buffer
	_ = binary.Write(&resMap, binary.LittleEndian, uint16(0x0180))
	_ = binary.Write(&resMap, binary.LittleEndian, uint16(8))
	_ = binary.Write(&resMap, binary.LittleEndian, uint32(16))
	_ = binary.Write(&resMap, binary.LittleEndian, uint32(0x0101021b))
	_ = binary.Write(&resMap, binary.LittleEndian, uint32(0x0101021c))

	var elem bytes.Buffer
	_ = binary.Write(&elem, binary.LittleEndian, uint16(0x0102))
	_ = binary.Write(&elem, binary.LittleEndian, uint16(16))
	_ = binary.Write(&elem, binary.LittleEndian, uint32(16+20+60))
	_ = binary.Write(&elem, binary.LittleEndian, uint32(1))
	_ = binary.Write(&elem, binary.LittleEndian, int32(-1))
	_ = binary.Write(&elem, binary.LittleEndian, int32(-1))
	_ = binary.Write(&elem, binary.LittleEndian, uint32(2))
	_ = binary.Write(&elem, binary.LittleEndian, uint16(20))
	_ = binary.Write(&elem, binary.LittleEndian, uint16(20))
	_ = binary.Write(&elem, binary.LittleEndian, uint16(3))
	_ = binary.Write(&elem, binary.LittleEndian, uint16(0))
	_ = binary.Write(&elem, binary.LittleEndian, uint16(0))
	_ = binary.Write(&elem, binary.LittleEndian, uint16(0))
	writeAttr := func(nameIdx uint32, rawIdx int32, dataType uint8, val uint32) {
		_ = binary.Write(&elem, binary.LittleEndian, int32(-1))
		_ = binary.Write(&elem, binary.LittleEndian, nameIdx)
		_ = binary.Write(&elem, binary.LittleEndian, rawIdx)
		_ = binary.Write(&elem, binary.LittleEndian, uint16(8))
		elem.WriteByte(0)
		elem.WriteByte(dataType)
		_ = binary.Write(&elem, binary.LittleEndian, val)
	}
	writeAttr(3, 4, 0x03, 4)
	writeAttr(0, -1, 0x10, uint32(vc))
	writeAttr(1, 5, 0x03, 5)

	var axml bytes.Buffer
	_ = binary.Write(&axml, binary.LittleEndian, uint16(0x0003))
	_ = binary.Write(&axml, binary.LittleEndian, uint16(8))
	_ = binary.Write(&axml, binary.LittleEndian, uint32(8+pool.Len()+resMap.Len()+elem.Len()))
	axml.Write(pool.Bytes())
	axml.Write(resMap.Bytes())
	axml.Write(elem.Bytes())

	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	zf, _ := zw.Create("AndroidManifest.xml")
	_, _ = zf.Write(axml.Bytes())
	_ = zw.Close()
	return zipBuf.Bytes()
}

func TestPresignAPKForcesConstantContentType(t *testing.T) {
	r2 := &fakeR2Storage{enabled: true}
	h := NewStorageHandler(r2)
	superAdmin := domain.AdminSession{
		User: domain.AdminUser{ID: "u1", Username: "admin", IsSuperAdmin: true, IsActive: true},
	}

	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/storage/presign-upload",
		bytes.NewBufferString(`{"kind":"apk","filename":"ventas.apk","contentType":"application/octet-stream","sizeBytes":1024}`))
	req = req.WithContext(middleware.WithAdminSessionForTest(req.Context(), superAdmin))
	rec := httptest.NewRecorder()
	h.handlePresignUpload(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if out["contentType"] != apkBinaryContentType || r2.lastCT != apkBinaryContentType {
		t.Fatalf("contentType = %v (r2=%q), quiere %q", out["contentType"], r2.lastCT, apkBinaryContentType)
	}
}

func TestFallbackUploadVerifiesSHAAndExtractsManifest(t *testing.T) {
	apkBytes := buildMinimalTestAPK(t, "com.cofar.app", 15, "1.5.0")
	sum := sha256.Sum256(apkBytes)
	shaHex := hex.EncodeToString(sum[:])

	r2 := &fakeR2Storage{enabled: true}
	h := NewStorageHandler(r2)
	superAdmin := domain.AdminSession{
		User: domain.AdminUser{ID: "u1", Username: "admin", IsSuperAdmin: true, IsActive: true},
	}

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("kind", "apk")
	_ = mw.WriteField("expectedSha256", shaHex)
	part, _ := mw.CreateFormFile("file", "cofar.apk")
	_, _ = part.Write(apkBytes)
	_ = mw.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/storage/upload", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req = req.WithContext(middleware.WithAdminSessionForTest(req.Context(), superAdmin))
	rec := httptest.NewRecorder()
	h.handleFallbackUpload(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var res map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &res)
	if res["packageName"] != "com.cofar.app" || int64(res["versionCode"].(float64)) != 15 {
		t.Fatalf("respuesta inesperada: %+v", res)
	}
	if r2.putCT != apkBinaryContentType || !bytes.Equal(r2.putBytes, apkBytes) {
		t.Fatalf("archivo en R2 distinto o contentType=%q", r2.putCT)
	}

	// Si el packageName declarado difiere o viene vacío, no rechaza con 422: prioriza el del APK real.
	var body2 bytes.Buffer
	mw2 := multipart.NewWriter(&body2)
	_ = mw2.WriteField("kind", "apk")
	_ = mw2.WriteField("declaredPackageName", "com.otro.paquete")
	part2, _ := mw2.CreateFormFile("file", "cofar.apk")
	_, _ = part2.Write(apkBytes)
	_ = mw2.Close()

	req2 := httptest.NewRequest(http.MethodPost, "/api/v1/admin/storage/upload", &body2)
	req2.Header.Set("Content-Type", mw2.FormDataContentType())
	req2 = req2.WithContext(middleware.WithAdminSessionForTest(req2.Context(), superAdmin))
	rec2 := httptest.NewRecorder()
	h.handleFallbackUpload(rec2, req2)
	if rec2.Code != http.StatusCreated {
		t.Fatalf("mismatch packageName no debe dar 422: status = %d, body = %s", rec2.Code, rec2.Body.String())
	}
	var res2 map[string]any
	_ = json.Unmarshal(rec2.Body.Bytes(), &res2)
	if res2["packageName"] != "com.cofar.app" {
		t.Fatalf("se esperaba sobrescribir con packageName real del APK, got %v", res2["packageName"])
	}
}
