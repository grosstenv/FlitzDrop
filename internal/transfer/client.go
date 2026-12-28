package transfer

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/klauspost/compress/zstd"

	"flitzdrop/internal/discovery"
	"flitzdrop/internal/security"
)

const (
	maxUploadAttempts = 5
	retryDelay        = 150 * time.Millisecond
)

// Send transfers a local file or directory to the target peer. Directories are
// streamed as zstd-compressed zip archives and extracted by the receiver.
func Send(target discovery.Peer, localPath string) (string, error) {
	return SendWithOptions(target, localPath, Options{})
}

// SendWithOptions behaves like Send with progress and pairing options.
func SendWithOptions(target discovery.Peer, localPath string, options Options) (string, error) {
	info, err := os.Stat(localPath)
	if err != nil {
		return "", fmt.Errorf("access %q: %w", localPath, err)
	}

	switch {
	case info.IsDir():
		return SendDirectoryWithOptions(target, localPath, options)
	case info.Mode().IsRegular():
		return SendFileWithOptions(target, localPath, options)
	default:
		return "", fmt.Errorf("%q is not a regular file or directory", localPath)
	}
}

// SendFile streams a single file to the target peer over HTTPS.
func SendFile(target discovery.Peer, filePath string) (string, error) {
	return SendFileWithOptions(target, filePath, Options{})
}

// SendFileWithOptions streams a file with SHA-256 integrity verification,
// progress callbacks and automatic HTTP Range resume after interruptions.
func SendFileWithOptions(target discovery.Peer, filePath string, options Options) (string, error) {
	absPath, err := filepath.Abs(filePath)
	if err != nil {
		return "", fmt.Errorf("resolve file path: %w", err)
	}
	info, err := os.Stat(absPath)
	if err != nil {
		return "", fmt.Errorf("access %q: %w", filePath, err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("%q is not a regular file", filePath)
	}

	checksum, err := hashFile(absPath)
	if err != nil {
		return "", fmt.Errorf("checksum %q: %w", filePath, err)
	}
	transferID := resumableTransferID(checksum, info.Name(), info.Size())

	client, local, err := prepareClient(target, options)
	if err != nil {
		return "", err
	}
	defer client.CloseIdleConnections()

	endpoint, err := peerEndpoint(target, UploadPath)
	if err != nil {
		return "", err
	}

	ctx := options.Context
	if ctx == nil {
		ctx = context.Background()
	}
	tracker := newProgressTracker(info.Size(), "Sending "+info.Name(), options.Progress)

	var offset int64
	if existing, queryErr := queryUploadOffset(ctx, client, target, local, transferID); queryErr == nil && existing > 0 && existing < info.Size() {
		offset = existing
	}

	var lastErr error
	for attempt := 0; attempt < maxUploadAttempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		tracker.setPosition(offset)

		file, err := os.Open(absPath)
		if err != nil {
			return "", fmt.Errorf("open %q: %w", filePath, err)
		}
		section := io.NewSectionReader(file, offset, info.Size()-offset)
		var body io.Reader = section
		if info.Size() > 0 {
			body = &accountingReader{reader: section, onRead: func(n int) { tracker.add(int64(n)) }}
		}

		request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, body)
		if err != nil {
			_ = file.Close()
			return "", fmt.Errorf("create upload request: %w", err)
		}
		request.ContentLength = info.Size() - offset
		setUploadHeaders(request, info.Name(), KindFile, "application/octet-stream")
		request.Header.Set(HeaderDeviceName, local.name)
		request.Header.Set(HeaderChecksum, checksum)
		request.Header.Set(HeaderTransferID, transferID)
		if offset > 0 {
			request.Header.Set(HeaderOffset, strconv.FormatInt(offset, 10))
			request.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
			if info.Size() > 0 {
				request.Header.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", offset, info.Size()-1, info.Size()))
			}
		}

		response, doErr := client.Do(request)
		_ = file.Close()
		if doErr != nil {
			lastErr = fmt.Errorf("upload file to %s: %w", target.Name, doErr)
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			if resumed, queryErr := queryUploadOffset(ctx, client, target, local, transferID); queryErr == nil && resumed > offset && resumed < info.Size() {
				offset = resumed
			}
			sleepWithContext(ctx, retryDelay)
			continue
		}

		responseBody, readErr := io.ReadAll(io.LimitReader(response.Body, 1<<20))
		_ = response.Body.Close()
		if readErr != nil {
			lastErr = fmt.Errorf("read server response: %w", readErr)
			continue
		}

		if isPairingRequired(response) {
			return "", pairingRequiredError(target, responseBody)
		}

		switch response.StatusCode {
		case http.StatusCreated:
			if serverHash := strings.TrimSpace(response.Header.Get(HeaderChecksum)); serverHash != "" {
				if !security.EqualFingerprint(serverHash, checksum) {
					return "", fmt.Errorf("integrity check failed: server checksum %s does not match local SHA-256 %s", serverHash, checksum)
				}
			}
			tracker.complete()
			return parseUploadResponse(response, responseBody)

		case http.StatusAccepted:
			if next, ok := parseOffsetValue(response, responseBody); ok && next >= 0 && next <= info.Size() {
				if next == offset {
					next = queryOffsetBestEffort(ctx, client, target, local, transferID, offset)
				}
				offset = next
				lastErr = fmt.Errorf("upload incomplete at %d of %d bytes", offset, info.Size())
			} else {
				lastErr = errors.New("server accepted a partial upload without an offset")
			}
			sleepWithContext(ctx, retryDelay)
			continue

		case http.StatusConflict:
			if next, ok := parseOffsetValue(response, responseBody); ok && next >= 0 && next <= info.Size() && next != offset {
				offset = next
				lastErr = fmt.Errorf("server requested resume at offset %d", offset)
				continue
			}
			_, respErr := parseUploadResponse(response, responseBody)
			return "", respErr

		default:
			_, respErr := parseUploadResponse(response, responseBody)
			return "", respErr
		}
	}

	if lastErr == nil {
		lastErr = errors.New("upload did not complete")
	}
	return "", fmt.Errorf("upload file to %s failed after %d attempts: %w", target.Name, maxUploadAttempts, lastErr)
}

