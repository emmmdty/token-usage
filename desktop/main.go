package main

import (
	"context"
	_ "embed"
	"flag"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/emmmdty/token-usage/desktopcore"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/linux"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
)

//go:embed build/appicon.png
var appIconPNG []byte

type optionsSecondInstance = options.SecondInstanceData

func main() {
	minimized := flag.Bool("minimized", false, "start hidden in the system tray")
	interval := flag.Duration("interval", 5*time.Minute, "background quota refresh interval (minimum 1m)")
	noNotify := flag.Bool("no-notify", false, "disable OS desktop notifications")
	lowThreshold := flag.Int("low-threshold", 15, "remaining percentage threshold for low-quota alerts")
	flag.Parse()

	var app *App
	session, err := desktopcore.NewSession(context.Background(), desktopcore.Options{
		RefreshInterval: *interval,
		LowThreshold:    *lowThreshold,
		EnableNotify:    !*noNotify,
		OnOpenDashboard: func() {
			if app != nil {
				app.ShowWindow()
			}
		},
		OnQuit: func() {
			if app != nil {
				app.QuitApp()
			}
		},
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "Token Usage Desktop: %v\n", err)
		os.Exit(1)
	}
	defer session.Close()

	app = newApp(session)

	err = wails.Run(&options.App{
		Title:             "Token Usage",
		Width:             1180,
		Height:            780,
		MinWidth:          420,
		MinHeight:         560,
		StartHidden:       *minimized && session.TraySupported(),
		HideWindowOnClose: false, // handled explicitly in beforeClose so QuitApp exits cleanly
		AssetServer: &assetserver.Options{
			Assets:  desktopcore.AssetsFS(),
			Handler: desktopcore.NewAssetAPIHandler(session),
			Middleware: func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					desktopcore.DesktopSecurityHeaders(w.Header())
					next.ServeHTTP(w, r)
				})
			},
		},
		BackgroundColour: &options.RGBA{R: 18, G: 20, B: 24, A: 255},
		OnStartup:        app.startup,
		OnBeforeClose:    app.beforeClose,
		OnShutdown:       app.shutdown,
		Bind:             []interface{}{app},
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId:               "com.emmmdty.token-usage.desktop",
			OnSecondInstanceLaunch: app.onSecondInstance,
		},
		Windows: &windows.Options{
			WebviewIsTransparent: false,
			WindowIsTranslucent:  false,
			Theme:                windows.SystemDefault,
		},
		Linux: &linux.Options{
			Icon:        appIconPNG,
			ProgramName: "Token Usage",
		},
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "Token Usage Desktop: %v\n", err)
		os.Exit(1)
	}
}
