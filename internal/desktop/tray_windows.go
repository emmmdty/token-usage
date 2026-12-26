//go:build windows

package desktop

import (
	"context"
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32               = windows.NewLazySystemDLL("user32.dll")
	shell32              = windows.NewLazySystemDLL("shell32.dll")
	kernel32             = windows.NewLazySystemDLL("kernel32.dll")
	procRegisterClassExW = user32.NewProc("RegisterClassExW")
	procCreateWindowExW  = user32.NewProc("CreateWindowExW")
	procDestroyWindow    = user32.NewProc("DestroyWindow")
	procDefWindowProcW   = user32.NewProc("DefWindowProcW")
	procGetMessageW      = user32.NewProc("GetMessageW")
	procTranslateMessage = user32.NewProc("TranslateMessage")
	procDispatchMessageW = user32.NewProc("DispatchMessageW")
	procPostMessageW     = user32.NewProc("PostMessageW")
	procPostQuitMessage  = user32.NewProc("PostQuitMessage")
	procLoadIconW        = user32.NewProc("LoadIconW")
	procLoadImageW       = user32.NewProc("LoadImageW")
	procCreatePopupMenu  = user32.NewProc("CreatePopupMenu")
	procDestroyMenu      = user32.NewProc("DestroyMenu")
	procAppendMenuW      = user32.NewProc("AppendMenuW")
	procTrackPopupMenu   = user32.NewProc("TrackPopupMenu")
	procSetForegroundWin = user32.NewProc("SetForegroundWindow")
	procGetCursorPos     = user32.NewProc("GetCursorPos")
	procShellNotifyIconW = shell32.NewProc("Shell_NotifyIconW")
	procGetModuleHandleW = kernel32.NewProc("GetModuleHandleW")
)

const (
	wmClose         = 0x0010
	wmDestroy       = 0x0002
	wmCommand       = 0x0111
	wmLButtonUp     = 0x0202
	wmLButtonDblClk = 0x0203
	wmRButtonUp     = 0x0205
	wmContextMenu   = 0x007B
	wmApp           = 0x8000
	wmTrayCallback  = wmApp + 1
	wmTrayUpdate    = wmApp + 2

	nimAdd    = 0x00000000
	nimModify = 0x00000001
	nimDelete = 0x00000002

	nifMessage = 0x00000001
	nifIcon    = 0x00000002
	nifTip     = 0x00000004
	nifInfo    = 0x00000010

	niifInfo = 0x00000001

	idiApplication = 32512

	imageIcon     = 1
	lrDefaultSize = 0x0040
	lrShared      = 0x8000

	mfString    = 0x00000000
	mfGrayed    = 0x00000001
	mfDisabled  = 0x00000002
	mfChecked   = 0x00000008
	mfPopup     = 0x00000010
	mfSeparator = 0x00000800

	tpmRightButton = 0x0002
	tpmBottomAlign = 0x0020
	tpmReturnCmd   = 0x0100

	cmdOpenDashboard = 1001
	cmdRefreshNow    = 1002
	cmdQuit          = 1003
	cmdSwitchBase    = 2000
)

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

type winMsg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      point
}

type notifyIconDataW struct {
	cbSize           uint32
	hwnd             uintptr
	uID              uint32
	uFlags           uint32
	uCallbackMessage uint32
	hIcon            uintptr
	szTip            [128]uint16
	dwState          uint32
	dwStateMask      uint32
	szInfo           [256]uint16
	uVersion         uint32
	szInfoTitle      [64]uint16
	dwInfoFlags      uint32
}

type windowsTray struct {
	labels TrayLabels
	cb     TrayCallbacks

	mu        sync.Mutex
	hwnd      uintptr
	icon      uintptr
	state     TrayState
	switchMap map[uint32]TrayMenuAccount
}

var (
	activeWinTrayMu sync.Mutex
	activeWinTray   *windowsTray
)

func newPlatformTray(labels TrayLabels, cb TrayCallbacks) TrayController {
	return &windowsTray{
		labels:    labels,
		cb:        cb,
		switchMap: map[uint32]TrayMenuAccount{},
	}
}

func (t *windowsTray) NativeSupported() bool { return true }

func (t *windowsTray) Update(state TrayState) {
	t.mu.Lock()
	t.state = state
	hwnd := t.hwnd
	t.mu.Unlock()
	if hwnd != 0 {
		_, _, _ = procPostMessageW.Call(hwnd, wmTrayUpdate, 0, 0)
	}
}

func copyUTF16(dst []uint16, s string) {
	if len(dst) == 0 {
		return
	}
	u16, err := windows.UTF16FromString(s)
	if err != nil {
		dst[0] = 0
		return
	}
	if len(u16) > len(dst) {
		u16 = u16[:len(dst)]
		u16[len(u16)-1] = 0
	}
	copy(dst, u16)
}

