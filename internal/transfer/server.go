package transfer

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"flitzdrop/internal/discovery"
)

const (
	// UploadPath is the HTTP endpoint that receives files and directories.
	UploadPath = "/upload"
	// HeaderFilename carries the URL-escaped base name of the upload.
	HeaderFilename = "X-FlitzDrop-Filename"
	// HeaderKind identifies whether the upload is a file or a directory.
	HeaderKind = "X-FlitzDrop-Kind"
	// KindFile marks a single-file upload.
	KindFile = "file"
	// KindDirectory marks a streamed zip archive of a directory.
	KindDirectory = "directory"
)

// Server receives files and streamed directory archives over HTTP and saves
// them into the user's Downloads folder.
type Server struct {
	httpServer   *http.Server
	listener     net.Listener
	handler      http.Handler
	downloadsDir string
	mu           sync.RWMutex
	nickname     string
	port         int
}

// NewServer creates a transfer server that saves uploads to the current user's
// Downloads folder.
func NewServer() (*Server, error) {
	dir, err := DefaultDownloadsDir()
	if err != nil {
		return nil, err
	}
	return NewServerWithDownloads(dir)
}

// NewServerWithDownloads creates a transfer server that saves uploads to the
// specified directory. It is useful for custom download locations and tests.
func NewServerWithDownloads(downloadsDir string) (*Server, error) {
	downloadsDir = strings.TrimSpace(downloadsDir)
	if downloadsDir == "" {
		return nil, fmt.Errorf("downloads directory cannot be empty")
	}

	absDir, err := filepath.Abs(downloadsDir)
	if err != nil {
		return nil, fmt.Errorf("resolve downloads directory: %w", err)
	}
	if err := os.MkdirAll(absDir, 0o755); err != nil {
		return nil, fmt.Errorf("create downloads directory: %w", err)
	}

	mux := http.NewServeMux()
	server := &Server{
		handler:      mux,
		downloadsDir: absDir,
		nickname:     "FlitzDrop",
	}
	mux.HandleFunc(UploadPath, server.handleUpload)
	mux.HandleFunc(discovery.InfoPath, server.handleInfo)

	server.httpServer = &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 15 * time.Second,
	}
	return server, nil
}

// DefaultDownloadsDir returns the current user's Downloads directory.
func DefaultDownloadsDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("determine home directory: %w", err)
	}
	return filepath.Join(home, "Downloads"), nil
}

// Handler returns the HTTP handler used by the server.
func (s *Server) Handler() http.Handler {
	return s.handler
}

// DownloadsDir returns the absolute directory where uploads are saved.
func (s *Server) DownloadsDir() string {
	return s.downloadsDir
}

// SetNickname updates the nickname reported by the GET /info endpoint.
func (s *Server) SetNickname(nickname string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if trimmed := strings.TrimSpace(nickname); trimmed != "" {
		s.nickname = trimmed
	}
}

// Nickname returns the nickname reported by the GET /info endpoint.
func (s *Server) Nickname() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.nickname
}

// Port returns the listening port after Start has succeeded.
func (s *Server) Port() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.port
}

// Start binds the server on the standard FlitzDrop discovery port (falling
// back to a dynamically allocated local port if that port is unavailable) and
// begins serving requests in the background. It returns the selected port.
func (s *Server) Start() (int, error) {
	if s.listener != nil {
		return 0, errors.New("transfer server is already running")
	}

	// Bind explicitly on IPv4 0.0.0.0 so discovery over Wi-Fi works and
	// Windows Defender Firewall prompts for network access on first run.
	addr := net.JoinHostPort("0.0.0.0", strconv.Itoa(discovery.DefaultPort))
	listener, err := net.Listen("tcp4", addr)
	if err != nil {
		listener, err = net.Listen("tcp4", "0.0.0.0:0")
		if err != nil {
			return 0, fmt.Errorf("listen for incoming transfers: %w", err)
		}
	}
	tcpAddr, ok := listener.Addr().(*net.TCPAddr)
	if !ok {
		listener.Close()
		return 0, errors.New("unexpected listener address type")
	}

	s.mu.Lock()
	s.listener = listener
	s.port = tcpAddr.Port
	port := s.port
	s.mu.Unlock()

	go func() {
		// Serve only returns an error after shutdown or an unrecoverable
		// listener failure; the daemon lifecycle owns cleanup.
		_ = s.httpServer.Serve(listener)
	}()

	return port, nil
}

