package transfer

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"

	"flitzdrop/internal/config"
	"flitzdrop/internal/security"
)

const (
	// PairStartPath begins a pairing preflight for an untrusted client.
	PairStartPath = "/pair/start"
	// PairVerifyPath verifies the 4-digit PIN shown on the receiving device.
	PairVerifyPath = "/pair/verify"
	// PairCancelPath cancels a pending pairing request.
	PairCancelPath = "/pair/cancel"

	// HeaderDeviceName carries the sender's human-readable nickname.
	HeaderDeviceName = "X-FlitzDrop-Device-Name"
	// HeaderPairingRequired is set on 403 responses from untrusted peers.
	HeaderPairingRequired = "X-FlitzDrop-Pairing-Required"

	pairingTTL        = 5 * time.Minute
	pairingWait       = 2 * time.Minute
	maxPairingTries   = 5
	maxPendingPairing = 32
	maxPairBody       = 8 << 10
)

// ApprovalRequest describes an unknown peer waiting for pairing approval.
type ApprovalRequest struct {
	PeerName    string
	DeviceID    string
	Fingerprint string
	PIN         string
	RemoteAddr  string
}

// ApprovalFunc presents the pairing request to the local user and reports
// whether it was accepted. It may block while the confirmation dialog is open.
type ApprovalFunc func(ApprovalRequest) bool

type pendingPairing struct {
	id          string
	deviceID    string
	fingerprint string
	name        string
	pin         string
	createdAt   time.Time
	decision    chan bool
	mu          sync.Mutex
	attempts    int
}

// SetApprovalHandler installs the callback used to ask the local user to
// accept or reject an unknown peer. Without a handler unknown peers are
// rejected.
func (s *Server) SetApprovalHandler(handler ApprovalFunc) {
	s.pairMu.Lock()
	s.approvalHandler = handler
	s.pairMu.Unlock()
}

func (s *Server) approval() ApprovalFunc {
	s.pairMu.RLock()
	handler := s.approvalHandler
	s.pairMu.RUnlock()
	return handler
}

func (s *Server) ensureTrusted(w http.ResponseWriter, r *http.Request) (deviceID, fingerprint, name string, ok bool) {
	deviceID, fingerprint, _, hasCert := security.RequestPeerIdentity(r)
	if !hasCert {
		writeJSONError(w, http.StatusUnauthorized, "TLS client certificate required")
		return "", "", "", false
	}
	name = strings.TrimSpace(r.Header.Get(HeaderDeviceName))
	if name == "" {
		name = "Unknown device"
	}
	if s.cfg != nil && s.cfg.IsTrusted(deviceID, fingerprint) {
		if stored, found := s.cfg.TrustedPeer(deviceID); found && strings.TrimSpace(stored.Name) != "" {
			name = strings.TrimSpace(stored.Name)
		}
		return deviceID, fingerprint, name, true
	}
	w.Header().Set(HeaderPairingRequired, "1")
	writeJSONError(w, http.StatusForbidden, "peer is not trusted; complete pairing first")
	return "", "", "", false
}

func (s *Server) handlePairStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed; use POST")
		return
	}
	deviceID, fingerprint, _, ok := security.RequestPeerIdentity(r)
	if !ok {
		writeJSONError(w, http.StatusUnauthorized, "TLS client certificate required")
		return
	}
	name := strings.TrimSpace(r.Header.Get(HeaderDeviceName))
	if name == "" {
		name = "Unknown device"
	}

	if s.cfg.IsTrusted(deviceID, fingerprint) {
		writeJSON(w, http.StatusOK, map[string]any{"trusted": true, "pairing_required": false})
		return
	}

	if len(s.cfg.TrustedPeersList()) >= 1000 {
		writeJSONError(w, http.StatusTooManyRequests, "trusted peer store is full")
		return
	}

	pending, err := s.newPendingPairing(deviceID, fingerprint, name)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "could not create pairing request")
		return
	}

	handler := s.approval()
	if handler == nil {
		s.removePending(pending.id)
		writeJSONError(w, http.StatusForbidden, "pairing approval is not available on this device")
		return
	}

	go func() {
		accepted := false
		defer func() {
			if recovered := recover(); recovered != nil {
				accepted = false
			}
			select {
			case pending.decision <- accepted:
			default:
			}
		}()
		accepted = handler(ApprovalRequest{
			PeerName:    name,
			DeviceID:    deviceID,
			Fingerprint: security.PrettyFingerprint(fingerprint),
			PIN:         pending.pin,
			RemoteAddr:  r.RemoteAddr,
		})
	}()

	writeJSON(w, http.StatusAccepted, map[string]any{
		"trusted":          false,
		"pairing_required": true,
		"pairing_id":       pending.id,
	})
}

