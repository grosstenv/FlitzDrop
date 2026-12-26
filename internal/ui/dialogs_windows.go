//go:build windows

package ui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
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
	comctl32 = syscall.NewLazyDLL("comctl32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")

	procMessageBoxW            = user32.NewProc("MessageBoxW")
	procDialogBoxIndirectParam = user32.NewProc("DialogBoxIndirectParamW")
	procEndDialog              = user32.NewProc("EndDialog")
	procGetDlgItem             = user32.NewProc("GetDlgItem")
	procSetDlgItemTextW        = user32.NewProc("SetDlgItemTextW")
	procSendMessageW           = user32.NewProc("SendMessageW")
	procSetFocus               = user32.NewProc("SetFocus")
	procSetProcessDPI          = user32.NewProc("SetProcessDpiAwarenessContext")
	procSetProcessDPIAware     = user32.NewProc("SetProcessDPIAware")
	procGetProcessWinsta       = user32.NewProc("GetProcessWindowStation")
	procGetUserObjectInfoW     = user32.NewProc("GetUserObjectInformationW")
	procGetOpenFileNameW       = comdlg32.NewProc("GetOpenFileNameW")
	procCommDlgExtError        = comdlg32.NewProc("CommDlgExtendedError")
	procInitCommonCtrls        = comctl32.NewProc("InitCommonControlsEx")
	procGetModuleHandleW       = kernel32.NewProc("GetModuleHandleW")
	procCreateActCtxW          = kernel32.NewProc("CreateActCtxW")
	procActivateActCtx         = kernel32.NewProc("ActivateActCtx")
	procDeactivateActCtx       = kernel32.NewProc("DeactivateActCtx")
	procReleaseActCtx          = kernel32.NewProc("ReleaseActCtx")
)