// SendDirectory streams a directory as a zstd-compressed zip archive without
// writing the archive to disk first. Entries retain the directory as root.
func SendDirectory(target discovery.Peer, dirPath string) (string, error) {
	return SendDirectoryWithOptions(target, dirPath, Options{})
}

// SendDirectoryWithOptions behaves like SendDirectory with progress options.
func SendDirectoryWithOptions(target discovery.Peer, dirPath string, options Options) (string, error) {
	absPath, err := filepath.Abs(dirPath)
	if err != nil {
		return "", fmt.Errorf("resolve directory path: %w", err)
	}
	info, err := os.Stat(absPath)
	if err != nil {
		return "", fmt.Errorf("access %q: %w", dirPath, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%q is not a directory", dirPath)
	}
	rootName := filepath.Base(absPath)
	if rootName == "" || rootName == "." || rootName == string(filepath.Separator) {
		return "", fmt.Errorf("cannot send filesystem root %q", dirPath)
	}
	total, err := totalBytesForPaths([]string{absPath})
	if err != nil {
		return "", err
	}
	return sendArchiveWithOptions(target, rootName, total, options, func(zipWriter *zip.Writer, tracker *progressTracker) error {
		return addDirectoryToZip(zipWriter, absPath, rootName, tracker)
	})
}

// SendPaths streams one or more files/folders as a single zstd-compressed zip
// archive. A single path behaves exactly like Send.
func SendPaths(target discovery.Peer, paths []string, options Options) (string, error) {
	if len(paths) == 0 {
		return "", errors.New("no paths to send")
	}
	if len(paths) == 1 {
		return SendWithOptions(target, paths[0], options)
	}

	absPaths := make([]string, 0, len(paths))
	for _, rawPath := range paths {
		absPath, err := filepath.Abs(rawPath)
		if err != nil {
			return "", fmt.Errorf("resolve path %q: %w", rawPath, err)
		}
		info, err := os.Stat(absPath)
		if err != nil {
			return "", fmt.Errorf("access %q: %w", rawPath, err)
		}
		if !info.IsDir() && !info.Mode().IsRegular() {
			return "", fmt.Errorf("%q is not a regular file or directory", rawPath)
		}
		absPaths = append(absPaths, absPath)
	}
	total, err := totalBytesForPaths(absPaths)
	if err != nil {
		return "", err
	}
	const rootName = "FlitzDrop Bundle"
	return sendArchiveWithOptions(target, rootName, total, options, func(zipWriter *zip.Writer, tracker *progressTracker) error {
		return addPathsToZip(zipWriter, rootName, absPaths, tracker)
	})
}

func sendArchiveWithOptions(
	target discovery.Peer,
	rootName string,
	total int64,
	options Options,
	build func(zipWriter *zip.Writer, tracker *progressTracker) error,
) (string, error) {
	endpoint, err := peerEndpoint(target, UploadPath)
	if err != nil {
		return "", err
	}
	client, local, err := prepareClient(target, options)
	if err != nil {
		return "", err
	}
	defer client.CloseIdleConnections()

	ctx := options.Context
	if ctx == nil {
		ctx = context.Background()
	}
	tracker := newProgressTracker(total, "Sending "+rootName, options.Progress)

	pipeReader, pipeWriter := io.Pipe()
	hasher := sha256.New()
	zstdWriter, err := zstd.NewWriter(pipeWriter, zstd.WithEncoderLevel(zstd.SpeedDefault), zstd.WithEncoderConcurrency(1))
	if err != nil {
		_ = pipeReader.Close()
		_ = pipeWriter.Close()
		return "", fmt.Errorf("initialize zstd encoder: %w", err)
	}
	zipWriter := zip.NewWriter(io.MultiWriter(hasher, zstdWriter))
	archiveDone := make(chan error, 1)

	go func() {
		archiveErr := build(zipWriter, tracker)
		if closeErr := zipWriter.Close(); archiveErr == nil {
			archiveErr = closeErr
		}
		if closeErr := zstdWriter.Close(); archiveErr == nil {
			archiveErr = closeErr
		}
		if archiveErr != nil {
			_ = pipeWriter.CloseWithError(archiveErr)
		} else {
			_ = pipeWriter.Close()
		}
		archiveDone <- archiveErr
	}()

	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, pipeReader)
	if err != nil {
		_ = pipeReader.CloseWithError(err)
		_ = pipeWriter.CloseWithError(err)
		<-archiveDone
		return "", fmt.Errorf("create upload request: %w", err)
	}
	request.ContentLength = -1
	setUploadHeaders(request, rootName, KindDirectory, "application/zip")
	request.Header.Set(HeaderDeviceName, local.name)
	request.Header.Set(HeaderEncoding, "zstd")
	request.Header.Set("Content-Encoding", "zstd")

	response, err := client.Do(request)
	if err != nil {
		_ = pipeReader.CloseWithError(err)
		_ = pipeWriter.CloseWithError(err)
		archiveErr := <-archiveDone
		if archiveErr != nil {
			return "", fmt.Errorf("archive %s: %w", rootName, archiveErr)
		}
		return "", fmt.Errorf("upload %s to %s: %w", rootName, target.Name, err)
	}

	body, readErr := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	_ = response.Body.Close()
	_ = pipeReader.CloseWithError(io.ErrClosedPipe)
	_ = pipeWriter.CloseWithError(io.ErrClosedPipe)
	archiveErr := <-archiveDone

	if archiveErr != nil {
		return "", fmt.Errorf("archive %s: %w", rootName, archiveErr)
	}
	if readErr != nil {
		return "", fmt.Errorf("read server response: %w", readErr)
	}
	if isPairingRequired(response) {
		return "", pairingRequiredError(target, body)
	}

	statusOK := response.StatusCode >= http.StatusOK && response.StatusCode < http.StatusMultipleChoices
	if statusOK {
		expectedHash := strings.TrimSpace(response.Header.Get(HeaderContentSHA256))
		actualHash := hex.EncodeToString(hasher.Sum(nil))
		if expectedHash == "" {
			return "", errors.New("integrity check failed: server did not return an archive checksum")
		}
		if !security.EqualFingerprint(expectedHash, actualHash) {
			return "", fmt.Errorf("integrity check failed: archive SHA-256 mismatch (local %s, server %s)", actualHash, expectedHash)
		}
		tracker.complete()
	}
	return parseUploadResponse(response, body)
}

