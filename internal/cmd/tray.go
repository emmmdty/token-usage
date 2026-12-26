package cmd

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/emmmdty/token-usage/internal/agy"
	"github.com/emmmdty/token-usage/internal/auth"
	"github.com/emmmdty/token-usage/internal/codex"
	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/desktop"
	"github.com/emmmdty/token-usage/internal/display"
	"github.com/emmmdty/token-usage/internal/i18n"
	"github.com/emmmdty/token-usage/internal/lockfile"
	"github.com/emmmdty/token-usage/internal/webui"
	"github.com/spf13/cobra"
)

var (
	trayPort         int
	trayInterval     time.Duration
	trayNoNotify     bool
	trayOpenOnStart  bool
	trayLowThreshold int
)

var trayCmd = &cobra.Command{
	Use:     "tray",
	Aliases: []string{"daemon", "bg"},
	Short:   "Run a resident tray / background hot-cache and notification service",
	Long: `Start Token Usage in resident background mode with an embedded loopback GUI
server, periodic quota cache warming, and deduplicated OS desktop alerts.

On Windows this attaches a native system tray icon (left-click opens the
standalone dashboard window; right-click shows live quota status and quick
Codex / Antigravity account switching). On Linux/WSL it runs the same hot-cache
server and sends desktop notifications via notify-send when available.

A single-instance lock prevents duplicate background daemons.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return runTray()
	},
}

func init() {
	trayCmd.Flags().IntVar(&trayPort, "port", 0, "port for the local GUI server (0 picks a free port)")
	trayCmd.Flags().DurationVar(&trayInterval, "interval", 5*time.Minute, "background refresh interval (minimum 1m)")
	trayCmd.Flags().BoolVar(&trayNoNotify, "no-notify", false, "disable OS desktop notifications")
	trayCmd.Flags().BoolVar(&trayOpenOnStart, "open", false, "open the standalone dashboard window on startup")
	trayCmd.Flags().IntVar(&trayLowThreshold, "low-threshold", 15, "remaining percentage threshold for low-quota alerts")
	rootCmd.AddCommand(trayCmd)
}

func trayLockPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "", fmt.Errorf("%s", i18n.T("error.query.home", err))
	}
	return filepath.Join(home, ".config", "token-usage", "cache", "tray.lock"), nil
}

func runTray() error {
	if trayPort < 0 || trayPort > 65535 {
		return fmt.Errorf("%s: invalid port %d", i18n.T("gui.api.listen_failed"), trayPort)
	}
	interval := trayInterval
	if interval < time.Minute {
		interval = time.Minute
	}
	lowThresh := trayLowThreshold
	if lowThresh <= 0 || lowThresh > 99 {
		lowThresh = 15
	}

	lockPath, err := trayLockPath()
	if err != nil {
		return err
	}
	lock, err := lockfile.TryAcquire(lockPath)
	if err != nil {
		return fmt.Errorf("%s", i18n.T("error.tray.already_running"))
	}
	defer func() { _ = lock.Release() }()

	auth.SetMasterPasswordPrompt(func() (string, error) {
		return "", auth.ErrMasterPasswordLocked
	})
	defer auth.SetMasterPasswordPrompt(nil)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	backend := &guiBackend{baseCtx: ctx}
	defer backend.shutdown()
	srv, err := webui.New(webui.Options{
		API:    backend.routes(),
		Port:   trayPort,
		OnQuit: stop,
	})
	if err != nil {
		return fmt.Errorf("%s: %s", i18n.T("gui.api.listen_failed"), display.SanitizeControl(err.Error()))
	}

	evaluator := desktop.NewAlertEvaluator(float64(lowThresh), 2*time.Hour)
	var refreshMu sync.Mutex
	var tray desktop.TrayController

	doRefresh := func() {
		if !refreshMu.TryLock() {
			return
		}
		defer refreshMu.Unlock()

		cfgPath, err := getConfigPath()
		if err != nil {
			return
		}
		cfg, err := config.LoadConfig(cfgPath)
		if err != nil {
			return
		}
		if backend.configureAuthAndLocked(cfg) {
			return
		}
		backend.quotaMu.Lock()
		results, qErr := fetchAndRender(cfg, "", "", true)
		backend.quotaMu.Unlock()
		if qErr != nil {
			return
		}
		trayState, alertSnaps := buildTrayState(cfg, results)
		if tray != nil {
			tray.Update(trayState)
		}
		if !trayNoNotify {
			for _, a := range evaluator.Evaluate(alertSnaps, time.Now()) {
				_ = desktop.Notify(a.Title, a.Body)
			}
		}
	}

	doSwitch := func(providerID, account string) {
		cfgPath, err := getConfigPath()
		if err != nil {
			return
		}
		cfg, err := config.LoadConfig(cfgPath)
		if err != nil {
			return
		}
		backend.writeMu.Lock()
		var switchErr error
		switch providerID {
		case "codex":
			if mgr, mErr := newCodexManager(cfg); mErr == nil {
				_, switchErr = mgr.Switch(ctx, account)
			} else {
				switchErr = mErr
			}
		case "antigravity":
			if mgr, mErr := newAgyManager(cfg); mErr == nil {
				_, switchErr = mgr.Switch(ctx, account)
			} else {
				switchErr = mErr
			}
		}
		backend.writeMu.Unlock()

		if !trayNoNotify {
			if switchErr != nil {
				_ = desktop.Notify(i18n.T("tray.alert.switch_failed_title"), display.SanitizeControl(switchErr.Error()))
			} else {
				_ = desktop.Notify(i18n.T("tray.alert.switch_ok_title"), i18n.T("tray.alert.switch_ok_body", providerID, display.MaskAccount(account)))
			}
		}
		go doRefresh()
	}

	tray = desktop.NewTray(desktop.TrayLabels{
		OpenDashboard: i18n.T("tray.menu.open"),
		RefreshNow:    i18n.T("tray.menu.refresh"),
		SwitchCodex:   i18n.T("tray.menu.switch_codex"),
		SwitchGemini:  i18n.T("tray.menu.switch_gemini"),
		Quit:          i18n.T("tray.menu.quit"),
	}, desktop.TrayCallbacks{
		OnOpenDashboard: func() { _ = webui.OpenAppWindow(srv.URL()) },
		OnRefresh:       func() { go doRefresh() },
		OnSwitchAccount: doSwitch,
		OnQuit:          stop,
	})

	// Seed tray state immediately from local cached snapshot if available.
	if cfgPath, err := getConfigPath(); err == nil {
		if cfg, err := config.LoadConfig(cfgPath); err == nil {
			if snap, ok := loadOverviewSnapshot(); ok {
				cached := filterSnapshotAccounts(cfg, snap, "", "")
				st, _ := buildTrayState(cfg, cached)
				tray.Update(st)
			}
		}
	}

	fmt.Printf("%s\n", i18n.T("output.tray.started", srv.URL(), interval.String()))
	if trayOpenOnStart {
		if err := webui.OpenAppWindow(srv.URL()); err != nil {
			fmt.Fprintf(os.Stderr, "%s\n", i18n.T("output.gui.open_failed", srv.URL()))
		}
	}

	// Start periodic warm-cache loop.
	go func() {
		doRefresh()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				doRefresh()
			}
		}
	}()

	srvErrCh := make(chan error, 1)
	go func() {
		srvErrCh <- srv.Serve(ctx)
	}()

	trayErr := tray.Run(ctx)
	stop()
	srvErr := <-srvErrCh
	if trayErr != nil {
		return trayErr
	}
	return srvErr
}

// buildTrayState converts sanitized quota results and managed Codex/agy
// accounts into compact tray tooltip/menu strings plus AlertEvaluator inputs.
func buildTrayState(cfg *config.Config, results []accountResult) (desktop.TrayState, []desktop.QuotaAlertSnapshot) {
	items := buildStatuslineItems(cfg, results, "", 3, time.Now())
	summary := renderStatuslineText(items, "compact", false, true)
	tooltip := "Token Usage"
	if summary != "" && summary != "TU --" {
		tooltip = "Token Usage · " + summary
	}

	remByKey := map[string]string{}
	for _, r := range results {
		if r.Error != "" || r.Usage == nil || r.Mode == string(providerModePayG) {
			continue
		}
		_, w := pickTightestWindow(r.Usage)
		if w == nil {
			continue
		}
		if w.Status == "exhausted" {
			remByKey[canonicalPrefKey(r.Provider, r.Account)] = "0%"
		} else {
			remByKey[canonicalPrefKey(r.Provider, r.Account)] = display.Percent(remainingValue(*w))
		}
	}

	activeMap := map[string]bool{}
	managedMap := map[string]bool{}
	var menuAccts []desktop.TrayMenuAccount

	for _, prov := range []string{"codex", "antigravity"} {
		for _, ref := range managedAccountRefs(cfg, prov) {
			key := canonicalPrefKey(prov, ref.Account)
			managedMap[key] = true
			if ref.Active {
				activeMap[key] = true
			}
			label := display.MaskAccount(ref.Account)
			if pct, ok := remByKey[key]; ok {
				label = fmt.Sprintf("%s (%s)", label, pct)
			}
			menuAccts = append(menuAccts, desktop.TrayMenuAccount{
				Provider: prov,
				Account:  ref.Account,
				Label:    display.SanitizeControl(label),
				Active:   ref.Active,
			})
		}
	}

	snaps := make([]desktop.QuotaAlertSnapshot, 0, len(results))
	for _, r := range results {
		key := canonicalPrefKey(r.Provider, r.Account)
		snap := desktop.QuotaAlertSnapshot{
			Provider:       r.Provider,
			ProviderLabel:  firstNonEmpty(r.ProviderShort, r.ProviderDisplay, r.Provider),
			Account:        r.Account,
			AccountDisplay: firstNonEmpty(r.AccountDisplay, display.MaskAccount(r.Account)),
			Managed:        managedMap[key],
			Active:         activeMap[key],
			PayG:           r.Mode == string(providerModePayG),
			HasError:       r.Error != "" || r.Usage == nil,
		}
		if !snap.HasError && !snap.PayG {
			_, w := pickTightestWindow(r.Usage)
			if w != nil {
				snap.Exhausted = w.Status == "exhausted"
				snap.Remaining = remainingValue(*w)
			} else {
				snap.HasError = true
			}
		}
		snaps = append(snaps, snap)
	}

	// Touch agy/codex packages explicitly so tests can verify seam compatibility.
	_ = codex.ErrProcessesRunning
	_ = agy.ErrSymlink

	return desktop.TrayState{
		Tooltip:  tooltip,
		Summary:  summary,
		Accounts: menuAccts,
	}, snaps
}

// Keep unused strings import out if not needed: ensure helper uses strings cleanly.
func normalizeTrayTooltip(s string) string {
	return strings.TrimSpace(display.SanitizeControl(s))
}
