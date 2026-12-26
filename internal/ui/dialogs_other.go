//go:build !linux && !windows && !darwin

package ui

import (
	"flitzdrop/internal/discovery"
)

func Available() bool {
	return false
}

func PickFile(_ string) (string, error) {
	return "", nil
}

func PromptText(_, _, _ string) (string, bool, error) {
	return "", false, nil
}

func PickPeer(_, _ string, _ []discovery.Peer) (*discovery.Peer, bool, error) {
	return nil, false, nil
}

func ShowPeers(_ string, _ []discovery.Peer) error {
	return nil
}

func ShowInfo(_, _ string) error {
	return nil
}

func ShowError(_, _ string) error {
	return nil
}