func (t *windowsTray) showBalloon(title, body string) error {
	t.mu.Lock()
	hwnd := t.hwnd
	icon := t.icon
	tip := t.state.Tooltip
	t.mu.Unlock()
	if hwnd == 0 {
		return windows.ERROR_INVALID_WINDOW_HANDLE
	}
	var nid notifyIconDataW
	nid.cbSize = uint32(unsafe.Sizeof(nid))
	nid.hwnd = hwnd
	nid.uID = 1
	nid.uFlags = nifInfo | nifTip | nifIcon | nifMessage
	nid.uCallbackMessage = wmTrayCallback
	nid.hIcon = icon
	nid.dwInfoFlags = niifInfo
	if tip == "" {
		tip = "Token Usage"
	}
	copyUTF16(nid.szTip[:], tip)
	copyUTF16(nid.szInfoTitle[:], title)
	copyUTF16(nid.szInfo[:], body)
	r, _, err := procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
	if r == 0 {
		return err
	}
	return nil
}

func (t *windowsTray) updateTooltipLocked() {
	if t.hwnd == 0 {
		return
	}
	tip := sanitizeNotifyText(t.state.Tooltip, 120)
	if tip == "" {
		tip = "Token Usage"
	}
	var nid notifyIconDataW
	nid.cbSize = uint32(unsafe.Sizeof(nid))
	nid.hwnd = t.hwnd
	nid.uID = 1
	nid.uFlags = nifTip
	copyUTF16(nid.szTip[:], tip)
	_, _, _ = procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
}

func (t *windowsTray) Run(ctx context.Context) error {
	errCh := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		errCh <- t.runMessageLoop(ctx)
	}()
	return <-errCh
}

func (t *windowsTray) runMessageLoop(ctx context.Context) error {
	activeWinTrayMu.Lock()
	activeWinTray = t
	notifyBalloonHook = t.showBalloon
	activeWinTrayMu.Unlock()
	defer func() {
		activeWinTrayMu.Lock()
		if activeWinTray == t {
			activeWinTray = nil
			notifyBalloonHook = nil
		}
		activeWinTrayMu.Unlock()
	}()

	hInst, _, _ := procGetModuleHandleW.Call(0)
	className, err := windows.UTF16PtrFromString("TokenUsageTrayWindow")
	if err != nil {
		return err
	}
	icon := loadTrayIcon(hInst)

	wc := wndClassExW{
		cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		lpfnWndProc:   syscall.NewCallback(winTrayWndProc),
		hInstance:     hInst,
		hIcon:         icon,
		lpszClassName: className,
	}
	_, _, _ = procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	hwnd, _, createErr := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(className)),
		0,
		0, 0, 0, 0,
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		return createErr
	}

	t.mu.Lock()
	t.hwnd = hwnd
	t.icon = icon
	tip := sanitizeNotifyText(t.state.Tooltip, 120)
	t.mu.Unlock()
	if tip == "" {
		tip = "Token Usage"
	}

	var nid notifyIconDataW
	nid.cbSize = uint32(unsafe.Sizeof(nid))
	nid.hwnd = hwnd
	nid.uID = 1
	nid.uFlags = nifMessage | nifIcon | nifTip
	nid.uCallbackMessage = wmTrayCallback
	nid.hIcon = icon
	copyUTF16(nid.szTip[:], tip)
	_, _, _ = procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))
	defer func() {
		t.removeTrayIcon()
	}()

	doneWatcher := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_, _, _ = procPostMessageW.Call(hwnd, wmClose, 0, 0)
		case <-doneWatcher:
		}
	}()
	defer close(doneWatcher)

	var m winMsg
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

func appendMenuString(menu uintptr, flags uint32, id uintptr, text string) {
	ptr, err := windows.UTF16PtrFromString(text)
	if err != nil {
		return
	}
	_, _, _ = procAppendMenuW.Call(menu, uintptr(flags), id, uintptr(unsafe.Pointer(ptr)))
}

