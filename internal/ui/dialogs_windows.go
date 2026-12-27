//go:build windows

package ui

import (
	"fmt"
	"runtime"
	"sync"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"flitzdrop/internal/discovery"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	comdlg32 = syscall.NewLazyDLL("comdlg32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")

	procMessageBoxW          = user32.NewProc("MessageBoxW")
	procGetDesktopWindow     = user32.NewProc("GetDesktopWindow")
	procRegisterClassExW     = user32.NewProc("RegisterClassExW")
	procCreateWindowExW      = user32.NewProc("CreateWindowExW")
	procDefWindowProcW       = user32.NewProc("DefWindowProcW")
	procShowWindow           = user32.NewProc("ShowWindow")
	procUpdateWindow         = user32.NewProc("UpdateWindow")
	procDestroyWindow        = user32.NewProc("DestroyWindow")
	procGetMessageW          = user32.NewProc("GetMessageW")
	procTranslateMessage     = user32.NewProc("TranslateMessage")
	procDispatchMessageW     = user32.NewProc("DispatchMessageW")
	procPostQuitMessage      = user32.NewProc("PostQuitMessage")
	procSendMessageW         = user32.NewProc("SendMessageW")
	procGetWindowTextW       = user32.NewProc("GetWindowTextW")
	procGetWindowTextLengthW = user32.NewProc("GetWindowTextLengthW")
	procSetFocus             = user32.NewProc("SetFocus")
	procGetSystemMetrics     = user32.NewProc("GetSystemMetrics")
	procGetOpenFileNameW     = comdlg32.NewProc("GetOpenFileNameW")
	procGetModuleHandleW     = kernel32.NewProc("GetModuleHandleW")
	procGetStockObject       = syscall.NewLazyDLL("gdi32.dll").NewProc("GetStockObject")
)

const (
	wsOverlapped  = 0x00000000
	wsCaption     = 0x00C00000
	wsSysMenu     = 0x00080000
	wsVisible     = 0x10000000
	wsChild       = 0x40000000
	wsTabStop     = 0x00010000
	wsBorder      = 0x00800000
	wsVScroll     = 0x00200000
	wsExTopmost   = 0x00000008
	wsExClientEdg = 0x00000200
	esAutoH       = 0x00000080
	bsDefPushBtn  = 0x00000001
	bsPushBtn     = 0x00000000
	lbsNotify     = 0x00000001
	lbsNoInt      = 0x00000100

	swShow = 5

	wmCreate  = 0x0001
	wmDestroy = 0x0002
	wmClose   = 0x0010
	wmSetFont = 0x0030
	wmCommand = 0x0111

	emSetSel    = 0x00B1
	lbAddString = 0x0180
	lbSetCurSel = 0x0186
	lbGetCurSel = 0x0188
	lbnDblClk   = 2

	defaultGUIFont = 17
	smCXScreen     = 0
	smCYScreen     = 1

	idOK     = 1
	idCancel = 2
	idEdit   = 101
	idList   = 102

	mbOK              = 0x00000000
	mbYesNo           = 0x00000004
	mbIconError       = 0x00000010
	mbIconQuestion    = 0x00000020
	mbIconInformation = 0x00000040
	mbSetForeground   = 0x00010000
	mbTopmost         = 0x00040000
	idYes             = 6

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

type wndClassExW struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

type point struct {
	x, y int32
}

type msgStruct struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      point
}

type winDialogState struct {
	mode     string // "prompt" or "pick"
	prompt   string
	initial  string
	items    []string
	outText  string
	outIndex int
	accepted bool
	hEdit    uintptr
	hList    uintptr
}

var (
	uiMu        sync.Mutex
	activeState *winDialogState
	regOnce     sync.Once
	className   *uint16
)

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
	st := &winDialogState{
		mode:    "prompt",
		prompt:  prompt,
		initial: initial,
	}
	if err := runNativeWindow(title, 420, 175, st); err != nil {
		return "", false, err
	}
	return st.outText, st.accepted, nil
}

