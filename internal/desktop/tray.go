package desktop

import "context"

// TrayMenuAccount represents one managed Codex or Antigravity account shown in
// the system tray's quick-switch menu.
type TrayMenuAccount struct {
	Provider string
	Account  string
	Label    string
	Active   bool
}

// TrayLabels supplies localized menu strings to the platform tray UI.
type TrayLabels struct {
	OpenDashboard string
	RefreshNow    string
	SwitchCodex   string
	SwitchGemini  string
	Quit          string
}

// TrayState holds the latest sanitized quota summary and switchable accounts
// displayed by the system tray.
type TrayState struct {
	Tooltip  string
	Summary  string
	Accounts []TrayMenuAccount
}

// TrayCallbacks wires user clicks from the native tray back into the app.
type TrayCallbacks struct {
	OnOpenDashboard func()
	OnRefresh       func()
	OnSwitchAccount func(provider, account string)
	OnQuit          func()
}

// TrayController abstracts the OS system tray lifecycle. On Windows it renders
// a native Win32 Shell_NotifyIconW tray with right-click quick-switch menus;
// on Linux/other platforms it runs headless until ctx is canceled.
type TrayController interface {
	Update(state TrayState)
	Run(ctx context.Context) error
	NativeSupported() bool
}

// NewTray creates the platform TrayController implementation.
func NewTray(labels TrayLabels, cb TrayCallbacks) TrayController {
	return newPlatformTray(labels, cb)
}

// TraySupported reports whether the current platform renders a native system
// tray icon (Windows) vs running headless.
func TraySupported() bool {
	return newPlatformTray(TrayLabels{}, TrayCallbacks{}).NativeSupported()
}