func queryUploadOffset(ctx context.Context, client *http.Client, target discovery.Peer, local *localClient, transferID string) (int64, error) {
	endpoint, err := peerEndpoint(target, UploadPath)
	if err != nil {
		return 0, err
	}
	parsed, err := url.Parse(endpoint)
	if err != nil {
		return 0, err
	}
	query := parsed.Query()
	query.Set("transfer_id", transferID)
	parsed.RawQuery = query.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return 0, err
	}
	if local != nil {
		req.Header.Set(HeaderDeviceName, local.name)
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<10))
	if err != nil {
		return 0, err
	}
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("status query returned %s", resp.Status)
	}
	offset, ok := parseOffsetValue(resp, body)
	if !ok {
		return 0, errors.New("status query did not include an offset")
	}
	return offset, nil
}

func queryOffsetBestEffort(ctx context.Context, client *http.Client, target discovery.Peer, local *localClient, transferID string, fallback int64) int64 {
	if resumed, err := queryUploadOffset(ctx, client, target, local, transferID); err == nil && resumed >= 0 {
		return resumed
	}
	return fallback
}

func parseOffsetValue(response *http.Response, body []byte) (int64, bool) {
	if raw := strings.TrimSpace(response.Header.Get(HeaderOffset)); raw != "" {
		if value, err := strconv.ParseInt(raw, 10, 64); err == nil && value >= 0 {
			return value, true
		}
	}
	var payload struct {
		Offset *int64 `json:"offset"`
	}
	if json.Unmarshal(body, &payload) == nil && payload.Offset != nil && *payload.Offset >= 0 {
		return *payload.Offset, true
	}
	return 0, false
}

