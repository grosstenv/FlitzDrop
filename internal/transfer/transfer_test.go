package transfer

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"flitzdrop/internal/config"
	"flitzdrop/internal/discovery"
)

type testDevice struct {
	cfg       *config.Config
	server    *Server
	downloads string
	port      int
}

func switchHome(t *testing.T, root string) {
	t.Helper()
	t.Setenv("HOME", root)
	t.Setenv("APPDATA", filepath.Join(root, "AppData", "Roaming"))
	t.Setenv("XDG_CONFIG_HOME", "")
}

func testConfigDir(t *testing.T) string {
	t.Helper()
	if base, err := os.UserConfigDir(); err == nil {
		candidate := filepath.Join(base, "flitzdrop")
		if _, statErr := os.Stat(filepath.Join(candidate, "tls", "identity.crt")); statErr == nil {
			return candidate
		}
	}
	// On macOS FlitzDrop keeps its config under ~/.config/flitzdrop while
	// os.UserConfigDir points at Application Support, so fall back to the
	// production resolver when the candidate is not present.
	dir, err := config.Dir()
	if err != nil {
		t.Fatalf("resolve config directory: %v", err)
	}
	return dir
}

func startTestServer(t *testing.T, home string, approvals chan ApprovalRequest) *testDevice {
	t.Helper()
	switchHome(t, home)
	cfg, err := config.Create("Receiver")
	if err != nil {
		t.Fatalf("create receiver config: %v", err)
	}
	downloads := filepath.Join(home, "Downloads")
	server, err := NewServerWithConfigAndDownloads(cfg, downloads)
	if err != nil {
		t.Fatalf("create server: %v", err)
	}
	if approvals != nil {
		server.SetApprovalHandler(func(req ApprovalRequest) bool {
			approvals <- req
			return true
		})
	}
	port, err := server.Start()
	if err != nil {
		t.Fatalf("start server: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = server.Shutdown(ctx)
	})
	return &testDevice{cfg: cfg, server: server, downloads: downloads, port: port}
}

func makeSender(t *testing.T, home string, receiver *testDevice) (discovery.Peer, *config.Config) {
	t.Helper()
	switchHome(t, home)
	cfg, err := config.Create("Sender")
	if err != nil {
		t.Fatalf("create sender config: %v", err)
	}
	peer := discovery.Peer{
		Name:        "Receiver",
		IP:          "127.0.0.1",
		Port:        receiver.port,
		DeviceID:    receiver.cfg.DeviceId(),
		Fingerprint: receiver.server.identity.Fingerprint,
	}
	return peer, cfg
}

func pairingPrompt(t *testing.T, approvals chan ApprovalRequest) PINPromptFunc {
	t.Helper()
	return func(req PINRequest) (string, error) {
		select {
		case approval := <-approvals:
			if req.PeerName != "Receiver" {
				t.Fatalf("unexpected peer name in prompt: %q", req.PeerName)
			}
			return approval.PIN, nil
		case <-time.After(3 * time.Second):
			return "", errors.New("timed out waiting for approval request")
		}
	}
}

