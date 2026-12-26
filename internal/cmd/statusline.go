package cmd

import (
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/display"
	"github.com/emmmdty/token-usage/internal/envutil"
	"github.com/emmmdty/token-usage/internal/fsutil"
	"github.com/emmmdty/token-usage/internal/i18n"
	"github.com/emmmdty/token-usage/internal/lockfile"
	"github.com/emmmdty/token-usage/internal/models"
	"github.com/spf13/cobra"
)

var (
	statuslineFormat     string
	statuslineProviders  string
	statuslineMax        int
	statuslineStaleAfter time.Duration
	statuslineRefreshBG  bool
)

var statuslineCmd = &cobra.Command{
	Use:     "statusline",
	Aliases: []string{"sl"},
	Short:   "Print a compact one-line quota status from local cache",
	Long: `Print a fast, one-line quota summary suitable for shell prompts, tmux,
Starship, Claude Code statusline, or IDE status bars.

By default this command is strictly read-only and reads the local overview
snapshot cache in a few milliseconds without making network requests or
spawning external CLIs. Pass --refresh-bg to optionally trigger a detached
background refresh when the snapshot is missing or stale.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return runStatusline()
	},
}

func init() {
	statuslineCmd.Flags().StringVar(&statuslineFormat, "format", "compact", "output format (compact|full|tmux|json)")
	statuslineCmd.Flags().StringVar(&statuslineProviders, "providers", "", "comma-separated provider filter (e.g. codex,antigravity,claude)")
	statuslineCmd.Flags().IntVar(&statuslineMax, "max", 3, "maximum number of items to display (0 = unlimited)")
	statuslineCmd.Flags().DurationVar(&statuslineStaleAfter, "stale-after", 15*time.Minute, "mark snapshot stale after this age")
	statuslineCmd.Flags().BoolVar(&statuslineRefreshBG, "refresh-bg", false, "spawn a detached background refresh when cache is missing or stale")
	rootCmd.AddCommand(statuslineCmd)
}

type statuslineItem struct {
	Provider       string  `json:"provider"`
	Code           string  `json:"code"`
	ProviderName   string  `json:"provider_name"`
	Account        string  `json:"account"`
	AccountDisplay string  `json:"account_display"`
	Window         string  `json:"window,omitempty"`
	Remaining      float64 `json:"remaining"`
	Exhausted      bool    `json:"exhausted"`
	ResetIn        string  `json:"reset_in,omitempty"`
	Tone           string  `json:"tone"`
	Pinned         bool    `json:"pinned,omitempty"`
	Balance        string  `json:"balance,omitempty"`
	IsPayG         bool    `json:"-"`
}

type statuslineJSON struct {
	Cached    bool             `json:"cached"`
	Stale     bool             `json:"stale"`
	FetchedAt string           `json:"fetched_at,omitempty"`
	Items     []statuslineItem `json:"items"`
}

func runStatusline() error {
	format := strings.ToLower(strings.TrimSpace(statuslineFormat))
	if jsonOutput {
		format = "json"
	}
	switch format {
	case "", "compact", "full", "tmux", "json":
		if format == "" {
			format = "compact"
		}
	default:
		return fmt.Errorf("%s", i18n.T("error.statusline.invalid_format", statuslineFormat))
	}

	cfgPath, err := getConfigPath()
	if err != nil {
		return err
	}
	cfg, err := config.LoadConfig(cfgPath)
	if err != nil {
		return err
	}

	snap, ok := loadOverviewSnapshot()
	now := time.Now()
	stale := !ok || (statuslineStaleAfter > 0 && now.Sub(snap.FetchedAt) > statuslineStaleAfter)

	if statuslineRefreshBG && stale {
		triggerBackgroundRefresh()
	}

	if !ok {
		if format == "json" {
			return printJSON(statuslineJSON{Cached: false, Stale: true, Items: []statuslineItem{}})
		}
		return writeOutput("TU --\n")
	}

	accounts := filterSnapshotAccounts(cfg, snap, "", "")
	items := buildStatuslineItems(cfg, accounts, statuslineProviders, statuslineMax, now)

	if format == "json" {
		return printJSON(statuslineJSON{
			Cached:    true,
			Stale:     stale,
			FetchedAt: snap.FetchedAt.UTC().Format(time.RFC3339),
			Items:     items,
		})
	}

	rendered := renderStatuslineText(items, format, stale, noColor || os.Getenv("NO_COLOR") != "")
	return writeOutput(rendered + "\n")
}

func buildStatuslineItems(cfg *config.Config, accounts []accountResult, providerList string, maxItems int, now time.Time) []statuslineItem {
	allowed := map[string]bool{}
	for _, raw := range strings.Split(providerList, ",") {
		p := strings.ToLower(strings.TrimSpace(raw))
		if p != "" {
			allowed[p] = true
		}
	}
	pinnedSet := accountPrefSet(cfg.PinnedAccounts)
	hiddenSet := accountPrefSet(cfg.HiddenAccounts)

	warnThresh := cfg.ColorThresholds.Warning
	if warnThresh == 0 {
		warnThresh = 50
	}
	dangerThresh := cfg.ColorThresholds.Danger
	if dangerThresh == 0 {
		dangerThresh = 80
	}

	providerCounts := map[string]int{}
	for _, a := range accounts {
		providerCounts[a.Provider]++
	}

	items := make([]statuslineItem, 0, len(accounts))
	for _, a := range accounts {
		if a.Error != "" || a.Usage == nil {
			continue
		}
		if len(allowed) > 0 && !allowed[strings.ToLower(a.Provider)] {
			continue
		}
		prefKey := canonicalPrefKey(a.Provider, a.Account)
		if hiddenSet[prefKey] {
			continue
		}
		item := statuslineItem{
			Provider:       a.Provider,
			Code:           statuslineCode(a),
			ProviderName:   firstNonEmpty(a.ProviderShort, a.ProviderDisplay, a.Provider),
			Account:        a.Account,
			AccountDisplay: firstNonEmpty(a.AccountDisplay, display.MaskAccount(a.Account)),
			Pinned:         pinnedSet[prefKey],
		}
		if a.Mode == string(providerModePayG) {
			bal := strings.TrimSpace(a.Usage.Note)
			bal = strings.TrimPrefix(bal, "balance:")
			bal = strings.TrimPrefix(bal, "Balance:")
			bal = strings.TrimPrefix(bal, "余额：")
			bal = strings.TrimPrefix(bal, "余额:")
			item.Balance = strings.TrimSpace(bal)
			if item.Balance == "" {
				item.Balance = "n/a"
			}
			item.IsPayG = true
			item.Remaining = 100
			item.Tone = "ok"
			if providerCounts[a.Provider] > 1 && item.AccountDisplay != "" {
				item.Code = item.Code + ":" + shortenLabel(item.AccountDisplay, 8)
			}
			items = append(items, item)
			continue
		}

		winName, win := pickTightestWindow(a.Usage)
		if win == nil {
			continue
		}
		item.Window = winName
		item.Exhausted = win.Status == "exhausted"
		if win.Remaining != nil {
			item.Remaining = *win.Remaining
		} else {
			item.Remaining = math.Max(0, 100-win.Percent)
		}
		if item.Exhausted {
			item.Remaining = 0
		}
		if win.ResetsAt.Year() > 2000 && win.ResetsAt.After(now) {
			item.ResetIn = formatShortDuration(win.ResetsAt.Sub(now))
		}
		used := 100 - item.Remaining
		switch {
		case item.Exhausted || used >= float64(dangerThresh):
			item.Tone = "danger"
		case used >= float64(warnThresh):
			item.Tone = "warning"
		default:
			item.Tone = "ok"
		}
		if providerCounts[a.Provider] > 1 && item.AccountDisplay != "" {
			item.Code = item.Code + ":" + shortenLabel(item.AccountDisplay, 8)
		}
		items = append(items, item)
	}

	// Sort: pinned first, then subscriptions ahead of payg, then lowest
	// remaining first so the tightest quota is always visible.
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Pinned != items[j].Pinned {
			return items[i].Pinned
		}
		iPayG := items[i].IsPayG || items[i].Balance != ""
		jPayG := items[j].IsPayG || items[j].Balance != ""
		if iPayG != jPayG {
			return !iPayG
		}
		if items[i].Remaining != items[j].Remaining {
			return items[i].Remaining < items[j].Remaining
		}
		return items[i].Code < items[j].Code
	})

	if maxItems > 0 && len(items) > maxItems {
		items = items[:maxItems]
	}
	return items
}

func renderStatuslineText(items []statuslineItem, format string, stale, plain bool) string {
	if len(items) == 0 {
		return "TU --"
	}
	parts := make([]string, 0, len(items))
	for _, it := range items {
		var seg string
		if it.IsPayG || it.Balance != "" {
			label := it.Code
			if format == "full" {
				label = it.ProviderName
			}
			bal := it.Balance
			if bal == "" {
				bal = "n/a"
			}
			seg = fmt.Sprintf("%s %s", label, bal)
		} else {
			pct := display.Percent(it.Remaining)
			if it.Exhausted {
				pct = "0%"
			}
			label := it.Code
			if format == "full" {
				label = it.ProviderName
				if it.AccountDisplay != "" && it.AccountDisplay != "local" {
					label += "(" + it.AccountDisplay + ")"
				}
			}
			if it.ResetIn != "" {
				seg = fmt.Sprintf("%s %s %s", label, pct, it.ResetIn)
			} else {
				seg = fmt.Sprintf("%s %s", label, pct)
			}
		}
		if format == "tmux" {
			// Escape '#' so untrusted provider/account strings cannot inject
			// tmux #[...] style directives or #(...) shell commands.
			seg = strings.ReplaceAll(seg, "#", "##")
			if !plain {
				seg = wrapTmuxTone(seg, it.Tone)
			}
		}
		parts = append(parts, seg)
	}
	out := strings.Join(parts, " | ")
	if stale {
		out = "~" + out
	}
	return out
}

func wrapTmuxTone(text, tone string) string {
	switch tone {
	case "danger":
		return "#[fg=red]" + text + "#[default]"
	case "warning":
		return "#[fg=yellow]" + text + "#[default]"
	default:
		return "#[fg=green]" + text + "#[default]"
	}
}

func statuslineCode(a accountResult) string {
	switch strings.ToLower(a.Provider) {
	case "codex":
		return "CDX"
	case "antigravity":
		return "AGY"
	case "claude":
		return "CLD"
	case "opencode":
		return "OC"
	case "volcengine":
		return "VE"
	case "bailian":
		return "BL"
	}
	if a.ProviderCode != "" {
		return a.ProviderCode
	}
	name := firstNonEmpty(a.ProviderShort, a.ProviderDisplay, a.Provider)
	return shortenLabel(name, 8)
}

func pickTightestWindow(u *models.Usage) (string, *models.QuotaWindow) {
	if u == nil {
		return "", nil
	}
	candidates := []struct {
		name string
		w    models.QuotaWindow
	}{
		{"rolling", u.Rolling},
		{"weekly", u.Weekly},
		{"monthly", u.Monthly},
	}
	var bestName string
	var best *models.QuotaWindow
	bestRem := 101.0
	for i := range candidates {
		w := candidates[i].w
		if w.Status != "ok" && w.Status != "exhausted" {
			continue
		}
		rem := math.Max(0, 100-w.Percent)
		if w.Remaining != nil {
			rem = *w.Remaining
		}
		if w.Status == "exhausted" {
			rem = 0
		}
		if best == nil || rem < bestRem {
			bestRem = rem
			bestName = candidates[i].name
			wCopy := w
			best = &wCopy
		}
	}
	return bestName, best
}

func formatShortDuration(d time.Duration) string {
	if d <= 0 {
		return "0m"
	}
	if d < time.Hour {
		mins := int(math.Ceil(d.Minutes()))
		if mins < 1 {
			mins = 1
		}
		return fmt.Sprintf("%dm", mins)
	}
	if d < 24*time.Hour {
		h := int(d.Hours())
		m := int(d.Minutes()) % 60
		if m == 0 || h >= 10 {
			return fmt.Sprintf("%dh", h)
		}
		return fmt.Sprintf("%dh%dm", h, m)
	}
	days := int(d.Hours() / 24)
	remH := int(d.Hours()) % 24
	if remH == 0 {
		return fmt.Sprintf("%dd", days)
	}
	return fmt.Sprintf("%dd%dh", days, remH)
}

func shortenLabel(s string, maxRunes int) string {
	runes := []rune(strings.TrimSpace(s))
	if len(runes) <= maxRunes {
		return string(runes)
	}
	return string(runes[:maxRunes])
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func canonicalPrefKey(providerID, account string) string {
	return strings.ToLower(strings.TrimSpace(providerID)) + "/" + strings.ToLower(strings.TrimSpace(account))
}

func accountPrefSet(list []string) map[string]bool {
	out := make(map[string]bool, len(list))
	for _, raw := range list {
		if k := strings.ToLower(strings.TrimSpace(raw)); k != "" {
			out[k] = true
		}
	}
	return out
}

// triggerBackgroundRefresh spawns a single detached child process to refresh
// overview-snapshot.json in the background. A non-blocking lock file prevents
// rapid prompt/tmux ticks from launching duplicate refreshes.
var triggerBackgroundRefresh = func() {
	snapPath, ok := overviewSnapshotPath()
	if !ok {
		return
	}
	lockPath := filepath.Join(filepath.Dir(snapPath), "bg-refresh.lock")
	lock, err := lockfile.TryAcquire(lockPath)
	if err != nil {
		return
	}
	// Release immediately before spawning? Keep a minimal debounce stamp so
	// concurrent ticks within 30s don't storm.
	stampPath := filepath.Join(filepath.Dir(snapPath), "bg-refresh.stamp")
	if info, statErr := os.Stat(stampPath); statErr == nil && time.Since(info.ModTime()) < 30*time.Second {
		_ = lock.Release()
		return
	}
	_ = fsutil.WriteFileAtomic(stampPath, []byte(time.Now().UTC().Format(time.RFC3339)), 0o600)
	_ = lock.Release()

	exe, err := os.Executable()
	if err != nil || exe == "" {
		return
	}
	overrides := map[string]string{}
	for _, k := range []string{"CODEX_HOME", "TOKEN_USAGE_AGY_BIN", "TOKEN_USAGE_CODEX_BIN", "TOKEN_USAGE_KEYRING_DISABLED"} {
		if v := os.Getenv(k); v != "" {
			overrides[k] = v
		}
	}
	cmd := exec.Command(exe, "--quiet-refresh")
	cmd.Env = envutil.SanitizedEnv(overrides)
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = nil
	_ = cmd.Start()
}
