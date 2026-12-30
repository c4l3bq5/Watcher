package apkmeta

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"testing"
)

func buildTestAXML(pkg string, versionCode int32, versionName string) []byte {
	// Strings:
	// 0: "versionCode"
	// 1: "versionName"
	// 2: "manifest"
	// 3: "package"
	// 4: pkg
	// 5: versionName
	strs := []string{"versionCode", "versionName", "manifest", "package", pkg, versionName}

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
	_ = binary.Write(&pool, binary.LittleEndian, uint16(chunkStringPool))
	_ = binary.Write(&pool, binary.LittleEndian, uint16(28))
	_ = binary.Write(&pool, binary.LittleEndian, poolSize)
	_ = binary.Write(&pool, binary.LittleEndian, uint32(len(strs)))
	_ = binary.Write(&pool, binary.LittleEndian, uint32(0))      // styleCount
	_ = binary.Write(&pool, binary.LittleEndian, uint32(1<<8))   // UTF-8 flag
	_ = binary.Write(&pool, binary.LittleEndian, stringsStart)
	_ = binary.Write(&pool, binary.LittleEndian, uint32(0))      // stylesStart
	for _, off := range offsets {
		_ = binary.Write(&pool, binary.LittleEndian, off)
	}
	pool.Write(strData.Bytes())

	// Resource map: indices 0 -> attrVersionCodeID, 1 -> attrVersionNameID
	var resMap bytes.Buffer
	_ = binary.Write(&resMap, binary.LittleEndian, uint16(chunkResourceMap))
	_ = binary.Write(&resMap, binary.LittleEndian, uint16(8))
	_ = binary.Write(&resMap, binary.LittleEndian, uint32(16))
	_ = binary.Write(&resMap, binary.LittleEndian, uint32(attrVersionCodeID))
	_ = binary.Write(&resMap, binary.LittleEndian, uint32(attrVersionNameID))

	// StartElement "manifest" with 3 attributes (20 bytes each)
	var elem bytes.Buffer
	elemSize := uint32(16 + 20 + 3*20)
	_ = binary.Write(&elem, binary.LittleEndian, uint16(chunkStartElem))
	_ = binary.Write(&elem, binary.LittleEndian, uint16(16))
	_ = binary.Write(&elem, binary.LittleEndian, elemSize)
	_ = binary.Write(&elem, binary.LittleEndian, uint32(1)) // lineNumber
	_ = binary.Write(&elem, binary.LittleEndian, int32(-1)) // comment
	_ = binary.Write(&elem, binary.LittleEndian, int32(-1)) // ns
	_ = binary.Write(&elem, binary.LittleEndian, uint32(2)) // "manifest"
	_ = binary.Write(&elem, binary.LittleEndian, uint16(20)) // attrStart
	_ = binary.Write(&elem, binary.LittleEndian, uint16(20)) // attrSize
	_ = binary.Write(&elem, binary.LittleEndian, uint16(3))  // attrCount
	_ = binary.Write(&elem, binary.LittleEndian, uint16(0))  // idIndex
	_ = binary.Write(&elem, binary.LittleEndian, uint16(0))  // classIndex
	_ = binary.Write(&elem, binary.LittleEndian, uint16(0))  // styleIndex

	writeAttr := func(nameIdx uint32, rawIdx int32, dataType uint8, val uint32) {
		_ = binary.Write(&elem, binary.LittleEndian, int32(-1))
		_ = binary.Write(&elem, binary.LittleEndian, nameIdx)
		_ = binary.Write(&elem, binary.LittleEndian, rawIdx)
		_ = binary.Write(&elem, binary.LittleEndian, uint16(8))
		elem.WriteByte(0)
		elem.WriteByte(dataType)
		_ = binary.Write(&elem, binary.LittleEndian, val)
	}
	writeAttr(3, 4, typeString, 4)                   // package = pkg
	writeAttr(0, -1, typeIntDec, uint32(versionCode)) // versionCode
	writeAttr(1, 5, typeString, 5)                   // versionName

	totalSize := uint32(8 + pool.Len() + resMap.Len() + elem.Len())
	var out bytes.Buffer
	_ = binary.Write(&out, binary.LittleEndian, uint16(chunkXML))
	_ = binary.Write(&out, binary.LittleEndian, uint16(8))
	_ = binary.Write(&out, binary.LittleEndian, totalSize)
	out.Write(pool.Bytes())
	out.Write(resMap.Bytes())
	out.Write(elem.Bytes())
	return out.Bytes()
}

func TestInspectReaderAt(t *testing.T) {
	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	f, err := zw.Create("AndroidManifest.xml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write(buildTestAXML("com.cofar.ventas", 42, "2.3.1")); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}

	raw := zipBuf.Bytes()
	meta, err := InspectReaderAt(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatalf("InspectReaderAt: %v", err)
	}
	if meta.PackageName != "com.cofar.ventas" || meta.VersionCode != 42 || meta.VersionName != "2.3.1" {
		t.Fatalf("metadatos inesperados: %+v", meta)
	}
}