func (t *windowsTray) showContextMenu(hwnd uintptr) {
	menu, _, _ := procCreatePopupMenu.Call()
	if menu == 0 {
		return
	}
	defer func() { _, _, _ = procDestroyMenu.Call(menu) }()

	t.mu.Lock()
	st := t.state
	t.switchMap = map[uint32]TrayMenuAccount{}
	nextID := uint32(cmdSwitchBase)

	if summary := sanitizeNotifyText(st.Summary, 90); summary != "" {
		appendMenuString(menu, mfString|mfDisabled|mfGrayed, 0, summary)
		_, _, _ = procAppendMenuW.Call(menu, mfSeparator, 0, 0)
	}

	appendMenuString(menu, mfString, cmdOpenDashboard, fallbackLabel(t.labels.OpenDashboard, "Open Dashboard"))
	appendMenuString(menu, mfString, cmdRefreshNow, fallbackLabel(t.labels.RefreshNow, "Refresh Now"))

	var codexAccts, agyAccts []TrayMenuAccount
	for _, a := range st.Accounts {
		switch a.Provider {
		case "codex":
			codexAccts = append(codexAccts, a)
		case "antigravity":
			agyAccts = append(agyAccts, a)
		}
	}
	if len(codexAccts) > 0 || len(agyAccts) > 0 {
		_, _, _ = procAppendMenuW.Call(menu, mfSeparator, 0, 0)
	}
	if len(codexAccts) > 0 {
		sub, _, _ := procCreatePopupMenu.Call()
		if sub != 0 {
			for _, a := range codexAccts {
				id := nextID
				nextID++
				t.switchMap[id] = a
				flags := uint32(mfString)
				if a.Active {
					flags |= mfChecked
				}
				appendMenuString(sub, flags, uintptr(id), sanitizeNotifyText(a.Label, 80))
			}
			appendMenuString(menu, mfPopup, sub, fallbackLabel(t.labels.SwitchCodex, "Switch Codex"))
		}
	}
	if len(agyAccts) > 0 {
		sub, _, _ := procCreatePopupMenu.Call()
		if sub != 0 {
			for _, a := range agyAccts {
				id := nextID
				nextID++
				t.switchMap[id] = a
				flags := uint32(mfString)
				if a.Active {
					flags |= mfChecked
				}
				appendMenuString(sub, flags, uintptr(id), sanitizeNotifyText(a.Label, 80))
			}
			appendMenuString(menu, mfPopup, sub, fallbackLabel(t.labels.SwitchGemini, "Switch Gemini"))
		}
	}
	t.mu.Unlock()

	_, _, _ = procAppendMenuW.Call(menu, mfSeparator, 0, 0)
	appendMenuString(menu, mfString, cmdQuit, fallbackLabel(t.labels.Quit, "Quit"))

	var pt point
	_, _, _ = procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	_, _, _ = procSetForegroundWin.Call(hwnd)
	cmdID, _, _ := procTrackPopupMenu.Call(
		menu,
		tpmRightButton|tpmBottomAlign|tpmReturnCmd,
		uintptr(pt.x),
		uintptr(pt.y),
		0,
		hwnd,
		0,
	)
	if cmdID != 0 {
		t.dispatchMenuCommand(uint32(cmdID))
	}
}

func (t *windowsTray) dispatchMenuCommand(id uint32) {
	switch id {
	case cmdOpenDashboard:
		if t.cb.OnOpenDashboard != nil {
			go t.cb.OnOpenDashboard()
		}
	case cmdRefreshNow:
		if t.cb.OnRefresh != nil {
			go t.cb.OnRefresh()
		}
	case cmdQuit:
		if t.cb.OnQuit != nil {
			go t.cb.OnQuit()
		}
	default:
		t.mu.Lock()
		acct, ok := t.switchMap[id]
		t.mu.Unlock()
		if ok && t.cb.OnSwitchAccount != nil {
			go t.cb.OnSwitchAccount(acct.Provider, acct.Account)
		}
	}
}

// loadTrayIcon loads the application's embedded icon resource from the
// executable (Wails/winres embeds RT_GROUP_ICON as ID 3; standard rsrc tools
// often use ID 1) and falls back to the system default icon when running as a
// plain CLI binary without embedded resources.
func loadTrayIcon(hInst uintptr) uintptr {
	if hInst != 0 {
		for _, id := range []uintptr{3, 1} {
			if h, _, _ := procLoadImageW.Call(hInst, id, imageIcon, 0, 0, lrDefaultSize|lrShared); h != 0 {
				return h
			}
			if h, _, _ := procLoadIconW.Call(hInst, id); h != 0 {
				return h
			}
		}
	}
	h, _, _ := procLoadIconW.Call(0, idiApplication)
	return h
}

func fallbackLabel(v, def string) string {
	if v != "" {
		return v
	}
	return def
}

func winTrayWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	activeWinTrayMu.Lock()
	t := activeWinTray
	activeWinTrayMu.Unlock()

	switch msg {
	case wmTrayCallback:
		switch uint32(lParam) {
		case wmLButtonUp, wmLButtonDblClk:
			if t != nil && t.cb.OnOpenDashboard != nil {
				go t.cb.OnOpenDashboard()
			}
		case wmRButtonUp, wmContextMenu:
			if t != nil {
				t.showContextMenu(hwnd)
			}
		}
		return 0
	case wmTrayUpdate:
		if t != nil {
			t.mu.Lock()
			t.updateTooltipLocked()
			t.mu.Unlock()
		}
		return 0
	case wmCommand:
		if t != nil {
			t.dispatchMenuCommand(uint32(wParam & 0xffff))
		}
		return 0
	case wmClose:
		if t != nil {
			t.removeTrayIcon()
		}
		_, _, _ = procDestroyWindow.Call(hwnd)
		return 0
	case wmDestroy:
		if t != nil {
			t.removeTrayIcon()
		}
		_, _, _ = procPostQuitMessage.Call(0)
		return 0
	}
	ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return ret
}

func (t *windowsTray) removeTrayIcon() {
	t.mu.Lock()
	hwnd := t.hwnd
	t.hwnd = 0
	t.mu.Unlock()
	if hwnd == 0 {
		return
	}
	var del notifyIconDataW
	del.cbSize = uint32(unsafe.Sizeof(del))
	del.hwnd = hwnd
	del.uID = 1
	_, _, _ = procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&del)))
}
