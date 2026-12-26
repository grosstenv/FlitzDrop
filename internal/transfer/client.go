package transfer

import (
	"archive/zip"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"flitzdrop/internal/discovery"
)

var uploadClient = &http.Client{}

// Send transfers a local file or directory to the target peer. Directories are
// streamed as zip archives and extracted by the receiver.
func Send(target discovery.Peer, localPath string) (string, error) {
	info, err := os.Stat(localPath)
	if err != nil {
		return "", fmt.Errorf("access %q: %w", localPath, err)
	}

	switch {
	case info.IsDir():
		return SendDirectory(target, localPath)
	case info.Mode().IsRegular():
		return SendFile(target, localPath)
	default:
		return "", fmt.Errorf("%q is not a regular file or directory", localPath)
	}
}

// SendFile streams a single file to the target peer over HTTP.
func SendFile(target discovery.Peer, filePath string) (string, error) {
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

	endpoint, err := uploadEndpoint(target)
	if err != nil {
		return "", err
	}

	file, err := os.Open(absPath)
	if err != nil {
		return "", fmt.Errorf("open %q: %w", filePath, err)
	}
	defer file.Close()

	request, err := http.NewRequest(http.MethodPost, endpoint, file)
	if err != nil {
		return "", fmt.Errorf("create upload request: %w", err)
	}
	request.ContentLength = info.Size()
	setUploadHeaders(request, info.Name(), KindFile, "application/octet-stream")

	response, err := uploadClient.Do(request)
	if err != nil {
		return "", fmt.Errorf("upload file to %s: %w", target.Name, err)
	}
	defer response.Body.Close()

	body, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return "", fmt.Errorf("read server response: %w", err)
	}
	return parseUploadResponse(response, body)
}

// SendDirectory streams a directory as a zip archive without writing the
// archive to disk first. Entries retain the directory as their root folder.
func SendDirectory(target discovery.Peer, dirPath string) (string, error) {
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

	endpoint, err := uploadEndpoint(target)
	if err != nil {
		return "", err
	}

	reader, writer := io.Pipe()
	zipWriter := zip.NewWriter(writer)
	zipDone := make(chan error, 1)

	go func() {
		archiveErr := addDirectoryToZip(zipWriter, absPath, rootName)
		if closeErr := zipWriter.Close(); archiveErr == nil {
			archiveErr = closeErr
		}
		_ = writer.CloseWithError(archiveErr)
		zipDone <- archiveErr
	}()

	request, err := http.NewRequest(http.MethodPost, endpoint, reader)
	if err != nil {
		_ = reader.CloseWithError(err)
		_ = writer.CloseWithError(err)
		<-zipDone
		return "", fmt.Errorf("create upload request: %w", err)
	}
	request.ContentLength = -1
	setUploadHeaders(request, rootName, KindDirectory, "application/zip")

	response, err := uploadClient.Do(request)
	if err != nil {
		_ = reader.CloseWithError(err)
		_ = writer.CloseWithError(err)
		zipErr := <-zipDone
		if zipErr != nil {
			return "", fmt.Errorf("archive directory: %w", zipErr)
		}
		return "", fmt.Errorf("upload directory to %s: %w", target.Name, err)
	}

	body, readErr := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	_ = response.Body.Close()
	_ = reader.CloseWithError(io.ErrClosedPipe)
	_ = writer.CloseWithError(io.ErrClosedPipe)
	zipErr := <-zipDone

	if zipErr != nil {
		return "", fmt.Errorf("archive directory: %w", zipErr)
	}
	if readErr != nil {
		return "", fmt.Errorf("read server response: %w", readErr)
	}
	return parseUploadResponse(response, body)
}

func uploadEndpoint(target discovery.Peer) (string, error) {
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
		Scheme: "http",
		Host:   net.JoinHostPort(ip, strconv.Itoa(target.Port)),
		Path:   UploadPath,
	}
	return endpoint.String(), nil
}

func setUploadHeaders(request *http.Request, name, kind, contentType string) {
	request.Header.Set(HeaderFilename, url.PathEscape(name))
	request.Header.Set(HeaderKind, kind)
	request.Header.Set("Content-Type", contentType)
}

func parseUploadResponse(response *http.Response, body []byte) (string, error) {
	message := strings.TrimSpace(string(body))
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

func addDirectoryToZip(zipWriter *zip.Writer, rootPath, rootName string) error {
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
		_, copyErr := io.Copy(writer, file)
		closeErr := file.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		return nil
	})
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
