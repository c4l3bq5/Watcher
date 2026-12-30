// Package apkmeta extrae metadatos básicos (packageName, versionCode, versionName)
// del AndroidManifest.xml binario dentro de un archivo .apk sin dependencias externas.
package apkmeta

import (
	"archive/zip"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"
)

const (
	chunkXML         = 0x0003
	chunkStringPool  = 0x0001
	chunkResourceMap = 0x0180
	chunkStartElem   = 0x0102

	attrVersionCodeID = 0x0101021b
	attrVersionNameID = 0x0101021c

	typeString = 0x03
	typeIntDec = 0x10
	typeIntHex = 0x11
)

var packageNameRe = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_]*(\.[a-zA-Z0-9_]+)+$`)

type Metadata struct {
	PackageName string `json:"packageName"`
	VersionCode int64  `json:"versionCode"`
	VersionName string `json:"versionName"`
}

func InspectFile(path string) (Metadata, error) {
	f, err := os.Open(path)
	if err != nil {
		return Metadata{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return Metadata{}, err
	}
	return InspectReaderAt(f, info.Size())
}

func InspectReaderAt(r io.ReaderAt, size int64) (Metadata, error) {
	zr, err := zip.NewReader(r, size)
	if err != nil {
		return Metadata{}, fmt.Errorf("el archivo no es un APK/ZIP válido: %w", err)
	}
	var manifestFile *zip.File
	for _, f := range zr.File {
		if f.Name == "AndroidManifest.xml" {
			manifestFile = f
			break
		}
	}
	if manifestFile == nil {
		return Metadata{}, errors.New("el APK no contiene AndroidManifest.xml")
	}
	rc, err := manifestFile.Open()
	if err != nil {
		return Metadata{}, fmt.Errorf("abriendo AndroidManifest.xml: %w", err)
	}
	defer rc.Close()

	// Límite razonable para AndroidManifest.xml binario (8 MB)
	data, err := io.ReadAll(io.LimitReader(rc, 8<<20))
	if err != nil {
		return Metadata{}, fmt.Errorf("leyendo AndroidManifest.xml: %w", err)
	}
	return ParseBinaryManifest(data)
}

func ParseBinaryManifest(data []byte) (Metadata, error) {
	if len(data) < 8 {
		return Metadata{}, errors.New("AndroidManifest.xml truncado")
	}
	if binary.LittleEndian.Uint16(data[0:2]) != chunkXML {
		return Metadata{}, errors.New("AndroidManifest.xml no está en formato binario AXML")
	}
	hdrSize := int(binary.LittleEndian.Uint16(data[2:4]))
	if hdrSize < 8 || hdrSize > len(data) {
		return Metadata{}, errors.New("cabecera AXML inválida")
	}

	var (
		stringsPool []string
		resMap      []uint32
		meta        Metadata
	)

	off := hdrSize
	for off+8 <= len(data) {
		cType := binary.LittleEndian.Uint16(data[off : off+2])
		cHdr := int(binary.LittleEndian.Uint16(data[off+2 : off+4]))
		cSize := int(binary.LittleEndian.Uint32(data[off+4 : off+8]))
		if cSize < 8 || off+cSize > len(data) {
			break
		}
		chunk := data[off : off+cSize]

		switch cType {
		case chunkStringPool:
			pool, err := parseStringPool(chunk)
			if err != nil {
				return Metadata{}, err
			}
			stringsPool = pool
		case chunkResourceMap:
			if cHdr <= len(chunk) {
				body := chunk[cHdr:]
				for i := 0; i+4 <= len(body); i += 4 {
					resMap = append(resMap, binary.LittleEndian.Uint32(body[i:i+4]))
				}
			}
		case chunkStartElem:
			if cHdr+16 <= len(chunk) {
				elemNameIdx := int(binary.LittleEndian.Uint32(chunk[cHdr+4 : cHdr+8]))
				elemName := lookupString(stringsPool, elemNameIdx)
				if elemName == "manifest" {
					attrStart := int(binary.LittleEndian.Uint16(chunk[cHdr+8 : cHdr+10]))
					attrSize := int(binary.LittleEndian.Uint16(chunk[cHdr+10 : cHdr+12]))
					attrCount := int(binary.LittleEndian.Uint16(chunk[cHdr+12 : cHdr+14]))
					if attrSize >= 20 {
						base := cHdr + attrStart
						for i := 0; i < attrCount && base+(i+1)*attrSize <= len(chunk); i++ {
							ab := chunk[base+i*attrSize : base+(i+1)*attrSize]
							nameIdx := int(binary.LittleEndian.Uint32(ab[4:8]))
							rawIdx := int32(binary.LittleEndian.Uint32(ab[8:12]))
							dataType := ab[15]
							valData := binary.LittleEndian.Uint32(ab[16:20])

							attrName := lookupString(stringsPool, nameIdx)
							var resID uint32
							if nameIdx >= 0 && nameIdx < len(resMap) {
								resID = resMap[nameIdx]
							}

							strVal := ""
							if dataType == typeString {
								strVal = lookupString(stringsPool, int(valData))
							} else if rawIdx >= 0 {
								strVal = lookupString(stringsPool, int(rawIdx))
							}

							switch {
							case attrName == "package":
								meta.PackageName = strings.TrimSpace(strVal)
							case resID == attrVersionCodeID || attrName == "versionCode":
								if dataType == typeIntDec || dataType == typeIntHex {
									meta.VersionCode = int64(int32(valData))
								} else if strVal != "" {
									if vc, err := strconv.ParseInt(strings.TrimSpace(strVal), 10, 64); err == nil {
										meta.VersionCode = vc
									}
								}
							case resID == attrVersionNameID || attrName == "versionName":
								meta.VersionName = strings.TrimSpace(strVal)
							}
						}
					}
					if meta.PackageName != "" {
						if !packageNameRe.MatchString(meta.PackageName) {
							return Metadata{}, fmt.Errorf("packageName inválido en APK: %q", meta.PackageName)
						}
						return meta, nil
					}
				}
			}
		}
		off += cSize
	}

	if meta.PackageName == "" {
		return Metadata{}, errors.New("no se encontró el atributo package en AndroidManifest.xml")
	}
	return meta, nil
}

func parseStringPool(chunk []byte) ([]string, error) {
	if len(chunk) < 28 {
		return nil, errors.New("string pool AXML inválido")
	}
	count := int(binary.LittleEndian.Uint32(chunk[8:12]))
	flags := binary.LittleEndian.Uint32(chunk[16:20])
	stringsStart := int(binary.LittleEndian.Uint32(chunk[20:24]))
	isUTF8 := (flags & (1 << 8)) != 0

	if 28+count*4 > len(chunk) || stringsStart > len(chunk) {
		return nil, errors.New("offsets de string pool AXML fuera de rango")
	}

	out := make([]string, count)
	for i := 0; i < count; i++ {
		rel := int(binary.LittleEndian.Uint32(chunk[28+i*4 : 28+(i+1)*4]))
		pos := stringsStart + rel
		if pos < stringsStart || pos >= len(chunk) {
			continue
		}
		if isUTF8 {
			_, n1 := readLen8(chunk[pos:])
			pos += n1
			if pos >= len(chunk) {
				continue
			}
			byteLen, n2 := readLen8(chunk[pos:])
			pos += n2
			if pos+byteLen <= len(chunk) {
				out[i] = string(chunk[pos : pos+byteLen])
			}
		} else {
			charLen, n1 := readLen16(chunk[pos:])
			pos += n1
			if pos+charLen*2 <= len(chunk) {
				u16 := make([]uint16, charLen)
				for j := 0; j < charLen; j++ {
					u16[j] = binary.LittleEndian.Uint16(chunk[pos+j*2 : pos+(j+1)*2])
				}
				out[i] = string(utf16.Decode(u16))
			}
		}
	}
	return out, nil
}

func readLen8(b []byte) (int, int) {
	if len(b) == 0 {
		return 0, 0
	}
	v := int(b[0])
	if v&0x80 == 0 {
		return v, 1
	}
	if len(b) < 2 {
		return 0, 1
	}
	return ((v & 0x7f) << 8) | int(b[1]), 2
}

func readLen16(b []byte) (int, int) {
	if len(b) < 2 {
		return 0, len(b)
	}
	v := int(binary.LittleEndian.Uint16(b[0:2]))
	if v&0x8000 == 0 {
		return v, 2
	}
	if len(b) < 4 {
		return 0, 2
	}
	v2 := int(binary.LittleEndian.Uint16(b[2:4]))
	return ((v & 0x7fff) << 16) | v2, 4
}

func lookupString(pool []string, idx int) string {
	if idx < 0 || idx >= len(pool) {
		return ""
	}
	return pool[idx]
}
