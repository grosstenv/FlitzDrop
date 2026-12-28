# ⚡ FlitzDrop

**FlitzDrop** is a lightweight, zero-configuration, cross-platform file transfer tool for local networks (LAN/Wi-Fi). Right-click any file or folder on **Windows**, **Linux**, or **macOS**, pick a nearby computer, and send it instantly—no cloud, no accounts, no IP addresses to type.

---

## ✨ Features

* **🖥️ Native Desktop App & Background Tray:** A cross-platform Fyne desktop GUI with a dark theme lists nearby devices, lets you rename this computer inline, toggle **Start at Login**, open your Downloads folder, and send files or folders from a right-click menu or by drag-and-drop. Closing the window hides it to the system tray while the receiver keeps running.
* **🖱️ File Manager Integration:** Right-click any file or folder in Windows Explorer (Context Menu & *Send to*) or Linux file managers (Nautilus, Dolphin, Nemo) and send it directly to active peers on your network.
* **🔍 Zero-Config Peer Discovery:** Automatically detects other FlitzDrop devices on the same LAN/Wi-Fi with a fast bounded-concurrency TCP subnet scan and clean JSON `/info` responses (pure TCP, no UDP/mDNS/multicast, max 25 concurrent probes, no continuous polling).
* **🔐 TLS & PIN Pairing:** Every peer keeps a persistent self-signed ECDSA identity. Unknown peers must be approved on the receiving device and enter a random 4-digit pairing PIN; trusted devices are pinned by device ID and certificate fingerprint in `config.json`.
* **💬 Text & Clipboard Sharing:** Send a quick message or link from the desktop text box or with `flitzdrop text`, or send the current clipboard once with the **Send Clipboard** button / `flitzdrop clip`. Received clipboard text is copied into the receiver's clipboard with a desktop notification. Clipboard access only happens on an explicit action — never by background polling.
* **📱 Mobile QR Dropzone:** Click **Mobile Transfer (QR)** to show a scannable QR code. The phone opens an embedded responsive HTTPS dropzone (`/drop?token=...`) and uploads files directly into the receiver's Downloads folder using a time-limited session token.
* **⚡ Fast, Verified & Resumable Transfers:** Folders and multi-file drops are streamed as a zip archive compressed with zstd and decompressed on the fly. Single files verify SHA-256 checksums and automatically resume after interruptions via HTTP Range/offset requests. The desktop GUI shows a progress bar, transfer speed (MB/s), and ETA.
* **🏷️ Persistent Device Nicknames:** Uses your computer name on first launch and lets you rename the device from the desktop header or CLI.
* **🚀 Safe Autostart & Lightweight Background Service:** Launches at system login and runs in the background with the receiver listening on port `8099`.
* **🛠️ CLI Control:** Manage your device nickname, scan nearby peers, send text/clipboard data, stream files or folders, and check for updates from your terminal.
* **⬆️ Safe Update Checker:** The **Check for Updates** button and `flitzdrop check-update` command query the GitHub Releases API, compare semantic versions, and show release notes. They open the releases page in your browser and never download or replace the running executable automatically.
* **🔒 100% Local & Private:** Files and messages stream directly from peer to peer over TLS on your local network without touching external servers.

---

## 🚀 Quick Start