const (
	commonControlsManifest = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0">
  <dependency>
    <dependentAssembly>
      <assemblyIdentity type="win32" name="Microsoft.Windows.Common-Controls" version="6.0.0.0" processorArchitecture="*" publicKeyToken="6595b64144ccf1df" language="*" />
    </dependentAssembly>
  </dependency>
</assembly>
`
)

var (
	actCtxOnce   sync.Once
	actCtxHandle uintptr

	dialogMu         sync.Mutex
	dialogRunMu      sync.Mutex
	dialogStates     = make(map[uintptr]*dialogState)
	dialogInitStates = make(map[uintptr]*dialogState)
	nextDialogID     uintptr
	dialogProc       = syscall.NewCallback(handleDialogMessage)
)

type actCtxW struct {
	cbSize                 uint32
	dwFlags                uint32
	lpSource               *uint16
	wProcessorArchitecture uint16
	wLangId                uint16
	lpAssemblyDirectory    *uint16
	lpResourceName         *uint16
	lpApplicationName      *uint16
	hModule                uintptr
}

type initCommonControlsEx struct {
	dwSize uint32
	dwICC  uint32
}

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

const (
	wsPopup    = 0x80000000
	wsCaption  = 0x00C00000
	wsSysMenu  = 0x00080000
	wsVisible  = 0x10000000
	wsChild    = 0x40000000
	wsTabStop  = 0x00010000
	wsBorder   = 0x00800000
	wsVScroll  = 0x00200000
	dsModal    = 0x00000080
	dsCenter   = 0x00000800
	dsSetFont  = 0x00000040
	ssNoPrefix = 0x00000080
	esAutoH    = 0x00000080
	bsDefault  = 0x00000001
	lbsNotify  = 0x00000001
	lbsNoInt   = 0x00000100

	ofnNoChangeDir   = 0x00000008
	ofnHideReadOnly  = 0x00000004
	ofnPathMustExist = 0x00000800
	ofnFileMustExist = 0x00001000
	ofnExplorer      = 0x00080000

	mbOK              = 0x00000000
	mbIconError       = 0x00000010
	mbIconInformation = 0x00000040
	mbSetForeground   = 0x00010000
	mbTopmost         = 0x00040000

	classButton  = 0x0080
	classEdit    = 0x0081
	classStatic  = 0x0082
	classListBox = 0x0083

	idOK     = 1
	idCancel = 2

	idPromptLabel = 1001
	idPromptEdit  = 1002
	idPeerList    = 1003

	wmClose      = 0x0010
	wmSetText    = 0x000C
	wmGetText    = 0x000D
	wmGetTextLen = 0x000E
	wmCommand    = 0x0111
	wmInitDialog = 0x0110

	emSetSel    = 0x00B1
	lbAddString = 0x0180
	lbSetCurSel = 0x0186
	lbGetCurSel = 0x0188
	lbnDblClk   = 2
)

func init() {
	if err := procSetProcessDPI.Find(); err == nil {
		// DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 == -4.
		if r, _, _ := procSetProcessDPI.Call(^uintptr(3)); r != 0 {
			return
		}
	}
	_, _, _ = procSetProcessDPIAware.Call()
}

type userObjectFlags struct {
	inherit  int32
	reserved int32
	flags    uint32
}

const (
	uoiFlags   = 1
	wsfVisible = 0x0001
)

// Available reports whether an interactive Windows desktop session can show
// native dialogs.
func Available() bool {
	hwinsta, _, _ := procGetProcessWinsta.Call()
	if hwinsta == 0 {
		return false
	}
	var flags userObjectFlags
	var needed uint32
	ok, _, _ := procGetUserObjectInfoW.Call(
		hwinsta,
		uoiFlags,
		uintptr(unsafe.Pointer(&flags)),
		unsafe.Sizeof(flags),
		uintptr(unsafe.Pointer(&needed)),
	)
	runtime.KeepAlive(&flags)
	if ok == 0 {
		return false
	}
	return flags.flags&wsfVisible != 0
}

func beginNativeUI() (uintptr, bool) {
	runtime.LockOSThread()

	handle := commonControlsActivationContext()
	if handle == 0 {
		return 0, false
	}
	var cookie uintptr
	ok, _, _ := procActivateActCtx.Call(handle, uintptr(unsafe.Pointer(&cookie)))
	if ok == 0 {
		return 0, false
	}
	icc := initCommonControlsEx{dwSize: uint32(unsafe.Sizeof(initCommonControlsEx{})), dwICC: 0x000040FF}
	_, _, _ = procInitCommonCtrls.Call(uintptr(unsafe.Pointer(&icc)))
	runtime.KeepAlive(&icc)
	return cookie, true
}

func endNativeUI(cookie uintptr, active bool) {
	if active {
		_, _, _ = procDeactivateActCtx.Call(0, cookie)
	}
	runtime.UnlockOSThread()
}

func commonControlsActivationContext() uintptr {
	actCtxOnce.Do(func() {
		manifestPath := filepath.Join(os.TempDir(), "flitzdrop-common-controls-v6.manifest")
		if err := os.WriteFile(manifestPath, []byte(commonControlsManifest), 0o644); err != nil {
			return
		}
		source, err := syscall.UTF16PtrFromString(manifestPath)
		if err != nil {
			return
		}
		ctx := actCtxW{
			cbSize:   uint32(unsafe.Sizeof(actCtxW{})),
			lpSource: source,
		}
		handle, _, _ := procCreateActCtxW.Call(uintptr(unsafe.Pointer(&ctx)))
		runtime.KeepAlive(&ctx)
		runtime.KeepAlive(source)
		if handle != 0 && handle != ^uintptr(0) {
			actCtxHandle = handle
		}
	})
	return actCtxHandle
}

func PickFile(title string) (string, error) {
	cookie, active := beginNativeUI()
	defer endNativeUI(cookie, active)

	titlePtr, err := syscall.UTF16PtrFromString(title)
	if err != nil {
		return "", fmt.Errorf("encode file picker title: %w", err)
	}
	filter := utf16.Encode([]rune("All files (*.*)\x00*.*\x00\x00"))
	if len(filter) == 0 {
		filter = []uint16{0, 0}
	}
	fileBuffer := make([]uint16, 32768)
	hInstance, _, _ := procGetModuleHandleW.Call(0)

	ofn := openFileName{
		lStructSize:    uint32(unsafe.Sizeof(openFileName{})),
		hInstance:      hInstance,
		lpstrFilter:    &filter[0],
		nFilterIndex:   1,
		lpstrFile:      &fileBuffer[0],
		nMaxFile:       uint32(len(fileBuffer)),
		lpstrTitle:     titlePtr,
		flags:          ofnExplorer | ofnFileMustExist | ofnPathMustExist | ofnNoChangeDir | ofnHideReadOnly,
		lpstrDefExt:    nil,
		lpTemplateName: nil,
	}
	result, _, _ := procGetOpenFileNameW.Call(uintptr(unsafe.Pointer(&ofn)))
	runtime.KeepAlive(&ofn)
	runtime.KeepAlive(filter)
	runtime.KeepAlive(fileBuffer)
	runtime.KeepAlive(titlePtr)
	if result == 0 {
		if code, _, _ := procCommDlgExtError.Call(); code != 0 {
			return "", fmt.Errorf("file picker failed with common dialog error 0x%x", code)
		}
		return "", nil
	}
	return syscall.UTF16ToString(fileBuffer), nil
}

func PromptText(title, prompt, initial string) (string, bool, error) {
	cookie, active := beginNativeUI()
	defer endNativeUI(cookie, active)

	state := &dialogState{
		kind:   dialogPrompt,
		title:  title,
		prompt: prompt,
		text:   initial,
	}
	template := buildPromptTemplate(title)
	if err := runDialog(template, state); err != nil {
		return "", false, err
	}
	return state.text, state.ok, nil
}

func PickPeer(title, prompt string, peers []discovery.Peer) (*discovery.Peer, bool, error) {
	if len(peers) == 0 {
		return nil, false, nil
	}
	cookie, active := beginNativeUI()
	defer endNativeUI(cookie, active)

	state := &dialogState{
		kind:     dialogPickPeer,
		title:    title,
		prompt:   prompt,
		peers:    peers,
		selected: -1,
	}
	template := buildPeerTemplate(title, true)
	if err := runDialog(template, state); err != nil {
		return nil, false, err
	}
	if !state.ok || state.selected < 0 || state.selected >= len(peers) {
		return nil, false, nil
	}
	selected := peers[state.selected]
	return &selected, true, nil
}

func ShowPeers(title string, peers []discovery.Peer) error {
	if len(peers) == 0 {
		return ShowInfo(title, "No FlitzDrop devices found on the local network.")
	}
	cookie, active := beginNativeUI()
	defer endNativeUI(cookie, active)

	state := &dialogState{
		kind:   dialogShowPeers,
		title:  title,
		prompt: "Discovered FlitzDrop devices:",
		peers:  peers,
	}
	template := buildPeerTemplate(title, false)
	return runDialog(template, state)
}

func ShowInfo(title, message string) error {
	return showMessageBox(title, message, mbOK|mbIconInformation)
}

func ShowError(title, message string) error {
	return showMessageBox(title, message, mbOK|mbIconError)
}

func showMessageBox(title, message string, flags uint32) error {
	cookie, active := beginNativeUI()
	defer endNativeUI(cookie, active)

	titlePtr, err := syscall.UTF16PtrFromString(title)
	if err != nil {
		return err
	}
	messagePtr, err := syscall.UTF16PtrFromString(message)
	if err != nil {
		return err
	}
	result, _, callErr := procMessageBoxW.Call(
		0,
		uintptr(unsafe.Pointer(messagePtr)),
		uintptr(unsafe.Pointer(titlePtr)),
		uintptr(flags|mbTopmost|mbSetForeground),
	)
	runtime.KeepAlive(titlePtr)
	runtime.KeepAlive(messagePtr)
	if result == 0 {
		return fmt.Errorf("message box failed: %v", callErr)
	}
	return nil
}

type dialogKind int

const (
	dialogPrompt dialogKind = iota
	dialogPickPeer
	dialogShowPeers
)

type dialogState struct {
	kind     dialogKind
	title    string
	prompt   string
	text     string
	peers    []discovery.Peer
	selected int
	ok       bool
}

func runDialog(template []uint32, state *dialogState) error {
	if len(template) == 0 {
		return errors.New("empty dialog template")
	}

	// Serialize modal dialogs. The OS thread is already locked by the caller,
	// so the modal message loop stays on one thread for the whole dialog.
	dialogRunMu.Lock()
	defer dialogRunMu.Unlock()

	dialogMu.Lock()
	nextDialogID++
	id := nextDialogID
	dialogInitStates[id] = state
	dialogMu.Unlock()
	defer func() {
		dialogMu.Lock()
		delete(dialogInitStates, id)
		dialogMu.Unlock()
	}()

	hInstance, _, _ := procGetModuleHandleW.Call(0)
	result, _, callErr := procDialogBoxIndirectParam.Call(
		hInstance,
		uintptr(unsafe.Pointer(&template[0])),
		0,
		dialogProc,
		id,
	)
	runtime.KeepAlive(template)
	runtime.KeepAlive(state)
	if result == ^uintptr(0) {
		if errno, ok := callErr.(syscall.Errno); ok && errno != 0 {
			return fmt.Errorf("dialog failed: %w", errno)
		}
		return errors.New("dialog failed")
	}
	return nil
}

func handleDialogMessage(hwnd, msg, wParam, lParam uintptr) uintptr {
	switch msg {
	case wmInitDialog:
		dialogMu.Lock()
		state := dialogInitStates[lParam]
		delete(dialogInitStates, lParam)
		if state != nil {
			dialogStates[hwnd] = state
		}
		dialogMu.Unlock()
		if state == nil {
			return 0
		}
		initializeDialog(hwnd, state)
		return 1

	case wmCommand:
		state := lookupDialogState(hwnd)
		if state == nil {
			return 0
		}
		controlID := uint16(wParam & 0xFFFF)
		notification := uint16(wParam >> 16)
		if controlID == idOK || (controlID == idPeerList && notification == lbnDblClk) {
			// Read the list box selection and other control values while the
			// dialog (and its child controls) still exist, BEFORE EndDialog
			// destroys the window. Reading LB_GETCURSEL after EndDialog would
			// return LB_ERR (-1) and lose the chosen peer.
			if !captureDialogValues(hwnd, state) {
				return 1
			}
			state.ok = true
			finishDialog(hwnd, state, true)
			return 1
		}
		if controlID == idCancel {
			finishDialog(hwnd, state, false)
			return 1
		}

	case wmClose:
		if state := lookupDialogState(hwnd); state != nil {
			finishDialog(hwnd, state, false)
			return 1
		}
	}
	return 0
}

func initializeDialog(hwnd uintptr, state *dialogState) {
	setDialogText(hwnd, idPromptLabel, state.prompt)
	switch state.kind {
	case dialogPrompt:
		setDialogText(hwnd, idPromptEdit, state.text)
		edit, _, _ := procGetDlgItem.Call(hwnd, idPromptEdit)
		if edit != 0 {
			_, _, _ = procSendMessageW.Call(edit, emSetSel, 0, ^uintptr(0))
			_, _, _ = procSetFocus.Call(edit)
		}
	case dialogPickPeer, dialogShowPeers:
		list, _, _ := procGetDlgItem.Call(hwnd, idPeerList)
		if list == 0 {
			return
		}
		for _, peer := range state.peers {
			label := peer.DisplayLabel()
			ptr, err := syscall.UTF16PtrFromString(label)
			if err != nil {
				continue
			}
			_, _, _ = procSendMessageW.Call(list, lbAddString, 0, uintptr(unsafe.Pointer(ptr)))
			runtime.KeepAlive(ptr)
		}
		if len(state.peers) > 0 {
			_, _, _ = procSendMessageW.Call(list, lbSetCurSel, 0, 0)
		}
		_, _, _ = procSetFocus.Call(list)
	}
}

// captureDialogValues reads the current control values out of the live dialog
// window. It returns false when a required selection is missing so the dialog
// can stay open instead of accepting an empty value.
func captureDialogValues(hwnd uintptr, state *dialogState) bool {
	switch state.kind {
	case dialogPrompt:
		if edit, _, _ := procGetDlgItem.Call(hwnd, idPromptEdit); edit != 0 {
			length, _, _ := procSendMessageW.Call(edit, wmGetTextLen, 0, 0)
			buffer := make([]uint16, int(length)+1)
			if len(buffer) > 0 {
				_, _, _ = procSendMessageW.Call(edit, wmGetText, uintptr(len(buffer)), uintptr(unsafe.Pointer(&buffer[0])))
				runtime.KeepAlive(buffer)
			}
			state.text = syscall.UTF16ToString(buffer)
		}
	case dialogPickPeer:
		state.selected = -1
		if list, _, _ := procGetDlgItem.Call(hwnd, idPeerList); list != 0 {
			result, _, _ := procSendMessageW.Call(list, lbGetCurSel, 0, 0)
			state.selected = int(int32(uint32(result)))
		}
		if state.selected < 0 || state.selected >= len(state.peers) {
			return false
		}
	case dialogShowPeers:
	}
	return true
}

func finishDialog(hwnd uintptr, state *dialogState, accepted bool) {
	dialogMu.Lock()
	delete(dialogStates, hwnd)
	dialogMu.Unlock()
	result := uintptr(0)
	if accepted {
		result = 1
	}
	_, _, _ = procEndDialog.Call(hwnd, result)
}

func lookupDialogState(hwnd uintptr) *dialogState {
	dialogMu.Lock()
	defer dialogMu.Unlock()
	return dialogStates[hwnd]
}

func setDialogText(hwnd uintptr, id uint16, text string) {
	ptr, err := syscall.UTF16PtrFromString(text)
	if err != nil {
		return
	}
	_, _, _ = procSetDlgItemTextW.Call(hwnd, uintptr(id), uintptr(unsafe.Pointer(ptr)))
	runtime.KeepAlive(ptr)
}

type dialogItem struct {
	style  uint32
	x, y   int16
	cx, cy int16
	id     uint16
	class  uint16
	text   string
}

func buildPromptTemplate(title string) []uint32 {
	items := []dialogItem{
		{style: wsChild | wsVisible | ssNoPrefix, x: 10, y: 10, cx: 300, cy: 18, id: idPromptLabel, class: classStatic},
		{style: wsChild | wsVisible | wsTabStop | wsBorder | esAutoH, x: 10, y: 32, cx: 300, cy: 14, id: idPromptEdit, class: classEdit},
		{style: wsChild | wsVisible | wsTabStop | bsDefault, x: 220, y: 64, cx: 42, cy: 16, id: idOK, class: classButton, text: "OK"},
		{style: wsChild | wsVisible | wsTabStop, x: 268, y: 64, cx: 42, cy: 16, id: idCancel, class: classButton, text: "Cancel"},
	}
	return buildDialogTemplate(title, 320, 92, items)
}

func buildPeerTemplate(title string, pick bool) []uint32 {
	okLabel := "Close"
	okX := int16(308)
	items := []dialogItem{
		{style: wsChild | wsVisible | ssNoPrefix, x: 10, y: 10, cx: 340, cy: 18, id: idPromptLabel, class: classStatic},
		{style: wsChild | wsVisible | wsTabStop | wsBorder | wsVScroll | lbsNotify | lbsNoInt, x: 10, y: 34, cx: 340, cy: 176, id: idPeerList, class: classListBox},
		{style: wsChild | wsVisible | wsTabStop | bsDefault, x: okX, y: 224, cx: 42, cy: 16, id: idOK, class: classButton, text: okLabel},
		{style: wsChild | wsVisible | wsTabStop, x: 308, y: 224, cx: 42, cy: 16, id: idCancel, class: classButton, text: "Cancel"},
	}
	if pick {
		okLabel = "Send"
		items[2].text = okLabel
		items[2].x = 260
		items[2].style = wsChild | wsVisible | wsTabStop | bsDefault
	} else {
		// ShowPeers has a single Close button.
		items[2].x = 308
		items = items[:3]
	}
	return buildDialogTemplate(title, 360, 252, items)
}

type dialogTemplateBuilder struct {
	data []byte
}

func (b *dialogTemplateBuilder) u16(v uint16) {
	b.data = append(b.data, byte(v), byte(v>>8))
}

func (b *dialogTemplateBuilder) i16(v int16) {
	b.u16(uint16(v))
}

func (b *dialogTemplateBuilder) u32(v uint32) {
	b.data = append(b.data, byte(v), byte(v>>8), byte(v>>16), byte(v>>24))
}

func (b *dialogTemplateBuilder) str(s string) {
	for _, unit := range utf16.Encode([]rune(s)) {
		b.u16(unit)
	}
	b.u16(0)
}

func (b *dialogTemplateBuilder) align4() {
	for len(b.data)%4 != 0 {
		b.data = append(b.data, 0)
	}
}

func buildDialogTemplate(title string, width, height int16, items []dialogItem) []uint32 {
	builder := &dialogTemplateBuilder{}
	builder.u32(wsPopup | wsCaption | wsSysMenu | wsVisible | dsModal | dsCenter | dsSetFont)
	builder.u32(0)
	builder.u16(uint16(len(items)))
	builder.i16(0)
	builder.i16(0)
	builder.i16(width)
	builder.i16(height)
	builder.u16(0) // no menu
	builder.u16(0) // default dialog class
	builder.str(title)
	// DS_SETFONT: 9-point Segoe UI for clean native dialog typography.
	builder.u16(9)
	builder.str("Segoe UI")

	for _, item := range items {
		builder.align4()
		builder.u32(item.style)
		builder.u32(0)
		builder.i16(item.x)
		builder.i16(item.y)
		builder.i16(item.cx)
		builder.i16(item.cy)
		builder.u16(item.id)
		builder.u16(0xFFFF)
		builder.u16(item.class)
		builder.str(item.text)
		builder.u16(0) // no creation data
	}
	builder.align4()

	words := make([]uint32, (len(builder.data)+3)/4)
	for index, value := range builder.data {
		words[index/4] |= uint32(value) << (8 * uint(index%4))
	}
	return words
}
