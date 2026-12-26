//go:build windows

package desktop

import (
	"context"
	"os/exec"
	"time"

	"github.com/emmmdty/token-usage/internal/envutil"
)

// notifyBalloonHook is set by an active Windows system tray so notifications
// use Shell_NotifyIconW NIF_INFO directly without spawning PowerShell.
var notifyBalloonHook func(title, body string) error

func sendPlatformNotification(title, body string) error {
	activeWinTrayMu.Lock()
	hook := notifyBalloonHook
	activeWinTrayMu.Unlock()
	if hook != nil {
		if err := hook(title, body); err == nil {
			return nil
		}
	}
	ps, err := exec.LookPath("powershell.exe")
	if err != nil || ps == "" {
		return nil
	}
	// Pass title/body exclusively via environment variables so untrusted text
	// is never interpolated into PowerShell source.
	const script = `
Add-Type -AssemblyName System.Windows.Forms
$n = New-Object System.Windows.Forms.NotifyIcon
$n.Icon = [System.Drawing.SystemIcons]::Information
$n.Visible = $true
$n.ShowBalloonTip(5000, $env:TU_NOTIFY_TITLE, $env:TU_NOTIFY_BODY, [System.Windows.Forms.ToolTipIcon]::Info)
Start-Sleep -Milliseconds 1200
$n.Dispose()
`
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, ps, "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", script)
	cmd.Env = envutil.SanitizedEnv(map[string]string{
		"TU_NOTIFY_TITLE": title,
		"TU_NOTIFY_BODY":  body,
	})
	return cmd.Run()
}
