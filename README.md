# ⚡ FlitzDrop

**FlitzDrop** is a lightweight, zero-configuration, cross-platform file transfer tool for local networks (LAN/Wi-Fi). Right-click any file or folder on **Windows** or **Linux**, pick a nearby computer, and send it instantly—no cloud, no accounts, no IP addresses to type.

---

## ✨ Features

* **🖱️ Native Context Menu & SendTo Integration:** Right-click any file or folder in Windows Explorer (Context Menu & *Send to*) or Linux (Nautilus, Dolphin, Nemo) and send it directly to active peers on your network.
* **🔍 Zero-Config Peer Discovery:** Automatically detects other FlitzDrop devices on the same LAN/Wi-Fi with a fast concurrent TCP subnet scan and clean JSON `/info` responses (pure TCP, no UDP).
* **🏷️ Persistent Device Nicknames:** Prompts you to choose a custom computer name on first launch and remembers it across reboots.
* **🚀 Safe Autostart & Lightweight Background Service:** Launches silently at system login and runs in the background with minimal RAM footprint.
* **🖥️ System Tray & CLI Control:**
  * **System Tray:** Send files, view nearby devices, rename your PC, open your Downloads folder, or toggle autostart right from your taskbar/top bar icon.
  * **CLI:** Manage your device nickname, scan nearby peers, and stream files or folders directly from your terminal (`flitzdrop rename "New Name"`).
* **🔒 100% Local & Private:** Files stream directly from peer to peer over TCP/HTTP without touching external servers.

---

## 🚀 Quick Start

### 1. Installation
Download the latest binary for your operating system from the [Releases](https://github.com/grosstenv/FlitzDrop/releases) page:

* **Windows:** Download `flitzdrop-windows-amd64.exe` and double-click to start the System Tray, or run `flitzdrop-windows-amd64.exe install` in terminal to add context menu & autostart entries and add `%LocalAppData%\FlitzDrop` to your user `PATH`.
* **Linux:** Download `flitzdrop-linux-amd64`, make it executable (`chmod +x flitzdrop-linux-amd64`), and run `./flitzdrop-linux-amd64 install`.
-  *do this on Linux (`echo 'export PATH="$HOME/.local/bin:$PATH"' >> ~/.bashrc && export PATH="$HOME/.local/bin:$PATH"`)*
* **macOS (Apple Silicon & Intel):** Download `flitzdrop-macos-arm64` (or `amd64`), make it executable (`chmod +x flitzdrop-macos-arm64`), and remove the unsigned quarantine flag (`xattr -d com.apple.quarantine flitzdrop-macos-arm64`).

### 2. First Launch
On the first run, FlitzDrop will ask you to set a **Device Name** (e.g., `Workstation-PC`, `Linux-Laptop`, `MacBook`). This name is saved locally and shared with peers over TCP.

### 3. Sending & Receiving Files
1. **System Tray:** Launch `flitzdrop` (or double-click the app) to stay ready to receive files in your `Downloads` folder, or click the tray icon and select **Send File...**.
2. **Context Menu:** Right-click any file or folder in your file manager, select **Send with FlitzDrop** (or **Send to -> FlitzDrop** on Windows / **Scripts -> Send with FlitzDrop** on GNOME), and pick the target computer.

---

## 🛠️ CLI Commands (Windows, Linux & macOS)

```bash
# Start the background receiver and System Tray
flitzdrop

# Install or remove context menu, SendTo, and autostart entries
flitzdrop install
flitzdrop uninstall

# Discover active FlitzDrop devices on the local network
flitzdrop peers

# Send a file or folder (opens peer picker if target name is omitted)
flitzdrop send ./project-folder
flitzdrop send "Office-PC" ./project-folder

# Change your persistent device name
flitzdrop rename "Office-PC"
```

---

## 🏗️ Building from Source

Requires **Go 1.22+**:

```bash
git clone https://github.com/grosstenv/FlitzDrop.git
cd FlitzDrop
go build -trimpath -o flitzdrop .
```

---

## 📄 License

Distributed under the MIT License. See `LICENSE` for more information.
