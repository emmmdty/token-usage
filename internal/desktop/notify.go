// Package desktop provides cross-platform (Windows and Linux) desktop
// integration for token-usage: OS notifications, deduplicated quota alert
// evaluation, and a pure-Go system tray runner.
package desktop

import (
	"strings"

	"github.com/emmmdty/token-usage/internal/display"
)

const (
	maxNotifyTitleRunes = 80
	maxNotifyBodyRunes  = 240
)

// sanitizeNotifyText removes control/bidi characters, collapses newlines, and
// trims text to a safe display length before passing it to OS notification
// APIs.
func sanitizeNotifyText(s string, maxRunes int) string {
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.TrimSpace(display.SanitizeControl(s))
	runes := []rune(s)
	if maxRunes > 0 && len(runes) > maxRunes {
		return string(runes[:maxRunes-1]) + "…"
	}
	return s
}

// Notify dispatches a best-effort OS desktop notification on Windows or
// Linux. Callers must only pass masked/sanitized user-facing text — never raw
// secrets or credentials.
func Notify(title, body string) error {
	cleanTitle := sanitizeNotifyText(title, maxNotifyTitleRunes)
	cleanBody := sanitizeNotifyText(body, maxNotifyBodyRunes)
	if cleanTitle == "" {
		cleanTitle = "Token Usage"
	}
	if cleanBody == "" {
		return nil
	}
	return sendPlatformNotification(cleanTitle, cleanBody)
}