func (s *Server) handlePairVerify(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed; use POST")
		return
	}
	deviceID, fingerprint, _, ok := security.RequestPeerIdentity(r)
	if !ok {
		writeJSONError(w, http.StatusUnauthorized, "TLS client certificate required")
		return
	}

	var payload struct {
		PairingID string `json:"pairing_id"`
		PIN       string `json:"pin"`
	}
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxPairBody))
	if err := decoder.Decode(&payload); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid pairing request")
		return
	}
	payload.PairingID = strings.TrimSpace(payload.PairingID)
	payload.PIN = strings.TrimSpace(payload.PIN)
	if payload.PairingID == "" || payload.PIN == "" {
		writeJSONError(w, http.StatusBadRequest, "pairing_id and pin are required")
		return
	}

	pending := s.getPending(payload.PairingID)
	if pending == nil || pending.deviceID != deviceID || !security.EqualFingerprint(pending.fingerprint, fingerprint) {
		writeJSONError(w, http.StatusForbidden, "unknown or expired pairing request")
		return
	}
	if time.Since(pending.createdAt) > pairingTTL {
		s.removePending(pending.id)
		writeJSONError(w, http.StatusGone, "pairing request expired")
		return
	}

	if len(payload.PIN) != 4 || subtle.ConstantTimeCompare([]byte(payload.PIN), []byte(pending.pin)) != 1 {
		pending.mu.Lock()
		pending.attempts++
		exhausted := pending.attempts >= maxPairingTries
		pending.mu.Unlock()
		if exhausted {
			s.removePending(pending.id)
			writeJSONError(w, http.StatusForbidden, "too many invalid PIN attempts")
			return
		}
		writeJSONError(w, http.StatusForbidden, "invalid pairing PIN")
		return
	}

	timer := time.NewTimer(pairingWait)
	defer timer.Stop()

	accepted := false
	select {
	case accepted = <-pending.decision:
	case <-timer.C:
		s.removePending(pending.id)
		writeJSONError(w, http.StatusRequestTimeout, "pairing approval timed out")
		return
	case <-r.Context().Done():
		return
	}

	if !accepted {
		s.removePending(pending.id)
		writeJSONError(w, http.StatusForbidden, "pairing was rejected on the receiving device")
		return
	}

	if err := s.cfg.TrustPeer(config.TrustedPeer{
		DeviceID:    deviceID,
		Name:        pending.name,
		Fingerprint: fingerprint,
		ApprovedAt:  time.Now().UTC().Format(time.RFC3339),
	}); err != nil {
		writeJSONError(w, http.StatusInternalServerError, "could not save trusted peer")
		return
	}
	s.removePending(pending.id)
	writeJSON(w, http.StatusOK, map[string]any{"trusted": true})
}

func (s *Server) handlePairCancel(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed; use POST")
		return
	}
	deviceID, fingerprint, _, ok := security.RequestPeerIdentity(r)
	if !ok {
		writeJSONError(w, http.StatusUnauthorized, "TLS client certificate required")
		return
	}
	var payload struct {
		PairingID string `json:"pairing_id"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, maxPairBody)).Decode(&payload)
	if id := strings.TrimSpace(payload.PairingID); id != "" {
		if pending := s.getPending(id); pending != nil &&
			pending.deviceID == deviceID &&
			security.EqualFingerprint(pending.fingerprint, fingerprint) {
			s.removePending(id)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"canceled": true})
}

func (s *Server) newPendingPairing(deviceID, fingerprint, name string) (*pendingPairing, error) {
	idBytes := make([]byte, 16)
	if _, err := rand.Read(idBytes); err != nil {
		return nil, err
	}
	pinNumber, err := rand.Int(rand.Reader, big.NewInt(10000))
	if err != nil {
		return nil, err
	}
	pending := &pendingPairing{
		id:          hex.EncodeToString(idBytes),
		deviceID:    deviceID,
		fingerprint: fingerprint,
		name:        name,
		pin:         fmt.Sprintf("%04d", pinNumber.Int64()),
		createdAt:   time.Now(),
		decision:    make(chan bool, 1),
	}

	s.pairMu.Lock()
	defer s.pairMu.Unlock()
	if s.pending == nil {
		s.pending = make(map[string]*pendingPairing)
	}
	for id, existing := range s.pending {
		if time.Since(existing.createdAt) > pairingTTL {
			delete(s.pending, id)
		}
	}
	if len(s.pending) >= maxPendingPairing {
		return nil, errors.New("too many pending pairing requests")
	}
	s.pending[pending.id] = pending
	return pending, nil
}

func (s *Server) getPending(id string) *pendingPairing {
	s.pairMu.RLock()
	defer s.pairMu.RUnlock()
	return s.pending[id]
}

func (s *Server) removePending(id string) {
	s.pairMu.Lock()
	delete(s.pending, id)
	s.pairMu.Unlock()
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeJSONError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]any{"error": message})
}
