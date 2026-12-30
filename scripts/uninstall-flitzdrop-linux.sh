#!/usr/bin/env bash
set -e

echo "=========================================="
echo "  Starting FlitzDrop Linux Uninstaller"
echo "=========================================="

echo "[1/5] Stopping running FlitzDrop processes..."
pkill -x "flitzdrop" 2>/dev/null || true; pkill -x "flitzdrop-linux-amd64" 2>/dev/null || true
systemctl --user stop flitzdrop.service 2>/dev/null || true
systemctl --user disable flitzdrop.service 2>/dev/null || true

if command -v flitzdrop >/dev/null 2>&1; then
    flitzdrop uninstall 2>/dev/null || true
elif [ -x "$HOME/.local/bin/flitzdrop" ]; then
    "$HOME/.local/bin/flitzdrop" uninstall 2>/dev/null || true
fi

echo "[2/5] Deleting executable files and startup entries..."
rm -f "$HOME/.local/bin/flitzdrop" "$HOME/.local/bin/flitzdrop-linux-amd64"
sudo rm -f /usr/local/bin/flitzdrop 2>/dev/null || true
rm -f "$HOME/.config/autostart/flitzdrop.desktop"
rm -f "$HOME/.config/systemd/user/flitzdrop.service"
rm -f "$HOME/.local/share/applications/flitzdrop.desktop"

echo "[3/5] Cleaning up file manager right-click extensions..."
rm -f "$HOME/.local/share/nautilus/scripts/Send with FlitzDrop" \
      "$HOME/.local/share/nautilus/scripts/FlitzDrop"*
rm -f "$HOME/.local/share/nemo/actions/flitzdrop.nemo_action"
rm -f "$HOME/.local/share/kio/servicemenus/flitzdrop.desktop" \
      "$HOME/.local/share/kservices5/ServiceMenus/flitzdrop.desktop"
      
echo "[4/5] Deleting configuration and certificate files..."
rm -rf "$HOME/.config/flitzdrop"
rm -rf "$HOME/.cache/flitzdrop"

echo "[5/5] Completed! FlitzDrop has been completely removed from the system."
