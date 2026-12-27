//go:build windows

package ui

import (
	"fmt"
	"os"
	"runtime"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"flitzdrop/internal/discovery"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	comdlg32 = syscall.NewLazyDLL("comdlg32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")

	procMessageBoxW      = user32.NewProc("MessageBoxW")
	procGetDesktopWindow = user32.NewProc("GetDesktopWindow")
	procGetOpenFileNameW = comdlg32.NewProc("GetOpenFileNameW")
	procGetModuleHandleW = kernel32.NewProc("GetModuleHandleW")
)

const (
	mbOK              = 0x00000000
	mbYesNoCancel     = 0x00000003
	mbYesNo           = 0x00000004
	mbIconError       = 0x00000010
	mbIconQuestion    = 0x00000020
	mbIconInformation = 0x00000040
	mbSetForeground   = 0x00010000
	mbTopmost         = 0x00040000

	idYes    = 6
	idNo     = 7
	idCancel = 2

	ofnNoChangeDir   = 0x00000008
	ofnHideReadOnly  = 0x00000004
	ofnPathMustExist = 0x00000800
	ofnFileMustExist = 0x00001000
	ofnExplorer      = 0x00080000
)

type openFileName struct {
	lStructSize       uint32
	hwndOwner         uintptr
	hInstance         uintptr
	lpstrFilter       *uint16
	lpstrCustomFilter *uint16
	nMaxCustFilter    uint32
	nFilterIndex      uint32
	lpstrFile         *uint16
	nMaxFile          uint32
	lpstrFileTitle    *uint16
	nMaxFileTitle     uint32
	lpstrInitialDir   *uint16
	lpstrTitle        *uint16
	flags             uint32
	nFileOffset       uint16
	nFileExtension    uint16
	lpstrDefExt       *uint16
	lCustData         uintptr
	lpfnHook          uintptr
	lpTemplateName    *uint16
	pvReserved        unsafe.Pointer
	dwReserved        uint32
	flagsEx           uint32
}

func Available() bool {
	hwnd, _, _ := procGetDesktopWindow.Call()
	return hwnd != 0
}

func PickFile(title string) (string, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	titlePtr, _ := syscall.UTF16PtrFromString(title)
	filter := utf16.Encode([]rune("All files (*.*)\x00*.*\x00\x00"))
	fileBuffer := make([]uint16, 32768)
	hInstance, _, _ := procGetModuleHandleW.Call(0)

	ofn := openFileName{
		lStructSize:  uint32(unsafe.Sizeof(openFileName{})),
		hInstance:    hInstance,
		lpstrFilter:  &filter[0],
		nFilterIndex: 1,
		lpstrFile:    &fileBuffer[0],
		nMaxFile:     uint32(len(fileBuffer)),
		lpstrTitle:   titlePtr,
		flags:        ofnExplorer | ofnFileMustExist | ofnPathMustExist | ofnNoChangeDir | ofnHideReadOnly,
	}
	res, _, _ := procGetOpenFileNameW.Call(uintptr(unsafe.Pointer(&ofn)))
	runtime.KeepAlive(&ofn)
	runtime.KeepAlive(filter)
	runtime.KeepAlive(fileBuffer)
	runtime.KeepAlive(titlePtr)
	if res == 0 {
		return "", nil
	}
	return syscall.UTF16ToString(fileBuffer), nil
}

func PromptText(title, prompt, initial string) (string, bool, error) {
	if initial == "" {
		if host, err := os.Hostname(); err == nil && host != "" {
			initial = host
		} else {
			initial = "Windows-PC"
		}
	}
	msg := fmt.Sprintf("%s\n\nCurrent device name: %s\n\nUse this name? (To set a custom name, run: flitzdrop rename <name>)", prompt, initial)
	if messageBox(title, msg, mbYesNo|mbIconQuestion) == idYes {
		return initial, true, nil
	}
	return "", false, nil
}

func PickPeer(title, prompt string, peers []discovery.Peer) (*discovery.Peer, bool, error) {
	if len(peers) == 0 {
		return nil, false, nil
	}
	if len(peers) == 1 {
		msg := fmt.Sprintf("%s\n\n%s", prompt, peers[0].DisplayLabel())
		if messageBox(title, msg, mbYesNo|mbIconQuestion) == idYes {
			selected := peers[0]
			return &selected, true, nil
		}
		return nil, false, nil
	}
	for i, peer := range peers {
		msg := fmt.Sprintf("%s (%d/%d)\n\n%s\n\nYes = Send here | No = Next device | Cancel = Abort", prompt, i+1, len(peers), peer.DisplayLabel())
		res := messageBox(title, msg, mbYesNoCancel|mbIconQuestion)
		if res == idYes {
			selected := peer
			return &selected, true, nil
		}
		if res == idCancel {
			return nil, false, nil
		}
	}
	return nil, false, nil
}

func ShowPeers(title string, peers []discovery.Peer) error {
	if len(peers) == 0 {
		return ShowInfo(title, "No FlitzDrop devices found on the local network.")
	}
	var text string
	for i, p := range peers {
		if i > 0 {
			text += "\n"
		}
		text += "• " + p.DisplayLabel()
	}
	return ShowInfo(title, "Discovered FlitzDrop devices:\n\n"+text)
}

func ShowInfo(title, message string) error {
	messageBox(title, message, mbOK|mbIconInformation)
	return nil
}

func ShowError(title, message string) error {
	messageBox(title, message, mbOK|mbIconError)
	return nil
}

func messageBox(title, message string, flags uint32) uintptr {
	titlePtr, _ := syscall.UTF16PtrFromString(title)
	msgPtr, _ := syscall.UTF16PtrFromString(message)
	res, _, _ := procMessageBoxW.Call(
		0,
		uintptr(unsafe.Pointer(msgPtr)),
		uintptr(unsafe.Pointer(titlePtr)),
		uintptr(flags|mbTopmost|mbSetForeground),
	)
	runtime.KeepAlive(titlePtr)
	runtime.KeepAlive(msgPtr)
	return res
}