func resumableTransferID(checksum, name string, size int64) string {
	sum := sha256.Sum256([]byte(checksum + "|" + name + "|" + strconv.FormatInt(size, 10)))
	return hex.EncodeToString(sum[:16])
}

func hashFile(path string) (string, error) {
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

func sleepWithContext(ctx context.Context, delay time.Duration) {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	}
}

func uploadEndpoint(target discovery.Peer) (string, error) {
	return peerEndpoint(target, UploadPath)
}

func setUploadHeaders(request *http.Request, name, kind, contentType string) {
	request.Header.Set(HeaderFilename, url.PathEscape(name))
	request.Header.Set(HeaderKind, kind)
	request.Header.Set("Content-Type", contentType)
}

func parseUploadResponse(response *http.Response, body []byte) (string, error) {
	message := strings.TrimSpace(string(body))
	var payload struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(body, &payload) == nil && strings.TrimSpace(payload.Error) != "" {
		message = strings.TrimSpace(payload.Error)
	}
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		if message == "" {
			message = http.StatusText(response.StatusCode)
		}
		return "", fmt.Errorf("server returned %s: %s", response.Status, message)
	}
	if message == "" {
		return "Transfer complete.", nil
	}
	return message, nil
}

func totalBytesForPaths(paths []string) (int64, error) {
	var total int64
	for _, root := range paths {
		err := filepath.WalkDir(root, func(currentPath string, entry os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			info, err := entry.Info()
			if err != nil {
				return err
			}
			if info.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("symbolic links are not supported: %s", currentPath)
			}
			if entry.IsDir() {
				return nil
			}
			if !info.Mode().IsRegular() {
				return fmt.Errorf("unsupported file type: %s", currentPath)
			}
			total += info.Size()
			return nil
		})
		if err != nil {
			return 0, err
		}
	}
	return total, nil
}