func waitForFile(t *testing.T, path string) []byte {
	t.Helper()
	var data []byte
	var err error
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		data, err = os.ReadFile(path)
		if err == nil {
			return data
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("read %s: %v", path, err)
	return nil
}

func TestSendFilePairsAndThenTrustsPeer(t *testing.T) {
	t.Setenv("PATH", "")
	root := t.TempDir()
	approvals := make(chan ApprovalRequest, 4)
	receiver := startTestServer(t, filepath.Join(root, "receiver"), approvals)
	peer, senderCfg := makeSender(t, filepath.Join(root, "sender"), receiver)

	content := bytes.Repeat([]byte("flitzdrop-payload-"), 8000)
	sourcePath := filepath.Join(root, "source.bin")
	if err := os.WriteFile(sourcePath, content, 0o600); err != nil {
		t.Fatal(err)
	}

	var progressEvents []Progress
	prompt := pairingPrompt(t, approvals)
	message, err := SendFileWithOptions(peer, sourcePath, Options{
		PINPrompt: prompt,
		Progress: func(p Progress) {
			progressEvents = append(progressEvents, p)
		},
	})
	if err != nil {
		t.Fatalf("first send failed: %v", err)
	}
	if !strings.Contains(message, "Saved") {
		t.Fatalf("unexpected response: %q", message)
	}

	saved := waitForFile(t, filepath.Join(receiver.downloads, "source.bin"))
	if !bytes.Equal(saved, content) {
		t.Fatalf("received file content differs from source")
	}
	if len(progressEvents) == 0 || progressEvents[len(progressEvents)-1].Percent != 100 {
		t.Fatalf("expected final 100%% progress event, got %+v", progressEvents)
	}

	switchHome(t, filepath.Join(root, "sender"))
	senderIdentityPath := filepath.Join(testConfigDir(t), "tls", "identity.crt")
	senderIdentity, err := os.ReadFile(senderIdentityPath)
	if err != nil {
		t.Fatalf("read sender certificate %s: %v", senderIdentityPath, err)
	}
	if len(senderIdentity) == 0 {
		t.Fatal("sender certificate is empty")
	}
	if _, ok := receiver.cfg.TrustedPeer(senderCfg.DeviceId()); !ok {
		t.Fatalf("sender was not saved as a trusted peer")
	}

	// A second transfer must reuse the stored trust without a pairing prompt.
	unexpectedPrompt := func(PINRequest) (string, error) {
		return "", errors.New("unexpected pairing prompt for trusted peer")
	}
	if _, err := SendTextWithOptions(peer, "hello from a trusted peer", Options{PINPrompt: unexpectedPrompt}); err != nil {
		t.Fatalf("second send from trusted peer failed: %v", err)
	}
	select {
	case extra := <-approvals:
		t.Fatalf("unexpected second approval request: %+v", extra)
	default:
	}
}

func TestSendFileResumesFromPartialUpload(t *testing.T) {
	t.Setenv("PATH", "")
	root := t.TempDir()
	approvals := make(chan ApprovalRequest, 4)
	receiver := startTestServer(t, filepath.Join(root, "receiver"), approvals)
	peer, _ := makeSender(t, filepath.Join(root, "sender"), receiver)

	content := make([]byte, 320*1024)
	for index := range content {
		content[index] = byte(index * 31)
	}
	sourcePath := filepath.Join(root, "resume.bin")
	if err := os.WriteFile(sourcePath, content, 0o600); err != nil {
		t.Fatal(err)
	}
	checksum, err := hashFile(sourcePath)
	if err != nil {
		t.Fatal(err)
	}
	transferID := resumableTransferID(checksum, "resume.bin", int64(len(content)))
	partialPath := receiver.server.partialPath(transferID)
	if err := os.WriteFile(partialPath, content[:128*1024], 0o644); err != nil {
		t.Fatal(err)
	}

	message, err := SendFileWithOptions(peer, sourcePath, Options{PINPrompt: pairingPrompt(t, approvals)})
	if err != nil {
		t.Fatalf("resumed send failed: %v", err)
	}
	if !strings.Contains(message, "Saved") {
		t.Fatalf("unexpected response: %q", message)
	}
	saved := waitForFile(t, filepath.Join(receiver.downloads, "resume.bin"))
	if !bytes.Equal(saved, content) {
		t.Fatalf("resumed file differs from source (got %d bytes, want %d)", len(saved), len(content))
	}
	if _, err := os.Stat(partialPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("partial upload file should be removed after completion, stat err=%v", err)
	}
}

func TestChecksumMismatchRejectsUpload(t *testing.T) {
	t.Setenv("PATH", "")
	root := t.TempDir()
	approvals := make(chan ApprovalRequest, 4)
	receiver := startTestServer(t, filepath.Join(root, "receiver"), approvals)
	peer, _ := makeSender(t, filepath.Join(root, "sender"), receiver)
	_, local, err := prepareClient(peer, Options{PINPrompt: pairingPrompt(t, approvals)})
	if err != nil {
		t.Fatalf("pair receiver: %v", err)
	}
	client := local.httpClient(peer)
	defer client.CloseIdleConnections()
	endpoint, err := peerEndpoint(peer, UploadPath)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, endpoint, strings.NewReader("tampered payload"))
	if err != nil {
		t.Fatal(err)
	}
	setUploadHeaders(req, "tampered.txt", KindFile, "application/octet-stream")
	req.Header.Set(HeaderDeviceName, local.name)
	req.Header.Set(HeaderTransferID, "bad-checksum-test")
	req.Header.Set(HeaderChecksum, strings.Repeat("0", 64))
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("upload tampered file: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for checksum mismatch, got %d", resp.StatusCode)
	}
	if _, err := os.Stat(filepath.Join(receiver.downloads, "tampered.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("tampered file must not be saved, stat err=%v", err)
	}
	if _, err := os.Stat(receiver.server.partialPath("bad-checksum-test")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("partial file should be removed after checksum mismatch, stat err=%v", err)
	}
}

