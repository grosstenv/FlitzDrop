// Package security manages FlitzDrop's persistent self-signed TLS identity and
// certificate fingerprint helpers. Traffic between peers always runs over TLS;
// trusted peers are pinned by device ID and SHA-256 certificate fingerprint.
package security

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"flitzdrop/internal/config"
)

const (
	identityCertFile = "identity.crt"
	identityKeyFile  = "identity.key"
)

// Identity is this device's persistent self-signed TLS key pair.
type Identity struct {
	DeviceID    string
	Certificate tls.Certificate
	Leaf        *x509.Certificate
	Fingerprint string
	certPath    string
	keyPath     string
}

// IdentityDir returns the directory that stores this device's TLS identity.
func IdentityDir() (string, error) {
	dir, err := config.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "tls"), nil
}

// LoadOrCreateIdentity loads the persisted TLS certificate and key for
// deviceID, generating a self-signed ECDSA P-256 identity on first use.
func LoadOrCreateIdentity(deviceID string) (*Identity, error) {
	deviceID = strings.TrimSpace(deviceID)
	if deviceID == "" {
		return nil, errors.New("device id cannot be empty")
	}
	dir, err := IdentityDir()
	if err != nil {
		return nil, err
	}
	certPath := filepath.Join(dir, identityCertFile)
	keyPath := filepath.Join(dir, identityKeyFile)

	certPEM, certErr := os.ReadFile(certPath)
	keyPEM, keyErr := os.ReadFile(keyPath)
	if certErr == nil && keyErr == nil {
		identity, err := parseIdentity(deviceID, certPEM, keyPEM)
		if err != nil {
			return nil, fmt.Errorf("load TLS identity: %w", err)
		}
		// A certificate is bound to the device ID stored in its CN. If the
		// saved device ID changed, generate a fresh identity so discovery and
		// trust pinning remain consistent.
		if strings.TrimSpace(identity.Leaf.Subject.CommonName) == deviceID {
			identity.certPath = certPath
			identity.keyPath = keyPath
			return identity, nil
		}
	}
	if certErr != nil && !errors.Is(certErr, os.ErrNotExist) {
		return nil, fmt.Errorf("read TLS certificate: %w", certErr)
	}
	if keyErr != nil && !errors.Is(keyErr, os.ErrNotExist) {
		return nil, fmt.Errorf("read TLS key: %w", keyErr)
	}

	certPEM, keyPEM, err = generateSelfSigned(deviceID)
	if err != nil {
		return nil, err
	}
	identity, err := parseIdentity(deviceID, certPEM, keyPEM)
	if err != nil {
		return nil, fmt.Errorf("parse generated TLS identity: %w", err)
	}
	identity.certPath = certPath
	identity.keyPath = keyPath

	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create TLS identity directory: %w", err)
	}
	if err := writeFileAtomic(keyPath, keyPEM, 0o600); err != nil {
		return nil, fmt.Errorf("save TLS key: %w", err)
	}
	if err := writeFileAtomic(certPath, certPEM, 0o644); err != nil {
		return nil, fmt.Errorf("save TLS certificate: %w", err)
	}
	return identity, nil
}

func parseIdentity(deviceID string, certPEM, keyPEM []byte) (*Identity, error) {
	certificate, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return nil, err
	}
	if len(certificate.Certificate) == 0 {
		return nil, errors.New("certificate chain is empty")
	}
	leaf, err := x509.ParseCertificate(certificate.Certificate[0])
	if err != nil {
		return nil, err
	}
	certificate.Leaf = leaf
	return &Identity{
		DeviceID:    deviceID,
		Certificate: certificate,
		Leaf:        leaf,
		Fingerprint: Fingerprint(leaf),
	}, nil
}

func generateSelfSigned(deviceID string) ([]byte, []byte, error) {
	privateKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, fmt.Errorf("generate TLS key: %w", err)
	}
	serialLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	serial, err := rand.Int(rand.Reader, serialLimit)
	if err != nil {
		return nil, nil, fmt.Errorf("generate certificate serial: %w", err)
	}

	now := time.Now()
	template := &x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			CommonName:   deviceID,
			Organization: []string{"FlitzDrop"},
		},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.AddDate(10, 0, 0),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
		DNSNames:              []string{"localhost", "flitzdrop.local"},
		IPAddresses:           localCertificateIPs(),
	}

	derBytes, err := x509.CreateCertificate(rand.Reader, template, template, &privateKey.PublicKey, privateKey)
	if err != nil {
		return nil, nil, fmt.Errorf("create self-signed certificate: %w", err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(privateKey)
	if err != nil {
		return nil, nil, fmt.Errorf("encode TLS key: %w", err)
	}

	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: derBytes})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
	return certPEM, keyPEM, nil
}

