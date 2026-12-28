package transfer

import (
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/klauspost/compress/zstd"

	"flitzdrop/internal/security"
)

const (
	maxTransferIDLen  = 96
	maxUploadErrorLen = 512
)

// SetProgressHandler registers a callback for incoming transfer progress.
func (s *Server) SetProgressHandler(handler func(Progress)) {
	s.progressMu.Lock()
	s.progressHandler = handler
	s.progressMu.Unlock()
}

func (s *Server) emitProgress(progress Progress) {
	s.progressMu.RLock()
	handler := s.progressHandler
	s.progressMu.RUnlock()
	if handler != nil {
		handler(progress)
	}
}

func (s *Server) handleUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		if _, _, _, ok := s.ensureTrusted(w, r); !ok {
			return
		}
		s.handleUploadStatus(w, r)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, POST")
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed; use POST or GET")
		return
	}
	if _, _, _, ok := s.ensureTrusted(w, r); !ok {
		return
	}

	rawName := r.Header.Get(HeaderFilename)
	if decoded, err := url.PathUnescape(rawName); err == nil {
		rawName = decoded
	}
	name, err := sanitizeBaseName(rawName)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid filename")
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
		writeJSONError(w, http.StatusBadRequest, "unsupported upload kind")
	}
}

func (s *Server) handleUploadStatus(w http.ResponseWriter, r *http.Request) {
	id, err := sanitizeTransferID(r.URL.Query().Get("transfer_id"))
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid transfer_id")
		return
	}
	var offset int64
	exists := false
	if info, err := os.Stat(s.partialPath(id)); err == nil {
		offset = info.Size()
		exists = true
	} else if !errors.Is(err, os.ErrNotExist) {
		writeJSONError(w, http.StatusInternalServerError, "could not inspect partial upload")
		return
	}
	w.Header().Set(HeaderOffset, strconv.FormatInt(offset, 10))
	writeJSON(w, http.StatusOK, map[string]any{"offset": offset, "exists": exists})
}

func (s *Server) receiveFile(w http.ResponseWriter, r *http.Request, name string) {
	rawID := strings.TrimSpace(r.Header.Get(HeaderTransferID))
	if rawID == "" {
		s.receiveFileDirect(w, r, name)
		return
	}
	transferID, err := sanitizeTransferID(rawID)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid transfer id")
		return
	}

	unlock := s.lockUpload(transferID)
	defer unlock()

	offset, total, _, err := parseUploadRange(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if total <= 0 && r.ContentLength >= 0 {
		total = offset + r.ContentLength
	}
	if total > 0 && offset > total {
		writeJSONError(w, http.StatusBadRequest, "upload offset exceeds total size")
		return
	}

	partialPath := s.partialPath(transferID)
	var file *os.File
	if offset == 0 {
		file, err = os.OpenFile(partialPath, os.O_CREATE|os.O_RDWR|os.O_TRUNC, 0o644)
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, "could not create partial upload file")
			return
		}
	} else {
		info, statErr := os.Stat(partialPath)
		if statErr != nil {
			if errors.Is(statErr, os.ErrNotExist) {
				writeOffsetConflict(w, 0, "no partial upload to resume from this offset")
				return
			}
			writeJSONError(w, http.StatusInternalServerError, "could not inspect partial upload")
			return
		}
		if info.Size() != offset {
			writeOffsetConflict(w, info.Size(), "upload offset does not match the saved partial size")
			return
		}
		file, err = os.OpenFile(partialPath, os.O_RDWR, 0o644)
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, "could not open partial upload")
			return
		}
		if _, err := file.Seek(offset, io.SeekStart); err != nil {
			_ = file.Close()
			writeJSONError(w, http.StatusInternalServerError, "could not seek partial upload")
			return
		}
	}

	var tracker *progressTracker
	if total > 0 {
		tracker = newProgressTracker(total, "Receiving "+name, s.emitProgress)
		tracker.setPosition(offset)
	}
	reader := io.Reader(r.Body)
	if tracker != nil {
		reader = &accountingReader{reader: r.Body, onRead: func(n int) { tracker.add(int64(n)) }}
	}

	written, copyErr := io.Copy(file, reader)
	closeErr := file.Close()
	newSize := offset + written
	if copyErr != nil || closeErr != nil {
		// Keep the partial file on disk so the sender can resume with Range.
		if newSize == 0 {
			_ = os.Remove(partialPath)
		}
		writeJSONError(w, http.StatusInternalServerError, "upload interrupted; partial saved for resume")
		return
	}
	if total > 0 && newSize < total {
		w.Header().Set(HeaderOffset, strconv.FormatInt(newSize, 10))
		writeJSON(w, http.StatusAccepted, map[string]any{"offset": newSize, "partial": true})
		return
	}
	if total > 0 && newSize > total {
		_ = os.Remove(partialPath)
		writeJSONError(w, http.StatusBadRequest, "upload exceeded declared total size")
		return
	}

	actualChecksum, err := fileSHA256(partialPath)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "could not verify uploaded file")
		return
	}
	if expected := strings.TrimSpace(r.Header.Get(HeaderChecksum)); expected != "" {
		if !security.EqualFingerprint(expected, actualChecksum) {
			_ = os.Remove(partialPath)
			writeJSONError(w, http.StatusUnprocessableEntity, "SHA-256 checksum mismatch")
			return
		}
	}

	savedName, err := finalizePartial(partialPath, s.downloadsDir, name)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "could not finalize uploaded file")
		return
	}
	if tracker != nil {
		tracker.complete()
	}
	writeSavedFileResponse(w, savedName, actualChecksum, newSize)
}

