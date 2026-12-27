package desktop

import (
	"bytes"
	_ "embed"
	"encoding/binary"

	"fyne.io/fyne/v2"
)

// appID is shared by the Fyne application and desktop integrations.
const appID = "io.flitzdrop.app"

// embeddedIconPNG is the 256x256 PNG payload extracted from app.ico so that
// Fyne can render the application and system tray icon on every platform.
//
//go:embed icon.png
var embeddedIconPNG []byte

var pngSignature = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}

// appIcon returns the Fyne resource used by the window, task switcher and
// system tray. An icon supplied by main (app.ico) is preferred when it contains
// a PNG payload; otherwise the embedded PNG copy is used.
func appIcon(icon []byte) fyne.Resource {
	data := embeddedIconPNG
	if png, ok := pngFromICO(icon); ok {
		data = png
	} else if bytes.HasPrefix(icon, pngSignature) {
		data = icon
	}
	return fyne.NewStaticResource("flitzdrop.png", data)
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