func localCertificateIPs() []net.IP {
	ips := []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")}
	interfaces, err := net.Interfaces()
	if err != nil {
		return ips
	}
	for _, iface := range interfaces {
		if iface.Flags&net.FlagUp == 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			ip, _, err := net.ParseCIDR(addr.String())
			if err != nil || ip == nil {
				continue
			}
			if ip4 := ip.To4(); ip4 != nil {
				ip = ip4
			}
			ips = append(ips, ip)
		}
	}
	return ips
}

func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".flitzdrop-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// Fingerprint returns the lowercase hex SHA-256 fingerprint of cert.Raw.
func Fingerprint(cert *x509.Certificate) string {
	if cert == nil {
		return ""
	}
	sum := sha256.Sum256(cert.Raw)
	return hex.EncodeToString(sum[:])
}

// EqualFingerprint compares two fingerprints in constant time.
func EqualFingerprint(left, right string) bool {
	left = normalizeFingerprint(left)
	right = normalizeFingerprint(right)
	if left == "" || right == "" || len(left) != len(right) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(left), []byte(right)) == 1
}

// PrettyFingerprint formats a fingerprint in colon-separated byte groups.
func PrettyFingerprint(fingerprint string) string {
	normalized := normalizeFingerprint(fingerprint)
	if len(normalized)%2 != 0 {
		return normalized
	}
	parts := make([]string, 0, len(normalized)/2)
	for index := 0; index < len(normalized); index += 2 {
		parts = append(parts, normalized[index:index+2])
	}
	return strings.Join(parts, ":")
}

func normalizeFingerprint(fingerprint string) string {
	cleaned := strings.ToLower(strings.TrimSpace(fingerprint))
	cleaned = strings.ReplaceAll(cleaned, ":", "")
	cleaned = strings.ReplaceAll(cleaned, " ", "")
	return cleaned
}

// ServerTLSConfig returns a TLS config presenting this device's certificate
// and requesting (but not requiring) a client certificate so /info and
// token-authenticated mobile dropzone requests remain reachable.
func (i *Identity) ServerTLSConfig() *tls.Config {
	return &tls.Config{
		MinVersion:   tls.VersionTLS12,
		Certificates: []tls.Certificate{i.Certificate},
		ClientAuth:   tls.RequestClientCert,
	}
}

// ClientTLSConfig returns a TLS config presenting this device's client
// certificate and pinning the peer certificate to expectedFingerprint when one
// is supplied.
func (i *Identity) ClientTLSConfig(expectedFingerprint string) *tls.Config {
	expected := normalizeFingerprint(expectedFingerprint)
	config := &tls.Config{
		MinVersion:         tls.VersionTLS12,
		Certificates:       []tls.Certificate{i.Certificate},
		InsecureSkipVerify: true, // verified via VerifyPeerCertificate below
	}
	config.VerifyPeerCertificate = func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
		if len(rawCerts) == 0 {
			return errors.New("peer did not present a TLS certificate")
		}
		if expected == "" {
			return errors.New("peer certificate fingerprint is required")
		}
		cert, err := x509.ParseCertificate(rawCerts[0])
		if err != nil {
			return fmt.Errorf("parse peer certificate: %w", err)
		}
		if !EqualFingerprint(Fingerprint(cert), expected) {
			return fmt.Errorf("peer certificate fingerprint does not match the discovered device")
		}
		return nil
	}
	return config
}

// DiscoveryTLSConfig accepts self-signed certificates for the initial TCP
// subnet scan. The fingerprint is extracted from the negotiated connection
// and used to pin all subsequent transfers.
func DiscoveryTLSConfig() *tls.Config {
	return &tls.Config{
		MinVersion:         tls.VersionTLS12,
		InsecureSkipVerify: true, // self-signed LAN peer; fingerprint captured from connection
	}
}

// RequestPeerIdentity extracts the authenticated peer device ID, certificate
// fingerprint and certificate from an incoming TLS request.
func RequestPeerIdentity(r *http.Request) (deviceID, fingerprint string, cert *x509.Certificate, ok bool) {
	if r == nil || r.TLS == nil || len(r.TLS.PeerCertificates) == 0 {
		return "", "", nil, false
	}
	cert = r.TLS.PeerCertificates[0]
	deviceID = strings.TrimSpace(cert.Subject.CommonName)
	fingerprint = Fingerprint(cert)
	if deviceID == "" {
		return "", "", cert, false
	}
	return deviceID, fingerprint, cert, true
}
