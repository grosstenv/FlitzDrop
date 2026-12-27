// Package sendflow implements the shared send workflows used by the CLI, the
// file manager integration, and the system tray.
package sendflow

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"flitzdrop/internal/discovery"
	"flitzdrop/internal/transfer"
	"flitzdrop/internal/ui"
)

// DefaultTimeout is the default TCP discovery duration.
const DefaultTimeout = 6 * time.Second

// ErrCanceled is returned when the user dismisses a picker dialog.
var ErrCanceled = errors.New("send canceled")

// Options configures an interactive send.
type Options struct {
	Timeout time.Duration
	Out     io.Writer
	// Notify shows native dialog feedback for errors and successful sends.
	// It is enabled by the tray and by GUI-launched context menu sends.
	Notify bool
}

// ValidateSource resolves and validates a local file or folder path.
func ValidateSource(rawPath string) (string, os.FileInfo, error) {
	cleaned := normalizeSourcePath(rawPath)
	localPath, err := filepath.Abs(cleaned)
	if err != nil {
		return "", nil, fmt.Errorf("resolve source path: %w", err)
	}
	info, err := os.Stat(localPath)
	if err != nil {
		return "", nil, fmt.Errorf("cannot access %q: %w", rawPath, err)
	}
	if !info.IsDir() && !info.Mode().IsRegular() {
		return "", nil, fmt.Errorf("%q is not a regular file or directory", rawPath)
	}
	return localPath, info, nil
}

// normalizeSourcePath cleans path arguments supplied by shell context menu
// commands. On Windows "%1" is wrapped in quotes by the registry command; a
// directory path ending in a backslash can make the closing quote get parsed
// as part of the argument (for example `C:\Folder\"` becomes `C:\Folder"`),
// and paths expanded with extra quoting or whitespace need trimming too.
func normalizeSourcePath(rawPath string) string {
	path := strings.TrimSpace(rawPath)
	if path == "" {
		return path
	}

	// Unwrap repeated surrounding quotes that can appear when the shell
	// already quotes %1 in addition to our registry command. Doing this on all
	// platforms keeps the cleanup deterministic and testable; ordinary Unix
	// paths are unchanged.
	for len(path) >= 2 && strings.HasPrefix(path, `"`) && strings.HasSuffix(path, `"`) {
		path = strings.TrimSpace(path[1 : len(path)-1])
	}
	path = strings.TrimPrefix(path, `"`)
	path = strings.TrimSuffix(path, `"`)

	// A trailing backslash immediately before the closing quote is consumed
	// by the Windows command-line parser, leaving an unmatched quote. If the
	// resulting path is a drive root ("C:") restore the root slash.
	if len(path) == 2 && path[1] == ':' {
		path += `\`
	}
	return strings.TrimRight(path, " ")
}

// SendNamed discovers the network and sends localPath to the device matching
// targetName.
func SendNamed(targetName, localPath string, timeout time.Duration, out io.Writer) error {
	out = ensureWriter(out)
	targetName = strings.TrimSpace(targetName)
	if targetName == "" {
		return errors.New("target device name cannot be empty")
	}

	resolvedPath, info, err := ValidateSource(localPath)
	if err != nil {
		return err
	}

	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	peers, err := discovery.DiscoverPeers(timeout)
	if err != nil {
		return err
	}

	var target *discovery.Peer
	for i := range peers {
		if strings.EqualFold(peers[i].Name, targetName) {
			target = &peers[i]
			break
		}
	}
	if target == nil {
		return fmt.Errorf("no FlitzDrop device named %q was found on the local network", targetName)
	}

	return transferTo(target, resolvedPath, info, out)
}

// Interactive discovers nearby devices, lets the user choose a target using
// the native OS peer picker, and sends localPath immediately.
func Interactive(localPath string, opts Options) error {
	if f, err := os.OpenFile(filepath.Join(os.TempDir(), "flitzdrop-debug.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); err == nil {
		fmt.Fprintf(f, "[%s] sendflow.Interactive raw=%q notify=%v\n", time.Now().Format("15:04:05.000"), localPath, opts.Notify)
		f.Close()
	}
	out := ensureWriter(opts.Out)
	if opts.Timeout <= 0 {
		opts.Timeout = DefaultTimeout
	}

	resolvedPath, info, err := ValidateSource(localPath)
	if err != nil {
		return notifyFailure(opts, err)
	}

	peers, err := discovery.DiscoverPeers(opts.Timeout)
	if err != nil {
		return notifyFailure(opts, fmt.Errorf("scan local network: %w", err))
	}
	if len(peers) == 0 {
		return notifyFailure(opts, errors.New("no FlitzDrop devices found on the local network"))
	}

	baseName := filepath.Base(resolvedPath)
	kind := "file"
	if info.IsDir() {
		kind = "directory"
	}
	title := "FlitzDrop - Send " + baseName
	prompt := fmt.Sprintf("Choose a device to send %s %q to:", kind, baseName)
	target, canceled, err := ui.PickPeer(title, prompt, peers)
	if err != nil {
		return notifyFailure(opts, fmt.Errorf("choose target device: %w", err))
	}
	if canceled || target == nil {
		return ErrCanceled
	}

	if err := transferTo(target, resolvedPath, info, out); err != nil {
		return notifyFailure(opts, err)
	}
	if opts.Notify {
		message := fmt.Sprintf("Sent %s %q to %s.", kind, baseName, target.Name)
		_ = ui.ShowInfo("FlitzDrop", message)
	}
	return nil
}

func transferTo(target *discovery.Peer, resolvedPath string, info os.FileInfo, out io.Writer) error {
	kind := "file"
	if info.IsDir() {
		kind = "directory"
	}
	fmt.Fprintf(out, "Sending %s %q to %s (%s)...\n", kind, filepath.Base(resolvedPath), target.Name, target.Address())

	message, err := transfer.Send(*target, resolvedPath)
	if err != nil {
		return fmt.Errorf("send to %s failed: %w", target.Name, err)
	}
	fmt.Fprintf(out, "Sent to %s: %s\n", target.Name, message)
	return nil
}

func notifyFailure(opts Options, err error) error {
	if opts.Notify && !errors.Is(err, ErrCanceled) {
		if showErr := ui.ShowError("FlitzDrop", err.Error()); showErr == nil {
			return ui.MarkReported(err)
		}
	}
	return err
}

func ensureWriter(out io.Writer) io.Writer {
	if out == nil {
		return io.Discard
	}
	return out
}