func (s *Server) receiveFileDirect(w http.ResponseWriter, r *http.Request, name string) {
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

	hasher := sha256.New()
	_, copyErr := io.Copy(io.MultiWriter(file, hasher), r.Body)
	closeErr := file.Close()
	if copyErr != nil || closeErr != nil {
		writeJSONError(w, http.StatusInternalServerError, "failed while receiving file")
		return
	}

	actualChecksum := hex.EncodeToString(hasher.Sum(nil))
	if expected := strings.TrimSpace(r.Header.Get(HeaderChecksum)); expected != "" {
		if !security.EqualFingerprint(expected, actualChecksum) {
			writeJSONError(w, http.StatusUnprocessableEntity, "SHA-256 checksum mismatch")
			return
		}
	}
	keep = true
	info, _ := os.Stat(finalPath)
	var size int64
	if info != nil {
		size = info.Size()
	}
	writeSavedFileResponse(w, filepath.Base(finalPath), actualChecksum, size)
}

func writeSavedFileResponse(w http.ResponseWriter, savedName, checksum string, size int64) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set(HeaderSavedAs, url.PathEscape(savedName))
	w.Header().Set(HeaderChecksum, checksum)
	w.Header().Set(HeaderOffset, strconv.FormatInt(size, 10))
	w.WriteHeader(http.StatusCreated)
	_, _ = fmt.Fprintf(w, "Saved %q to Downloads.\n", savedName)
}

func (s *Server) receiveDirectory(w http.ResponseWriter, r *http.Request, rootName string) {
	encoding := strings.ToLower(strings.TrimSpace(r.Header.Get(HeaderEncoding)))
	if encoding == "" {
		encoding = strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Encoding")))
	}

	var body io.Reader = r.Body
	var closeDecoder func()
	switch encoding {
	case "", "identity":
	case "zstd":
		decoder, err := zstd.NewReader(r.Body, zstd.WithDecoderConcurrency(1))
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, "could not initialize zstd decoder")
			return
		}
		body = decoder
		closeDecoder = decoder.Close
	case "gzip":
		decoder, err := gzip.NewReader(r.Body)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, "invalid gzip archive")
			return
		}
		body = decoder
		closeDecoder = func() { _ = decoder.Close() }
	default:
		writeJSONError(w, http.StatusUnsupportedMediaType, "unsupported content encoding")
		return
	}
	if closeDecoder != nil {
		defer closeDecoder()
	}

	tmpFile, err := os.CreateTemp(s.downloadsDir, ".flitzdrop-upload-*.zip")
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "could not create temporary archive")
		return
	}
	tmpPath := tmpFile.Name()
	defer os.Remove(tmpPath)

	hasher := sha256.New()
	_, copyErr := io.Copy(tmpFile, io.TeeReader(body, hasher))
	closeErr := tmpFile.Close()
	if copyErr != nil || closeErr != nil {
		writeJSONError(w, http.StatusBadRequest, "failed while receiving directory archive")
		return
	}

	savedName, err := extractArchive(tmpPath, s.downloadsDir, rootName)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid or corrupted directory archive")
		return
	}

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set(HeaderSavedAs, url.PathEscape(savedName))
	w.Header().Set(HeaderContentSHA256, hex.EncodeToString(hasher.Sum(nil)))
	w.WriteHeader(http.StatusCreated)
	_, _ = fmt.Fprintf(w, "Extracted %q to Downloads.\n", savedName)
}

func writeOffsetConflict(w http.ResponseWriter, offset int64, message string) {
	w.Header().Set(HeaderOffset, strconv.FormatInt(offset, 10))
	writeJSON(w, http.StatusConflict, map[string]any{"error": message, "offset": offset})
}

func (s *Server) lockUpload(id string) func() {
	s.uploadMu.Lock()
	if s.uploadLocks == nil {
		s.uploadLocks = make(map[string]*sync.Mutex)
	}
	lock := s.uploadLocks[id]
	if lock == nil {
		lock = &sync.Mutex{}
		s.uploadLocks[id] = lock
	}
	s.uploadMu.Unlock()
	lock.Lock()
	return lock.Unlock
}

