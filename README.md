# ⚡ FlitzDrop

**FlitzDrop** is a lightweight, zero-configuration, cross-platform file transfer tool for local networks (LAN/Wi-Fi). Right-click any file or folder on **Windows** or **Linux**, pick a nearby computer, and send it instantly—no cloud, no accounts, no IP addresses to type.

---

## ✨ Features

* **🖱️ Native Context Menu Integration:** Right-click any file or folder in Windows Explorer or Linux (GNOME Files / Nautilus) and send it directly to active peers on your network.
* **🔍 Zero-Config Peer Discovery:** Automatically detects other FlitzDrop devices on the same LAN/Wi-Fi using mDNS (Zeroconf).
* **🏷️ Persistent Device Nicknames:** Prompts you to choose a custom computer name on first launch and remembers it across reboots.
* **🚀 Autostart & Lightweight Daemon:** Launches silently at system startup and runs in the background with minimal RAM footprint.
* **🖥️ System Tray & CLI Control:**
  * **Windows, Linux & macOS:** Manage your device nickname, scan nearby peers, and stream files or folders directly from your terminal (`flitzdrop rename "New Name"`).
* **🔒 100% Local & Private:** Files stream directly from peer to peer over TCP/HTTP without touching external servers.

---

## 🚀 Quick Start

### 1. Installation
Download the latest binary for your operating system from the [Releases](https://github.com/grosstenv/FlitzDrop/releases) page:
* **Windows:** Download `flitzdrop-windows-amd64.exe` and run it. (Windows Defender flags this, but it is a false positive. You can scan it on VirusTotal if you wish.)
* **Linux:** Download `flitzdrop-linux-amd64`, make it executable (`chmod +x flitzdrop-linux-amd64`), and run `./flitzdrop-linux-amd64 daemon`.
* **macOS:** (Apple Silicon & Intel): Download flitzdrop-macos-arm64 (or amd64), make it executable, and remove the unsigned quarantine flag:
  -(`chmod +x flitzdrop-macos-arm64`),
  -(`xattr -d com.apple.quarantine flitzdrop-macos-arm64`)

### 2. First Launch
On the first run, FlitzDrop will ask you to set a **Device Name** (e.g., `Workstation-PC`, `Linux-Laptop`). This name is saved locally and broadcast to your local network.

### 3. Sending Files
1. Right-click any file or folder in your file manager.
2. Select **FlitzDrop** from the menu.
3. Choose the target computer from the discovered list.

---

## 🛠️ CLI Commands (Linux & Windows & MacOS)

```bash
# Start the background service and tray
flitzdrop

# Change your persistent device name
flitzdrop rename "Office-PC"

# Install or remove context menu & autostart entries
flitzdrop install
flitzdrop uninstall
```

---

## 🏗️ Building from Source

Requires **Go 1.22+**:

```bash
git clone https://github.com/grosstenv/FlitzDrop.git
cd flitzdrop
go build -trimpath -o flitzdrop .
```

---

## 📄 License

Distributed under the MIT License. See `LICENSE` for more information.
