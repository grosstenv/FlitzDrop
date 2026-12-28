package transfer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"flitzdrop/internal/config"
	"flitzdrop/internal/discovery"
	"flitzdrop/internal/security"
)

const (
	pairStartTimeout  = 20 * time.Second
	pairVerifyTimeout = 2*time.Minute + 15*time.Second
)

type localClient struct {
	cfg      *config.Config
	identity *security.Identity
	name     string
	deviceID string
}

func loadLocalClient() (*localClient, error) {
	cfg, err := config.LoadOrCreateDefault()
	if err != nil {
		return nil, err
	}
	identity, err := security.LoadOrCreateIdentity(cfg.DeviceId())
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(cfg.Nickname)
	if name == "" {
		name = config.DefaultNickname()
	}
	return &localClient{
		cfg:      cfg,
		identity: identity,
		name:     name,
		deviceID: identity.DeviceID,
	}, nil
}

func (c *localClient) httpClient(target discovery.Peer) *http.Client {
	transport := &http.Transport{
		Proxy: nil,
		DialContext: (&net.Dialer{
			Timeout:   10 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		ForceAttemptHTTP2:     false,
		DisableKeepAlives:     false,
		MaxIdleConns:          4,
		IdleConnTimeout:       30 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 0,
		TLSClientConfig:       c.identity.ClientTLSConfig(target.Fingerprint),
	}
	return &http.Client{Transport: transport}
}

func peerEndpoint(target discovery.Peer, endpointPath string) (string, error) {
	ip := strings.TrimSpace(target.IP)
	if strings.HasPrefix(ip, "[") && strings.HasSuffix(ip, "]") {
		ip = strings.TrimSuffix(strings.TrimPrefix(ip, "["), "]")
	}
	if ip == "" {
		return "", fmt.Errorf("target %q has no IP address", target.Name)
	}
	if target.Port <= 0 || target.Port > 65535 {
		return "", fmt.Errorf("target %q has invalid port %d", target.Name, target.Port)
	}

	endpoint := url.URL{
		Scheme: "https",
		Host:   net.JoinHostPort(ip, fmt.Sprintf("%d", target.Port)),
		Path:   endpointPath,
	}
	return endpoint.String(), nil
}

// prepareClient builds a fingerprint-pinned HTTPS client for target and, on
// first contact with an untrusted receiver, runs the pairing preflight with a
// 4-digit PIN displayed on the receiver.
func prepareClient(target discovery.Peer, options Options) (*http.Client, *localClient, error) {
	local, err := loadLocalClient()
	if err != nil {
		return nil, nil, err
	}
	client := local.httpClient(target)

	ctx := options.Context
	if ctx == nil {
		ctx = context.Background()
	}

	startCtx, cancel := context.WithTimeout(ctx, pairStartTimeout)
	defer cancel()
	startURL, err := peerEndpoint(target, PairStartPath)
	if err != nil {
		client.CloseIdleConnections()
		return nil, nil, err
	}
	req, err := http.NewRequestWithContext(startCtx, http.MethodPost, startURL, nil)
	if err != nil {
		client.CloseIdleConnections()
		return nil, nil, fmt.Errorf("create pairing request: %w", err)
	}
	req.Header.Set(HeaderDeviceName, local.name)
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		client.CloseIdleConnections()
		return nil, nil, fmt.Errorf("contact %s for pairing: %w", target.Name, err)
	}
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxPairBody))
	_ = resp.Body.Close()
	if readErr != nil {
		client.CloseIdleConnections()
		return nil, nil, fmt.Errorf("read pairing response: %w", readErr)
	}

	var startPayload struct {
		Trusted         bool   `json:"trusted"`
		PairingRequired bool   `json:"pairing_required"`
		PairingID       string `json:"pairing_id"`
		Error           string `json:"error"`
	}
	_ = json.Unmarshal(body, &startPayload)
	if resp.StatusCode == http.StatusOK && startPayload.Trusted {
		return client, local, nil
	}
	if resp.StatusCode != http.StatusAccepted || strings.TrimSpace(startPayload.PairingID) == "" {
		client.CloseIdleConnections()
		message := strings.TrimSpace(startPayload.Error)
		if message == "" {
			message = fmt.Sprintf("server returned %s", resp.Status)
		}
		return nil, nil, fmt.Errorf("pairing preflight with %s failed: %s", target.Name, message)
	}

	prompt := resolvePINPrompt(options)
	pin, err := prompt(PINRequest{
		PeerName:        target.Name,
		PeerDeviceID:    target.DeviceID,
		PeerFingerprint: security.PrettyFingerprint(target.Fingerprint),
	})
	if err != nil {
		cancelPairing(client, target, startPayload.PairingID)
		client.CloseIdleConnections()
		return nil, nil, fmt.Errorf("pairing canceled: %w", err)
	}
	pin = strings.TrimSpace(pin)

	verifyCtx, cancelVerify := context.WithTimeout(ctx, pairVerifyTimeout)
	defer cancelVerify()
	payload, _ := json.Marshal(map[string]string{
		"pairing_id": startPayload.PairingID,
		"pin":        pin,
	})
	verifyURL, err := peerEndpoint(target, PairVerifyPath)
	if err != nil {
		client.CloseIdleConnections()
		return nil, nil, err
	}
	verifyReq, err := http.NewRequestWithContext(verifyCtx, http.MethodPost, verifyURL, bytes.NewReader(payload))
	if err != nil {
		client.CloseIdleConnections()
		return nil, nil, fmt.Errorf("create pairing verification: %w", err)
	}
	verifyReq.Header.Set(HeaderDeviceName, local.name)
	verifyReq.Header.Set("Content-Type", "application/json")

	verifyResp, err := client.Do(verifyReq)
	if err != nil {
		client.CloseIdleConnections()
		return nil, nil, fmt.Errorf("verify pairing with %s: %w", target.Name, err)
	}
	verifyBody, readErr := io.ReadAll(io.LimitReader(verifyResp.Body, maxPairBody))
	_ = verifyResp.Body.Close()
	if readErr != nil {
		client.CloseIdleConnections()
		return nil, nil, fmt.Errorf("read pairing verification: %w", readErr)
	}
	var verifyPayload struct {
		Trusted bool   `json:"trusted"`
		Error   string `json:"error"`
	}
	_ = json.Unmarshal(verifyBody, &verifyPayload)
	if verifyResp.StatusCode != http.StatusOK || !verifyPayload.Trusted {
		client.CloseIdleConnections()
		message := strings.TrimSpace(verifyPayload.Error)
		if message == "" {
			message = fmt.Sprintf("server returned %s", verifyResp.Status)
		}
		return nil, nil, fmt.Errorf("pairing with %s failed: %s", target.Name, message)
	}
	return client, local, nil
}

func cancelPairing(client *http.Client, target discovery.Peer, pairingID string) {
	endpoint, err := peerEndpoint(target, PairCancelPath)
	if err != nil {
		return
	}
	payload, _ := json.Marshal(map[string]string{"pairing_id": pairingID})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err == nil {
		_ = resp.Body.Close()
	}
}

func pairingRequiredError(target discovery.Peer, body []byte) error {
	message := strings.TrimSpace(string(body))
	var payload struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(body, &payload) == nil && strings.TrimSpace(payload.Error) != "" {
		message = payload.Error
	}
	if message == "" {
		message = "peer is not trusted"
	}
	return fmt.Errorf("%s refused the transfer: %s", target.Name, message)
}

func isPairingRequired(resp *http.Response) bool {
	return resp != nil && resp.StatusCode == http.StatusForbidden &&
		strings.TrimSpace(resp.Header.Get(HeaderPairingRequired)) != ""
}

var errPairingRequired = errors.New("pairing required")