func addDirectoryToZip(zipWriter *zip.Writer, rootPath, rootName string, tracker *progressTracker) error {
	return filepath.WalkDir(rootPath, func(currentPath string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		relative, err := filepath.Rel(rootPath, currentPath)
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("symbolic links are not supported: %s", currentPath)
		}
		if relative == "." {
			return addZipDirectory(zipWriter, rootName+"/", info)
		}
		name := rootName + "/" + filepath.ToSlash(relative)
		if entry.IsDir() {
			return addZipDirectory(zipWriter, name+"/", info)
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("unsupported file type: %s", currentPath)
		}
		return addFileToZip(zipWriter, name, currentPath, info, tracker)
	})
}

func addPathsToZip(zipWriter *zip.Writer, rootName string, paths []string, tracker *progressTracker) error {
	rootHeader := &zip.FileHeader{Name: rootName + "/", Method: zip.Store}
	rootHeader.SetMode(os.ModeDir | 0o755)
	rootHeader.Modified = time.Now()
	if _, err := zipWriter.CreateHeader(rootHeader); err != nil {
		return err
	}
	for _, absPath := range paths {
		baseName := filepath.Base(absPath)
		if baseName == "" || baseName == "." || baseName == string(filepath.Separator) {
			return fmt.Errorf("cannot archive filesystem root %q", absPath)
		}
		info, err := os.Lstat(absPath)
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("symbolic links are not supported: %s", absPath)
		}
		archiveRoot := rootName + "/" + baseName
		if info.IsDir() {
			if err := addZipDirectory(zipWriter, archiveRoot+"/", info); err != nil {
				return err
			}
			err := filepath.WalkDir(absPath, func(currentPath string, entry os.DirEntry, walkErr error) error {
				if walkErr != nil {
					return walkErr
				}
				relative, err := filepath.Rel(absPath, currentPath)
				if err != nil {
					return err
				}
				if relative == "." {
					return nil
				}
				entryInfo, err := entry.Info()
				if err != nil {
					return err
				}
				if entryInfo.Mode()&os.ModeSymlink != 0 {
					return fmt.Errorf("symbolic links are not supported: %s", currentPath)
				}
				name := archiveRoot + "/" + filepath.ToSlash(relative)
				if entry.IsDir() {
					return addZipDirectory(zipWriter, name+"/", entryInfo)
				}
				if !entryInfo.Mode().IsRegular() {
					return fmt.Errorf("unsupported file type: %s", currentPath)
				}
				return addFileToZip(zipWriter, name, currentPath, entryInfo, tracker)
			})
			if err != nil {
				return err
			}
			continue
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("unsupported file type: %s", absPath)
		}
		if err := addFileToZip(zipWriter, archiveRoot, absPath, info, tracker); err != nil {
			return err
		}
	}
	return nil
}

func addFileToZip(zipWriter *zip.Writer, name, currentPath string, info os.FileInfo, tracker *progressTracker) error {
	header, err := zip.FileInfoHeader(info)
	if err != nil {
		return err
	}
	header.Name = name
	header.Method = zip.Deflate

	writer, err := zipWriter.CreateHeader(header)
	if err != nil {
		return err
	}
	file, err := os.Open(currentPath)
	if err != nil {
		return err
	}
	reader := io.Reader(file)
	if tracker != nil {
		reader = &accountingReader{reader: file, onRead: func(n int) { tracker.add(int64(n)) }}
	}
	_, copyErr := io.Copy(writer, reader)
	closeErr := file.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}

func addZipDirectory(zipWriter *zip.Writer, name string, info os.FileInfo) error {
	header, err := zip.FileInfoHeader(info)
	if err != nil {
		return err
	}
	header.Name = name
	header.Method = zip.Store
	_, err = zipWriter.CreateHeader(header)
	return err
}