### 1. Installation
Download the latest binary for your operating system from the [Releases](https://github.com/grosstenv/FlitzDrop/releases) page:

* **Windows:** Download `flitzdrop-windows-amd64.exe` and double-click to start the desktop app and system tray, or run `flitzdrop-windows-amd64.exe install` in a terminal to add context menu, SendTo, and autostart entries and add `%LocalAppData%\FlitzDrop` to your user `PATH`.
* **Linux:** Download `flitzdrop-linux-amd64`, make it executable (`chmod +x flitzdrop-linux-amd64`), and run `./flitzdrop-linux-amd64 install`.
  * Add FlitzDrop to your PATH (`echo 'export PATH="$HOME/.local/bin:$PATH"' >> ~/.bashrc && export PATH="$HOME/.local/bin:$PATH"`).
  * The desktop GUI requires an X11 or Wayland session with OpenGL libraries installed.
* **macOS (Apple Silicon & Intel):** Download `flitzdrop-macos-arm64` (or `amd64`), make it executable (`chmod +x flitzdrop-macos-arm64`), and remove the unsigned quarantine flag (`xattr -d com.apple.quarantine flitzdrop-macos-arm64`).

### 2. First Launch
On the first run, FlitzDrop uses your system hostname as the device name and lets you change it from the **Rename** field in the desktop window (or with `flitzdrop rename "New Name"`). The name is saved locally and shared with peers over TCP.

### 3. Pairing & Sending
1. **Desktop App:** Launch `flitzdrop` (or double-click the app). The receiver listens on `0.0.0.0:8099` over HTTPS/TLS and saves incoming files to your `Downloads` folder. Right-click a nearby device in the list and choose **Send File...** or **Send Folder...**, or select a device and drag files or folders onto the window.
2. **First Contact Pairing:** The first time you send to a device, the receiver shows a pairing approval dialog with a 4-digit PIN. The sender enters that PIN to reveal a confirmation prompt for the receiver. Once accepted, the receiver stores the peer's device ID and certificate fingerprint in its config and future transfers need no PIN.
3. **Text & Clipboard:** Select a device, type a message or link into the desktop text field and click **Send Text**, or click **Send Clipboard** to send the current clipboard contents once. Received clipboard text is placed on the receiver's clipboard and announced with a desktop notification.
4. **Mobile Device:** Click **Mobile Transfer (QR)** and scan the QR code with your phone. The embedded dropzone uploads files over the local network into Downloads for 15 minutes (until the token expires).
5. **System Tray:** Closing the window hides it to the tray. Use the tray menu for **Open FlitzDrop**, **Nearby Devices**, **Open Downloads Folder**, **Check for Updates**, or **Quit**.
6. **Context Menu / Send to:** Right-click any file or folder and choose **Send with FlitzDrop** (or **Send to -> FlitzDrop** on Windows).

---

## 🛠️ CLI Commands (Windows, Linux & macOS)

```bash
# Start the desktop app, receiver, and system tray
flitzdrop

# Install or remove context menu, SendTo, and autostart entries
flitzdrop install
flitzdrop uninstall

# Start only the background receiver
flitzdrop daemon

# Discover active FlitzDrop devices on the local network
flitzdrop peers

# Send a file or folder (opens a peer picker if target name is omitted)
flitzdrop send ./project-folder
flitzdrop send "Office-PC" ./project-folder

# Send a text message or link to a nearby device
flitzdrop text "Office-PC" "https://example.com/report"

# Send the current clipboard text once
flitzdrop clip "Office-PC"

# Check GitHub Releases for a newer version (never auto-downloads)
flitzdrop check-update

# Change your persistent device name
flitzdrop rename "Office-PC"
```

### Configuration & Security

FlitzDrop stores its settings in `~/.config/flitzdrop/config.json` on Linux/macOS and `%AppData%\FlitzDrop\config.json` on Windows. The same folder contains `tls/identity.crt` and `tls/identity.key`, the device's persistent self-signed TLS identity. Trusted peers live under `trusted_peers` in `config.json`, each bound to the peer's `device_id` and SHA-256 certificate `fingerprint`; if a peer's certificate changes, pairing is required again. All transfers and messages use TLS, while `/info` and the token-protected `/drop` page remain reachable before pairing. The update checker only contacts `api.github.com` and opens release links in your browser.

---

## 🏗️ Building from Source

Requires **Go 1.25+** and CGO with OpenGL/X11 development headers on Linux (`libgl1-mesa-dev xorg-dev libwayland-dev libxkbcommon-dev`):

```bash
git clone https://github.com/grosstenv/FlitzDrop.git
cd FlitzDrop
go build -trimpath -o flitzdrop .
```

On Windows the GUI binary is built with the Windows GUI subsystem:

```powershell
go build -trimpath -ldflags="-H=windowsgui" -o flitzdrop.exe .
```

---

## 📄 License

Distributed under the MIT License. See `LICENSE` for more information.
