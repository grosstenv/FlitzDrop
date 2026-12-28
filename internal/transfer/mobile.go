package transfer

import (
	"crypto/rand"
	"embed"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	// DropPagePath is the embedded mobile web dropzone page.
	DropPagePath = "/drop"
	// DropUploadPath receives raw file bodies from the mobile dropzone.
	DropUploadPath = "/drop/upload"

	// DefaultDropTokenTTL is how long a QR mobile session stays valid.
	DefaultDropTokenTTL = 15 * time.Minute
	maxDropTokens       = 32
)

//go:embed static/drop.html
var dropPageFS embed.FS

var dropPageHTML = mustReadDropPage()

func mustReadDropPage() []byte {
	data, err := dropPageFS.ReadFile("static/drop.html")
	if err != nil {
		panic("read embedded mobile drop page: " + err.Error())
	}
	return data
}

// CreateDropToken creates a temporary session token for the mobile dropzone.
// The token can be used for multiple uploads until it expires or is revoked.
func (s *Server) CreateDropToken(ttl time.Duration) (string, error) {
	if ttl <= 0 {
		ttl = DefaultDropTokenTTL
	}
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate mobile drop token: %w", err)
	}
	token := hex.EncodeToString(raw)
	expires := time.Now().Add(ttl)

	s.dropMu.Lock()
	defer s.dropMu.Unlock()
	if s.dropTokens == nil {
		s.dropTokens = make(map[string]time.Time)
	}
	now := time.Now()
	for existing, expiry := range s.dropTokens {
		if !now.Before(expiry) {
			delete(s.dropTokens, existing)
		}
	}
	if len(s.dropTokens) >= maxDropTokens {
		// Evict the token closest to expiry to keep memory bounded.
		var oldestKey string
		var oldestExpiry time.Time
		for existing, expiry := range s.dropTokens {
			if oldestKey == "" || expiry.Before(oldestExpiry) {
				oldestKey, oldestExpiry = existing, expiry
			}
		}
		delete(s.dropTokens, oldestKey)
	}
	s.dropTokens[token] = expires
	return token, nil
}

// RevokeDropToken invalidates a mobile dropzone token immediately.
func (s *Server) RevokeDropToken(token string) {
	s.dropMu.Lock()
	delete(s.dropTokens, strings.TrimSpace(token))
	s.dropMu.Unlock()
}

func (s *Server) validDropToken(raw string) bool {
	token := strings.TrimSpace(raw)
	if token == "" {
		return false
	}
	s.dropMu.RLock()
	expires, ok := s.dropTokens[token]
	s.dropMu.RUnlock()
	if !ok {
		return false
	}
	if !time.Now().Before(expires) {
		s.dropMu.Lock()
		delete(s.dropTokens, token)
		s.dropMu.Unlock()
		return false
	}
	return true
}

func (s *Server) handleDropPage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !s.validDropToken(r.URL.Query().Get("token")) {
		http.Error(w, "invalid or expired mobile transfer token", http.StatusForbidden)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	_, _ = w.Write(dropPageHTML)
}

func (s *Server) handleDropUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed; use POST")
		return
	}
	if !s.validDropToken(r.URL.Query().Get("token")) {
		writeJSONError(w, http.StatusForbidden, "invalid or expired mobile transfer token")
		return
	}

	rawName := r.URL.Query().Get("name")
	if rawName == "" {
		rawName = r.Header.Get(HeaderFilename)
	}
	if decoded, err := url.PathUnescape(rawName); err == nil {
		rawName = decoded
	}
	name, err := sanitizeBaseName(rawName)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid filename")
		return
	}
	if r.ContentLength == 0 {
		writeJSONError(w, http.StatusBadRequest, "empty upload")
		return
	}

	file, finalPath, err := reserveUniqueFile(s.downloadsDir, name)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "could not create destination file")
		return
	}
	keep := false
	defer func() {
		if !keep {
			_ = os.Remove(finalPath)
		}
	}()

	written, copyErr := io.Copy(file, r.Body)
	closeErr := file.Close()
	if copyErr != nil || closeErr != nil {
		writeJSONError(w, http.StatusInternalServerError, "failed while receiving file")
		return
	}
	if written == 0 {
		writeJSONError(w, http.StatusBadRequest, "empty upload")
		return
	}
	keep = true
	savedName := filepath.Base(finalPath)
	writeJSON(w, http.StatusCreated, map[string]any{
		"saved_as": savedName,
		"size":     written,
	})
}

// RegisterMobileDropHandlers wires the mobile dropzone routes into the server.
// It is called by the server constructor; kept separate for readability.
func (s *Server) registerMobileRoutes() {
	if s.mux == nil {
		return
	}
	s.mux.HandleFunc(DropPagePath, s.handleDropPage)
	s.mux.HandleFunc(DropUploadPath, s.handleDropUpload)
}
