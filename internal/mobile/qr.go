// Package mobile builds the QR code and URL used by the embedded mobile
// dropzone.
package mobile

import (
	"fmt"
	"net"
	"net/url"
	"strconv"

	qrcode "github.com/skip2/go-qrcode"

	"flitzdrop/internal/transfer"
)

// DropURL builds the HTTPS URL for the mobile dropzone.
func DropURL(host string, port int, token string) string {
	endpoint := url.URL{
		Scheme:   "https",
		Host:     net.JoinHostPort(host, strconv.Itoa(port)),
		Path:     transfer.DropPagePath,
		RawQuery: url.Values{"token": {token}}.Encode(),
	}
	return endpoint.String()
}

// QRCodePNG encodes content as a PNG QR code of the requested pixel size.
func QRCodePNG(content string, size int) ([]byte, error) {
	if size <= 0 {
		size = 280
	}
	png, err := qrcode.Encode(content, qrcode.Medium, size)
	if err != nil {
		return nil, fmt.Errorf("generate QR code: %w", err)
	}
	return png, nil
}