func PickPeer(title, prompt string, peers []discovery.Peer) (*discovery.Peer, bool, error) {
	if len(peers) == 0 {
		return nil, false, nil
	}
	if len(peers) == 1 {
		msg := fmt.Sprintf("%s\n\n%s", prompt, peers[0].DisplayLabel())
		if askYesNo(title, msg) {
			selected := peers[0]
			return &selected, true, nil
		}
		return nil, false, nil
	}

	labels := make([]string, len(peers))
	for i, p := range peers {
		labels[i] = p.DisplayLabel()
	}
	st := &winDialogState{
		mode:     "pick",
		prompt:   prompt,
		items:    labels,
		outIndex: -1,
	}
	if err := runNativeWindow(title, 440, 320, st); err != nil {
		return nil, false, err
	}
	if !st.accepted || st.outIndex < 0 || st.outIndex >= len(peers) {
		return nil, false, nil
	}
	selected := peers[st.outIndex]
	return &selected, true, nil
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
	return showMessageBox(title, message, mbOK|mbIconInformation)
}

func ShowError(title, message string) error {
	return showMessageBox(title, message, mbOK|mbIconError)
}

func askYesNo(title, message string) bool {
	titlePtr, _ := syscall.UTF16PtrFromString(title)
	msgPtr, _ := syscall.UTF16PtrFromString(message)
	res, _, _ := procMessageBoxW.Call(
		0,
		uintptr(unsafe.Pointer(msgPtr)),
		uintptr(unsafe.Pointer(titlePtr)),
		uintptr(mbYesNo|mbIconQuestion|mbTopmost|mbSetForeground),
	)
	runtime.KeepAlive(titlePtr)
	runtime.KeepAlive(msgPtr)
	return res == idYes
}

func showMessageBox(title, message string, flags uint32) error {
	titlePtr, _ := syscall.UTF16PtrFromString(title)
	msgPtr, _ := syscall.UTF16PtrFromString(message)
	_, _, _ = procMessageBoxW.Call(
		0,
		uintptr(unsafe.Pointer(msgPtr)),
		uintptr(unsafe.Pointer(titlePtr)),
		uintptr(flags|mbTopmost|mbSetForeground),
	)
	runtime.KeepAlive(titlePtr)
	runtime.KeepAlive(msgPtr)
	return nil
}

func runNativeWindow(title string, width, height int32, st *winDialogState) error {
	uiMu.Lock()
	defer uiMu.Unlock()

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	hInstance, _, _ := procGetModuleHandleW.Call(0)
	regOnce.Do(func() {
		className, _ = syscall.UTF16PtrFromString("FlitzDropNativeDialogClass")
		wc := wndClassExW{
			cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
			lpfnWndProc:   syscall.NewCallback(nativeWndProc),
			hInstance:     hInstance,
			hbrBackground: 6,
			lpszClassName: className,
		}
		_, _, _ = procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	})

	activeState = st
	defer func() { activeState = nil }()

	scrW, _, _ := procGetSystemMetrics.Call(smCXScreen)
	scrH, _, _ := procGetSystemMetrics.Call(smCYScreen)
	x := (int32(scrW) - width) / 2
	y := (int32(scrH) - height) / 2
	if x < 0 {
		x = 100
	}
	if y < 0 {
		y = 100
	}

	titlePtr, _ := syscall.UTF16PtrFromString(title)
	hwnd, _, err := procCreateWindowExW.Call(
		wsExTopmost,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(titlePtr)),
		wsOverlapped|wsCaption|wsSysMenu|wsVisible,
		uintptr(x), uintptr(y), uintptr(width), uintptr(height),
		0, 0, hInstance, 0,
	)
	runtime.KeepAlive(titlePtr)
	if hwnd == 0 {
		return fmt.Errorf("create window failed: %v", err)
	}

	_, _, _ = procShowWindow.Call(hwnd, swShow)
	_, _, _ = procUpdateWindow.Call(hwnd)

	var m msgStruct
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		_, _, _ = procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		_, _, _ = procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
	return nil
}

func createChild(classNameStr, text string, style uint32, x, y, w, h int32, id uintptr, parent, hInstance, hFont uintptr) uintptr {
	clsPtr, _ := syscall.UTF16PtrFromString(classNameStr)
	txtPtr, _ := syscall.UTF16PtrFromString(text)
	exStyle := uintptr(0)
	if classNameStr == "EDIT" || classNameStr == "LISTBOX" {
		exStyle = wsExClientEdg
	}
	hwnd, _, _ := procCreateWindowExW.Call(
		exStyle,
		uintptr(unsafe.Pointer(clsPtr)),
		uintptr(unsafe.Pointer(txtPtr)),
		uintptr(style),
		uintptr(x), uintptr(y), uintptr(w), uintptr(h),
		parent, id, hInstance, 0,
	)
	runtime.KeepAlive(clsPtr)
	runtime.KeepAlive(txtPtr)
	if hwnd != 0 && hFont != 0 {
		_, _, _ = procSendMessageW.Call(hwnd, wmSetFont, hFont, 1)
	}
	return hwnd
}

func nativeWndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	st := activeState
	switch msg {
	case wmCreate:
		if st == nil {
			return 0
		}
		hInstance, _, _ := procGetModuleHandleW.Call(0)
		hFont, _, _ := procGetStockObject.Call(defaultGUIFont)

		createChild("STATIC", st.prompt, wsChild|wsVisible, 16, 14, 390, 24, 0, hwnd, hInstance, hFont)
		if st.mode == "prompt" {
			st.hEdit = createChild("EDIT", st.initial, wsChild|wsVisible|wsTabStop|wsBorder|esAutoH, 16, 44, 390, 28, idEdit, hwnd, hInstance, hFont)
			createChild("BUTTON", "OK", wsChild|wsVisible|wsTabStop|bsDefPushBtn, 236, 92, 80, 30, idOK, hwnd, hInstance, hFont)
			createChild("BUTTON", "Cancel", wsChild|wsVisible|wsTabStop|bsPushBtn, 326, 92, 80, 30, idCancel, hwnd, hInstance, hFont)
			if st.hEdit != 0 {
				_, _, _ = procSendMessageW.Call(st.hEdit, emSetSel, 0, ^uintptr(0))
				_, _, _ = procSetFocus.Call(st.hEdit)
			}
		} else {
			st.hList = createChild("LISTBOX", "", wsChild|wsVisible|wsTabStop|wsBorder|wsVScroll|lbsNotify|lbsNoInt, 16, 44, 390, 175, idList, hwnd, hInstance, hFont)
			for _, item := range st.items {
				ptr, _ := syscall.UTF16PtrFromString(item)
				_, _, _ = procSendMessageW.Call(st.hList, lbAddString, 0, uintptr(unsafe.Pointer(ptr)))
				runtime.KeepAlive(ptr)
			}
			if len(st.items) > 0 {
				_, _, _ = procSendMessageW.Call(st.hList, lbSetCurSel, 0, 0)
			}
			createChild("BUTTON", "Send", wsChild|wsVisible|wsTabStop|bsDefPushBtn, 236, 234, 80, 30, idOK, hwnd, hInstance, hFont)
			createChild("BUTTON", "Cancel", wsChild|wsVisible|wsTabStop|bsPushBtn, 326, 234, 80, 30, idCancel, hwnd, hInstance, hFont)
			if st.hList != 0 {
				_, _, _ = procSetFocus.Call(st.hList)
			}
		}
		return 0

	case wmCommand:
		if st == nil {
			return 0
		}
		ctrlID := uint16(wParam & 0xFFFF)
		notif := uint16(wParam >> 16)
		if ctrlID == idOK || (ctrlID == idList && notif == lbnDblClk) {
			if st.mode == "prompt" && st.hEdit != 0 {
				n, _, _ := procGetWindowTextLengthW.Call(st.hEdit)
				buf := make([]uint16, int(n)+1)
				_, _, _ = procGetWindowTextW.Call(st.hEdit, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
				st.outText = syscall.UTF16ToString(buf)
			} else if st.mode == "pick" && st.hList != 0 {
				sel, _, _ := procSendMessageW.Call(st.hList, lbGetCurSel, 0, 0)
				st.outIndex = int(int32(uint32(sel)))
			}
			st.accepted = true
			_, _, _ = procDestroyWindow.Call(hwnd)
			return 0
		}
		if ctrlID == idCancel {
			st.accepted = false
			_, _, _ = procDestroyWindow.Call(hwnd)
			return 0
		}

	case wmClose:
		if st != nil {
			st.accepted = false
		}
		_, _, _ = procDestroyWindow.Call(hwnd)
		return 0

	case wmDestroy:
		_, _, _ = procPostQuitMessage.Call(0)
		return 0
	}
	ret, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
	return ret
}
