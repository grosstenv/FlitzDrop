package config

import (
	"path/filepath"
	"testing"
)

func TestTrustedPeerPersistence(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("APPDATA", filepath.Join(root, "AppData", "Roaming"))

	cfg, err := Create("Test Device")
	if err != nil {
		t.Fatalf("create config: %v", err)
	}
	if cfg.DeviceId() == "" {
		t.Fatal("expected generated device id")
	}
	if err := cfg.TrustPeer(TrustedPeer{
		DeviceID:    "peer-1",
		Name:        "Laptop",
		Fingerprint: "AA:BB:CC",
		ApprovedAt:  "2026-01-01T00:00:00Z",
	}); err != nil {
		t.Fatalf("trust peer: %v", err)
	}
	if !cfg.IsTrusted("peer-1", "aabbcc") {
		t.Fatal("expected peer fingerprint to be trusted")
	}
	if cfg.IsTrusted("peer-1", "deadbeef") {
		t.Fatal("mismatched fingerprint must not be trusted")
	}
	if err := cfg.Rename("Renamed Device"); err != nil {
		t.Fatalf("rename: %v", err)
	}

	reloaded, err := LoadExisting()
	if err != nil {
		t.Fatalf("reload config: %v", err)
	}
	if reloaded.Nickname != "Renamed Device" {
		t.Fatalf("unexpected nickname %q", reloaded.Nickname)
	}
	if reloaded.DeviceId() != cfg.DeviceId() {
		t.Fatal("device id changed across save/load")
	}
	if !reloaded.IsTrusted("peer-1", "aabbcc") {
		t.Fatal("trusted peer did not persist")
	}
}
