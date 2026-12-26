package main

import (
	"context"
	"sync/atomic"

	"github.com/emmmdty/token-usage/desktopcore"
	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// App exposes minimal, safe Wails runtime bindings to the embedded WebView.
// Only the per-process session token and window lifecycle controls are bound;
// all business logic stays behind the authenticated /api/v1/* handler.
type App struct {
	ctx      context.Context
	session  *desktopcore.Session
	quitting atomic.Bool
	compact  atomic.Bool
}

func newApp(session *desktopcore.Session) *App {
	return &App{session: session}
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	a.session.StartBackground()
}

func (a *App) beforeClose(ctx context.Context) bool {
	if a.quitting.Load() {
		return false
	}
	// Only hide to tray when the platform actually renders a native tray icon
	// (Windows). On headless-tray platforms (Linux), closing the window exits
	// cleanly so the user is never stranded with an invisible process.
	if a.session == nil || !a.session.TraySupported() {
		a.quitting.Store(true)
		return false
	}
	wailsRuntime.WindowHide(ctx)
	return true
}

func (a *App) shutdown(_ context.Context) {
	a.quitting.Store(true)
	a.session.Close()
}

func (a *App) onSecondInstance(_ optionsSecondInstance) {
	a.ShowWindow()
}

// GetSessionToken returns the per-process random API token exclusively to the
// desktop WebView so the app enters the dashboard directly with zero token
// prompt.
func (a *App) GetSessionToken() string {
	if a.session == nil {
		return ""
	}
	return a.session.Token()
}

// ShowWindow restores and focuses the main desktop window from the system tray.
func (a *App) ShowWindow() {
	if a.ctx == nil {
		return
	}
	wailsRuntime.WindowUnminimise(a.ctx)
	wailsRuntime.WindowShow(a.ctx)
}

// ToggleCompactWindow switches the desktop window between the full dashboard
// layout and a slim always-handy compact monitor size, returning the new mode.
func (a *App) ToggleCompactWindow() bool {
	next := !a.compact.Load()
	a.compact.Store(next)
	if a.ctx != nil {
		if next {
			wailsRuntime.WindowSetSize(a.ctx, 440, 740)
		} else {
			wailsRuntime.WindowSetSize(a.ctx, 1180, 780)
		}
	}
	return next
}

// QuitApp exits the resident desktop application cleanly (removing the system
// tray icon and releasing single-instance locks).
func (a *App) QuitApp() {
	a.quitting.Store(true)
	if a.ctx != nil {
		wailsRuntime.Quit(a.ctx)
	}
}