func (s *Server) partialPath(id string) string {
	return filepath.Join(s.downloadsDir, ".flitzdrop-part-"+id)
}

func sanitizeTransferID(raw string) (string, error) {
	id := strings.TrimSpace(raw)
	if id == "" || len(id) > maxTransferIDLen {
		return "", errors.New("invalid transfer id")
	}
	for _, char := range id {
		if (char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') ||
			(char >= '0' && char <= '9') || char == '-' || char == '_' {
			continue
		}
		return "", errors.New("invalid transfer id")
	}
	return id, nil
}

func parseUploadRange(r *http.Request) (offset, total int64, hasRange bool, err error) {
	if raw := strings.TrimSpace(r.Header.Get("Content-Range")); raw != "" {
		lower := strings.ToLower(raw)
		if !strings.HasPrefix(lower, "bytes ") {
			return 0, 0, false, errors.New("unsupported Content-Range unit")
		}
		rest := strings.TrimSpace(raw[len("bytes "):])
		rangePart, totalPart, found := strings.Cut(rest, "/")
		if !found {
			return 0, 0, false, errors.New("invalid Content-Range header")
		}
		startPart, endPart, found := strings.Cut(strings.TrimSpace(rangePart), "-")
		if !found {
			return 0, 0, false, errors.New("invalid Content-Range header")
		}
		start, parseErr := strconv.ParseInt(strings.TrimSpace(startPart), 10, 64)
		if parseErr != nil || start < 0 {
			return 0, 0, false, errors.New("invalid Content-Range start")
		}
		end, parseErr := strconv.ParseInt(strings.TrimSpace(endPart), 10, 64)
		if parseErr != nil || end < start {
			return 0, 0, false, errors.New("invalid Content-Range end")
		}
		totalPart = strings.TrimSpace(totalPart)
		if totalPart != "" && totalPart != "*" {
			parsedTotal, totalErr := strconv.ParseInt(totalPart, 10, 64)
			if totalErr != nil || parsedTotal <= 0 || end >= parsedTotal {
				return 0, 0, false, errors.New("invalid Content-Range total")
			}
			total = parsedTotal
		}
		return start, total, true, nil
	}
	if raw := strings.TrimSpace(r.Header.Get("Range")); raw != "" {
		lower := strings.ToLower(raw)
		if !strings.HasPrefix(lower, "bytes=") {
			return 0, 0, false, errors.New("unsupported Range unit")
		}
		value := strings.TrimSpace(raw[len("bytes="):])
		if strings.Contains(value, ",") {
			return 0, 0, false, errors.New("multiple ranges are not supported")
		}
		startPart, endPart, found := strings.Cut(value, "-")
		if !found {
			return 0, 0, false, errors.New("invalid Range header")
		}
		start, parseErr := strconv.ParseInt(strings.TrimSpace(startPart), 10, 64)
		if parseErr != nil || start < 0 {
			return 0, 0, false, errors.New("invalid Range start")
		}
		if endText := strings.TrimSpace(endPart); endText != "" {
			end, endErr := strconv.ParseInt(endText, 10, 64)
			if endErr != nil || end < start {
				return 0, 0, false, errors.New("invalid Range end")
			}
		}
		return start, 0, true, nil
	}
	if raw := strings.TrimSpace(r.Header.Get(HeaderOffset)); raw != "" {
		start, parseErr := strconv.ParseInt(raw, 10, 64)
		if parseErr != nil || start < 0 {
			return 0, 0, false, errors.New("invalid upload offset")
		}
		return start, 0, true, nil
	}
	return 0, 0, false, nil
}

func fileSHA256(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hasher := sha256.New()
	if _, err := io.Copy(hasher, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}

func finalizePartial(partialPath, dir, name string) (string, error) {
	base, ext := splitExtension(name)
	for index := 0; ; index++ {
		candidate := name
		if index > 0 {
			candidate = fmt.Sprintf("%s (%d)%s", base, index, ext)
		}
		fullPath := filepath.Join(dir, candidate)
		err := os.Link(partialPath, fullPath)
		if err == nil {
			_ = os.Remove(partialPath)
			return filepath.Base(fullPath), nil
		}
		if os.IsExist(err) {
			continue
		}
		break
	}

	// Hard links may be unsupported on some filesystems; fall back to a safe
	// copy into a freshly reserved destination.
	destination, finalPath, err := reserveUniqueFile(dir, name)
	if err != nil {
		return "", err
	}
	source, err := os.Open(partialPath)
	if err != nil {
		_ = destination.Close()
		_ = os.Remove(finalPath)
		return "", err
	}
	_, copyErr := io.Copy(destination, source)
	_ = source.Close()
	closeErr := destination.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(finalPath)
		return "", errors.New("copy partial upload to destination")
	}
	_ = os.Remove(partialPath)
	return filepath.Base(finalPath), nil
}
