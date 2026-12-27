# ⚡ FlitzDrop

**FlitzDrop** is a lightweight, zero-configuration, cross-platform file transfer tool for local networks (LAN/Wi-Fi). Right-click any file or folder on **Windows**, **Linux**, or **macOS**, pick a nearby computer, and send it instantly—no cloud, no accounts, no IP addresses to type.

---

## ✨ Features

* **🖥️ Native Desktop App & Background Tray:** A cross-platform Fyne desktop GUI with a dark theme lists nearby devices, lets you rename this computer inline, toggle **Start at Login**, open your Downloads folder, and send files or folders from a right-click menu or by drag-and-drop. Closing the window hides it to the system tray while the receiver keeps running.
* **🖱️ File Manager Integration:** Right-click any file or folder in Windows Explorer (Context Menu & *Send to*) or Linux file managers (Nautilus, Dolphin, Nemo) and send it directly to active peers on your network.
* **🔍 Zero-Config Peer Discovery:** Automatically detects other FlitzDrop devices on the same LAN/Wi-Fi with a fast bounded-concurrency TCP subnet scan and clean JSON `/info` responses (pure TCP, no UDP, no continuous polling).
* **🏷️ Persistent Device Nicknames:** Uses your computer name on first launch and lets you rename the device from the desktop header or CLI.
* **🚀 Safe Autostart & Lightweight Background Service:** Launches at system login and runs in the background with the receiver listening on port `8099`.
* **🛠️ CLI Control:** Manage your device nickname, scan nearby peers, and stream files or folders directly from your terminal.
* **🔒 100% Local & Private:** Files stream directly from peer to peer over TCP/HTTP without touching external servers.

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

### 3. Sending & Receiving Files
1. **Desktop App:** Launch `flitzdrop` (or double-click the app). The receiver listens on `0.0.0.0:8099` and saves incoming files to your `Downloads` folder. Right-click a nearby device in the list and choose **Send File...** or **Send Folder...**, or select a device and drag files or folders onto the window.
2. **System Tray:** Closing the window hides it to the tray. Use the tray menu for **Open FlitzDrop**, **Nearby Devices**, **Open Downloads Folder**, or **Quit**.
3. **Context Menu / Send to:** Right-click any file or folder and choose **Send with FlitzDrop** (or **Send to -> FlitzDrop** on Windows).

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

# Change your persistent device name
flitzdrop rename "Office-PC"
```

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