func (s *Server) handleInfo(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed; use GET", http.StatusMethodNotAllowed)
		return
	}

	s.mu.RLock()
	info := discovery.Info{Nickname: s.nickname, Port: s.port}
	s.mu.RUnlock()

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(false)
	_ = encoder.Encode(info)
}

// Shutdown gracefully stops the HTTP server.
func (s *Server) Shutdown(ctx context.Context) error {
	if s.httpServer == nil {
		return nil
	}
	err := s.httpServer.Shutdown(ctx)
	if err != nil {
		_ = s.httpServer.Close()
	}
	return err
}

func (s *Server) handleUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "method not allowed; use POST", http.StatusMethodNotAllowed)
		return
	}

	rawName := r.Header.Get(HeaderFilename)
	if decoded, err := url.PathUnescape(rawName); err == nil {
		rawName = decoded
	}
	name, err := sanitizeBaseName(rawName)
	if err != nil {
		http.Error(w, "invalid filename", http.StatusBadRequest)
		return
	}

	kind := strings.ToLower(strings.TrimSpace(r.Header.Get(HeaderKind)))
	if kind == "" {
		if strings.Contains(strings.ToLower(r.Header.Get("Content-Type")), "zip") {
			kind = KindDirectory
		} else {
			kind = KindFile
		}
	}

	switch kind {
	case KindFile:
		s.receiveFile(w, r, name)
	case KindDirectory:
		s.receiveDirectory(w, r, name)
	default:
		http.Error(w, "unsupported upload kind", http.StatusBadRequest)
	}
}

func (s *Server) receiveFile(w http.ResponseWriter, r *http.Request, name string) {
	file, finalPath, err := reserveUniqueFile(s.downloadsDir, name)
	if err != nil {
		http.Error(w, "could not create destination file", http.StatusInternalServerError)
		return
	}

	keep := false
	defer func() {
		if !keep {
			_ = os.Remove(finalPath)
		}
	}()

	if _, err := io.Copy(file, r.Body); err != nil {
		_ = file.Close()
		http.Error(w, "failed while receiving file", http.StatusInternalServerError)
		return
	}
	if err := file.Close(); err != nil {
		http.Error(w, "failed to finish saving file", http.StatusInternalServerError)
		return
	}
	keep = true

	savedName := filepath.Base(finalPath)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("X-FlitzDrop-Saved-As", url.PathEscape(savedName))
	w.WriteHeader(http.StatusCreated)
	_, _ = fmt.Fprintf(w, "Saved %q to Downloads.\n", savedName)
}

func (s *Server) receiveDirectory(w http.ResponseWriter, r *http.Request, rootName string) {
	tmpFile, err := os.CreateTemp(s.downloadsDir, ".flitzdrop-upload-*.zip")
	if err != nil {
		http.Error(w, "could not create temporary archive", http.StatusInternalServerError)
		return
	}
	tmpPath := tmpFile.Name()
	defer os.Remove(tmpPath)

	if _, err := io.Copy(tmpFile, r.Body); err != nil {
		_ = tmpFile.Close()
		http.Error(w, "failed while receiving directory archive", http.StatusInternalServerError)
		return
	}
	if err := tmpFile.Close(); err != nil {
		http.Error(w, "failed to finish receiving directory archive", http.StatusInternalServerError)
		return
	}

	savedName, err := extractArchive(tmpPath, s.downloadsDir, rootName)
	if err != nil {
		http.Error(w, "invalid or corrupted directory archive", http.StatusBadRequest)
		return
	}

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("X-FlitzDrop-Saved-As", url.PathEscape(savedName))
	w.WriteHeader(http.StatusCreated)
	_, _ = fmt.Fprintf(w, "Extracted %q to Downloads.\n", savedName)
}

