package tray

import (
	"bytes"
	"encoding/binary"
	"runtime"
)

var pngSignature = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}

// platformIcon returns the icon bytes in the format expected by systray on
// the current platform. Windows accepts the .ico directly; Linux and macOS
// decode images with Go's image package, so the PNG payload embedded inside
// the ICO container is extracted.
func platformIcon(icon []byte) []byte {
	if runtime.GOOS == "windows" {
		return icon
	}
	if png, ok := pngFromICO(icon); ok {
		return png
	}
	return icon
}

func pngFromICO(data []byte) ([]byte, bool) {
	if bytes.HasPrefix(data, pngSignature) {
		return data, true
	}
	if len(data) < 6 {
		return nil, false
	}
	reserved := binary.LittleEndian.Uint16(data[0:2])
	iconType := binary.LittleEndian.Uint16(data[2:4])
	count := int(binary.LittleEndian.Uint16(data[4:6]))
	if reserved != 0 || iconType != 1 || count <= 0 {
		return nil, false
	}

	for index := 0; index < count; index++ {
		entry := 6 + index*16
		if entry+16 > len(data) {
			break
		}
		size := int(binary.LittleEndian.Uint32(data[entry+8 : entry+12]))
		offset := int(binary.LittleEndian.Uint32(data[entry+12 : entry+16]))
		if size <= 0 || offset < 0 || offset+size > len(data) {
			continue
		}
		payload := data[offset : offset+size]
		if bytes.HasPrefix(payload, pngSignature) {
			return payload, true
		}
	}
	return nil, false
}