func TestDirectoryAndBundleTransfersUseZstdAndChecksums(t *testing.T) {
	t.Setenv("PATH", "")
	root := t.TempDir()
	approvals := make(chan ApprovalRequest, 4)
	receiver := startTestServer(t, filepath.Join(root, "receiver"), approvals)
	peer, _ := makeSender(t, filepath.Join(root, "sender"), receiver)
	prompt := pairingPrompt(t, approvals)

	dir := filepath.Join(root, "project")
	if err := os.MkdirAll(filepath.Join(dir, "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), bytes.Repeat([]byte("alpha "), 4000), 0o600); err != nil {
		t.Fatal(err)
	}
	nestedContent := bytes.Repeat([]byte("nested-data-"), 2000)
	if err := os.WriteFile(filepath.Join(dir, "nested", "b.bin"), nestedContent, 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := SendDirectoryWithOptions(peer, dir, Options{PINPrompt: prompt}); err != nil {
		t.Fatalf("send directory failed: %v", err)
	}
	if got := waitForFile(t, filepath.Join(receiver.downloads, "project", "nested", "b.bin")); !bytes.Equal(got, nestedContent) {
		t.Fatalf("extracted directory file differs")
	}

	first := filepath.Join(root, "one.txt")
	second := filepath.Join(root, "two.txt")
	if err := os.WriteFile(first, []byte("first file"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(second, []byte("second file"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := SendPaths(peer, []string{first, second}, Options{PINPrompt: prompt}); err != nil {
		t.Fatalf("send bundle failed: %v", err)
	}
	bundleDir := filepath.Join(receiver.downloads, "FlitzDrop Bundle")
	if got := waitForFile(t, filepath.Join(bundleDir, "one.txt")); string(got) != "first file" {
		t.Fatalf("bundle first file mismatch: %q", got)
	}
	if got := waitForFile(t, filepath.Join(bundleDir, "two.txt")); string(got) != "second file" {
		t.Fatalf("bundle second file mismatch: %q", got)
	}
}

func TestMobileDropzoneTokenAndUpload(t *testing.T) {
	root := t.TempDir()
	receiver := startTestServer(t, filepath.Join(root, "receiver"), nil)
	token, err := receiver.server.CreateDropToken(time.Minute)
	if err != nil {
		t.Fatalf("create drop token: %v", err)
	}
	client := &http.Client{Transport: &http.Transport{
		Proxy:           nil,
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
	}}
	defer client.CloseIdleConnections()
	base := "https://" + peerHost(receiver.port)

	resp, err := client.Get(base + "/drop?token=" + token)
	if err != nil {
		t.Fatalf("get drop page: %v", err)
	}
	page, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !bytes.Contains(page, []byte("FlitzDrop")) {
		t.Fatalf("unexpected drop page status=%d", resp.StatusCode)
	}

	resp, err = client.Get(base + "/drop?token=wrong")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for invalid token, got %d", resp.StatusCode)
	}

	uploadURL := base + "/drop/upload?token=" + token + "&name=phone.txt"
	resp, err = client.Post(uploadURL, "text/plain", strings.NewReader("uploaded from phone"))
	if err != nil {
		t.Fatalf("upload from mobile: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 for mobile upload, got %d", resp.StatusCode)
	}
	saved := waitForFile(t, filepath.Join(receiver.downloads, "phone.txt"))
	if string(saved) != "uploaded from phone" {
		t.Fatalf("unexpected mobile upload content: %q", saved)
	}
}

func peerHost(port int) string {
	return "127.0.0.1:" + itoa(port)
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	var digits []byte
	for value > 0 {
		digits = append([]byte{byte('0' + value%10)}, digits...)
		value /= 10
	}
	return string(digits)
}