func sanitizeBaseName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." {
		return "", errors.New("empty or relative filename")
	}
	if strings.ContainsAny(name, `/\`) || strings.ContainsRune(name, 0) {
		return "", errors.New("filename contains a path separator")
	}
	if strings.ContainsAny(name, "\r\n") {
		return "", errors.New("filename contains a newline")
	}
	return name, nil
}

func reserveUniqueFile(dir, name string) (*os.File, string, error) {
	base, ext := splitExtension(name)
	for index := 0; ; index++ {
		candidate := name
		if index > 0 {
			candidate = fmt.Sprintf("%s (%d)%s", base, index, ext)
		}
		fullPath := filepath.Join(dir, candidate)
		file, err := os.OpenFile(fullPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err == nil {
			return file, fullPath, nil
		}
		if !os.IsExist(err) {
			return nil, "", err
		}
	}
}

func reserveUniqueDir(parent, name string) (string, error) {
	for index := 0; ; index++ {
		candidate := name
		if index > 0 {
			candidate = fmt.Sprintf("%s (%d)", name, index)
		}
		fullPath := filepath.Join(parent, candidate)
		err := os.Mkdir(fullPath, 0o755)
		if err == nil {
			return fullPath, nil
		}
		if !os.IsExist(err) {
			return "", err
		}
	}
}

func splitExtension(name string) (string, string) {
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	if base == "" {
		return name, ""
	}
	return base, ext
}

func extractArchive(archivePath, parentDir, rootName string) (string, error) {
	reader, err := zip.OpenReader(archivePath)
	if err != nil {
		return "", fmt.Errorf("open zip archive: %w", err)
	}
	defer reader.Close()

	stripRoot := true
	for _, entry := range reader.File {
		cleaned, err := cleanArchivePath(entry.Name)
		if err != nil {
			return "", err
		}
		if cleaned == "" {
			continue
		}
		if cleaned != rootName && !strings.HasPrefix(cleaned, rootName+"/") {
			stripRoot = false
			break
		}
	}

	destDir, err := reserveUniqueDir(parentDir, rootName)
	if err != nil {
		return "", fmt.Errorf("create destination directory: %w", err)
	}
	keep := false
	defer func() {
		if !keep {
			_ = os.RemoveAll(destDir)
		}
	}()

	for _, entry := range reader.File {
		cleaned, err := cleanArchivePath(entry.Name)
		if err != nil {
			return "", err
		}
		if cleaned == "" {
			continue
		}

		relative := cleaned
		if stripRoot {
			if cleaned == rootName {
				continue
			}
			relative = strings.TrimPrefix(cleaned, rootName+"/")
			if relative == "" {
				continue
			}
		}

		mode := entry.Mode()
		if mode&os.ModeSymlink != 0 {
			return "", fmt.Errorf("archive entry %q is a symbolic link", entry.Name)
		}
		isDir := entry.FileInfo().IsDir() || strings.HasSuffix(entry.Name, "/")
		if !isDir && !mode.IsRegular() {
			return "", fmt.Errorf("archive entry %q has an unsupported file type", entry.Name)
		}

		target := filepath.Join(destDir, filepath.FromSlash(relative))
		if !isPathWithin(destDir, target) {
			return "", fmt.Errorf("archive entry %q escapes the destination", entry.Name)
		}

		if isDir {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return "", fmt.Errorf("create directory: %w", err)
			}
			continue
		}

		if err := extractZipFile(entry, target); err != nil {
			return "", err
		}
	}

	keep = true
	return filepath.Base(destDir), nil
}

func cleanArchivePath(raw string) (string, error) {
	raw = strings.ReplaceAll(raw, `\`, "/")
	if raw == "" {
		return "", nil
	}
	if strings.ContainsRune(raw, 0) {
		return "", errors.New("archive path contains a NUL byte")
	}
	if strings.HasPrefix(raw, "/") {
		return "", errors.New("archive path is absolute")
	}
	if len(raw) >= 2 && raw[1] == ':' {
		return "", errors.New("archive path contains a drive prefix")
	}

	cleaned := path.Clean(raw)
	if cleaned == "." {
		return "", nil
	}
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return "", errors.New("archive path traverses outside the destination")
	}
	if strings.Contains(cleaned, ":") {
		return "", errors.New("archive path contains a drive prefix")
	}
	return cleaned, nil
}

func isPathWithin(parent, target string) bool {
	relative, err := filepath.Rel(parent, target)
	if err != nil || relative == ".." || filepath.IsAbs(relative) {
		return false
	}
	return !strings.HasPrefix(relative, ".."+string(os.PathSeparator))
}

func extractZipFile(entry *zip.File, target string) error {
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return fmt.Errorf("create parent directory: %w", err)
	}

	source, err := entry.Open()
	if err != nil {
		return fmt.Errorf("open archive entry %q: %w", entry.Name, err)
	}

	destination, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		_ = source.Close()
		return fmt.Errorf("create extracted file: %w", err)
	}

	_, copyErr := io.Copy(destination, source)
	closeDestErr := destination.Close()
	closeSourceErr := source.Close()
	if copyErr != nil {
		return fmt.Errorf("extract %q: %w", entry.Name, copyErr)
	}
	if closeDestErr != nil {
		return fmt.Errorf("finish extracting %q: %w", entry.Name, closeDestErr)
	}
	if closeSourceErr != nil {
		return fmt.Errorf("close archive entry %q: %w", entry.Name, closeSourceErr)
	}
	return nil
}
