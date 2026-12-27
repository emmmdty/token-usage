package cmd

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/display"
	"github.com/emmmdty/token-usage/internal/i18n"
	"github.com/emmmdty/token-usage/internal/models"
	"github.com/emmmdty/token-usage/internal/provider"
	"github.com/emmmdty/token-usage/internal/tui"
	"github.com/emmmdty/token-usage/internal/usagehistory"
	"golang.org/x/term"
)

type accountResult struct {
	Provider        string        `json:"provider"`
	ProviderCode    string        `json:"provider_code,omitempty"`
	ProviderDisplay string        `json:"provider_display,omitempty"`
	ProviderShort   string        `json:"provider_short,omitempty"`
	Mode            string        `json:"mode,omitempty"`
	Account         string        `json:"account"`
	AccountDisplay  string        `json:"account_display,omitempty"`
	Name            string        `json:"name"`
	PlanType        string        `json:"plan_type,omitempty"`
	Active          bool          `json:"active,omitempty"`
	Default         bool          `json:"default,omitempty"`
	Usage           *models.Usage `json:"quota,omitempty"`
	Error           string        `json:"error,omitempty"`
}

type quotaResponse struct {
	Version  string          `json:"version"`
	Accounts []accountResult `json:"accounts"`
}

// accountResultFromQuery converts one queryResult into the canonical
// accountResult representation shared by CLI, snapshots, and GUI streams.
func accountResultFromQuery(r queryResult) accountResult {
	mode := string(r.Target.Mode)
	if mode == string(providerModeOther) && r.Usage != nil && r.Usage.PlanType == "pay-as-you-go" {
		mode = string(providerModePayG)
	}
	ar := accountResult{
		Provider:        r.Target.ProviderID,
		ProviderCode:    r.Target.ProviderCode,
		ProviderDisplay: r.Target.Display,
		ProviderShort:   r.Target.ShortDisplay,
		Mode:            mode,
		Account:         r.Target.Account,
		AccountDisplay:  accountDisplay(r.Target.Account, usageAccount(r.Usage)),
		Name:            r.Target.Name,
		Active:          r.Target.Active,
		Default:         r.Target.Default,
	}
	if r.Err != nil {
		ar.Error = r.Err.Error()
	} else if r.Usage != nil {
		ar.Usage = models.FromProviderUsage(r.Usage)
		ar.PlanType = r.Usage.PlanType
	} else {
		ar.Error = "no quota data returned"
	}
	return ar
}

// recordQuotaTelemetry persists sanitized snapshot and history samples after
// a live quota fetch. It is best-effort and stores no secrets.
func recordQuotaTelemetry(results []accountResult, partial bool) {
	saveOverviewSnapshot(results, partial)
	now := time.Now().UTC()
	samples := make([]usagehistory.Sample, 0, len(results))
	for _, r := range results {
		if r.Error != "" || r.Usage == nil || r.Mode == string(providerModePayG) {
			continue
		}
		sm := usagehistory.Sample{
			Provider:  r.Provider,
			Account:   r.Account,
			Timestamp: now,
		}
		if r.Usage.Rolling.Status == "ok" || r.Usage.Rolling.Status == "exhausted" {
			v := remainingValue(r.Usage.Rolling)
			sm.Rolling = &v
		}
		if r.Usage.Weekly.Status == "ok" || r.Usage.Weekly.Status == "exhausted" {
			v := remainingValue(r.Usage.Weekly)
			sm.Weekly = &v
		}
		if r.Usage.Monthly.Status == "ok" || r.Usage.Monthly.Status == "exhausted" {
			v := remainingValue(r.Usage.Monthly)
			sm.Monthly = &v
		}
		if sm.Rolling != nil || sm.Weekly != nil || sm.Monthly != nil {
			samples = append(samples, sm)
		}
	}
	usagehistory.Record(samples)
}

func remainingValue(w models.QuotaWindow) float64 {
	if w.Status == "exhausted" {
		return 0
	}
	if w.Remaining != nil {
		return *w.Remaining
	}
	v := 100 - w.Percent
	if v < 0 {
		return 0
	}
	return v
}

// fetchAndRender resolves targets, queries them concurrently, and hands the
// results to the chosen renderer.
func fetchAndRender(cfg *config.Config, providerFilter, accountFilter string, jsonOut bool) ([]accountResult, error) {
	return fetchAndRenderWithProgress(cfg, providerFilter, accountFilter, jsonOut, nil)
}

func fetchAndRenderWithProgress(cfg *config.Config, providerFilter, accountFilter string, jsonOut bool, onProgress func(done, total int)) ([]accountResult, error) {
	return fetchAndRenderWithCallbacks(cfg, providerFilter, accountFilter, jsonOut, onProgress, nil)
}

// fetchAndRenderWithCallbacks is the shared quota query path. onProgress is
// called for every completed target, and onResult receives that target's
// account display model immediately after it completes. The final
// return value remains in stable target order so JSON, snapshots, and table
// output keep their existing deterministic ordering.
func fetchAndRenderWithCallbacks(cfg *config.Config, providerFilter, accountFilter string, jsonOut bool, onProgress func(done, total int), onResult func(done, total int, result accountResult)) ([]accountResult, error) {
	targets, notes, err := buildTargets(cfg, providerFilter, accountFilter)
	if err != nil {
		return nil, err
	}
	// Corrupted managed Codex stores are important enough to surface even
	// when other targets still produce rows.
	for _, n := range notes {
		if strings.HasPrefix(n, "codex/store: ") || strings.HasPrefix(n, "agy/store: ") {
			fmt.Fprintf(os.Stderr, "  · %s\n", n)
		}
	}

	if len(targets) == 0 {
		var extra string
		for _, n := range notes {
			extra += "\n  · " + n
		}
		if jsonOut {
			if extra != "" {
				fmt.Fprintln(os.Stderr, extra)
			}
			// Return an empty (non-nil) slice: the caller prints the JSON
			// exactly once, and an empty result must encode as [] not null.
			return []accountResult{}, nil
		}
		return nil, fmt.Errorf("%s", i18n.T("output.quota.no_accounts", extra))
	}

	showStderrProgress := onProgress == nil && !jsonOut && !quietRefresh && term.IsTerminal(int(os.Stdout.Fd()))
	if showStderrProgress {
		fmt.Fprintf(os.Stderr, i18n.T("output.quota.fetching"), len(targets))
	}

	results := runQueryTargetsStream(cfg, targets, func(_ int, res queryResult, done, total int) {
		if onProgress != nil {
			onProgress(done, total)
		}
		if showStderrProgress {
			fmt.Fprintf(os.Stderr, i18n.T("output.quota.fetching_progress"), done, total)
		}
		if onResult != nil {
			onResult(done, total, accountResultFromQuery(res))
		}
	})
	if showStderrProgress {
		fmt.Fprint(os.Stderr, "\r\033[K")
	}

	out := make([]accountResult, 0, len(results))
	for _, r := range results {
		out = append(out, accountResultFromQuery(r))
	}

	sortAccountResults(cfg, out)
	recordQuotaTelemetry(out, providerFilter != "" || accountFilter != "")
	return out, nil
}

func runQuotaOverview(accountFilter string, jsonOut bool, outPath string) error {
	configPath, err := getConfigPath()
	if err != nil {
		return err
	}

	// Fast read-only cached mode: never creates config, never hits network.
	if cachedOnly {
		cfg, err := config.LoadConfig(configPath)
		if err != nil {
			return err
		}
		providerFilter, acctFilter := splitQuotaFilter(cfg, accountFilter)
		snap, ok := loadOverviewSnapshot()
		if !ok {
			if jsonOut {
				return printJSON(quotaResponse{Version: "2", Accounts: []accountResult{}})
			}
			return fmt.Errorf("%s", i18n.T("output.quota.no_cache"))
		}
		cached := filterSnapshotAccounts(cfg, snap, providerFilter, acctFilter)
		if jsonOut {
			return printJSON(quotaResponse{Version: "2", Accounts: cached})
		}
		return printQuotaTable(cached, cfg)
	}

	// Background silent refresh mode (used by `statusline --refresh-bg`).
	if quietRefresh {
		cfg, err := config.LoadConfig(configPath)
		if err != nil {
			return err
		}
		configureAuthFromConfig(cfg)
		providerFilter, acctFilter := splitQuotaFilter(cfg, accountFilter)
		_, err = fetchAndRender(cfg, providerFilter, acctFilter, true)
		return err
	}

	firstRun := !configExistedAtStartup
	cfg, err := config.LoadOrCreateConfig(configPath)
	if err != nil {
		return err
	}
	configureAuthFromConfig(cfg)

	// First-run discovery: scan local Coding Agents once, then let the user
	// import all/some/none. JSON, piped stdin and --output runs never block
	// on a prompt.
	if !cfg.FirstScanDone && !jsonOut && outPath == "" && stdinIsTerminal() &&
		(firstRun || cfg.FirstScanPending || len(cfg.AllAccounts()) == 0) {
		if err := runLocalImport(cfg, configPath, bufio.NewReader(os.Stdin), localImportOpts{FirstRun: true}); err != nil {
			return err
		}
	}

	// Accept "provider/account", a bare provider name, or a bare account
	// name as filters.
	providerFilter, accountFilter := splitQuotaFilter(cfg, accountFilter)

	// Perceptual instant paint (SWR) on interactive color terminals: render
	// the cached snapshot immediately (<20ms), then replace each row as its
	// live provider query completes before the final stable sort.
	var previewLines int
	var ageText string
	var previewAccounts map[string]accountResult
	canLiveRedraw := !jsonOut && outPath == "" && !refreshCache && !noColor &&
		os.Getenv("NO_COLOR") == "" && term.IsTerminal(int(os.Stdout.Fd()))
	if canLiveRedraw {
		if snap, ok := loadOverviewSnapshot(); ok && time.Since(snap.FetchedAt) <= overviewSnapshotMaxAge {
			if cached := filterSnapshotAccounts(cfg, snap, providerFilter, accountFilter); len(cached) > 0 {
				previewAccounts = make(map[string]accountResult, len(cached))
				for _, account := range cached {
					previewAccounts[snapshotAccountKey(account.Provider, account.Account)] = account
				}
				ageText = formatRelativeTime(snap.FetchedAt)
				preview := renderQuotaTableString(cached, cfg)
				statusLine := i18n.T("output.quota.cached_refreshing", ageText)
				_, _ = os.Stdout.WriteString(preview)
				_, _ = os.Stdout.WriteString(statusLine)
				previewLines = strings.Count(preview, "\n")
			}
		}
	}

	redrawPreview := func(done, total int) {
		if len(previewAccounts) == 0 || previewLines == 0 {
			return
		}
		rows := make([]accountResult, 0, len(previewAccounts))
		for _, account := range previewAccounts {
			rows = append(rows, account)
		}
		sortAccountResults(cfg, rows)
		preview := renderQuotaTableString(rows, cfg)
		statusLine := i18n.T("output.quota.cached_refreshing_progress", ageText, done, total)
		// The cursor is on the status line. Move to the top of the previous
		// table, clear everything below it, and paint the updated rows now.
		_, _ = fmt.Fprintf(os.Stdout, "\r\033[%dA\033[J%s%s", previewLines, preview, statusLine)
		previewLines = strings.Count(preview, "\n")
	}

	var progressFn func(done, total int)
	if previewLines > 0 {
		// Keep the progress callback for the shared fetch path. The result
		// callback below performs the actual per-account redraw.
		progressFn = func(done, total int) {}
	}

	results, err := fetchAndRenderWithCallbacks(cfg, providerFilter, accountFilter, jsonOut, progressFn, func(done, total int, result accountResult) {
		if len(previewAccounts) == 0 {
			return
		}
		previewAccounts[snapshotAccountKey(result.Provider, result.Account)] = result
		redrawPreview(done, total)
	})
	if err != nil {
		if previewLines > 0 {
			_, _ = os.Stdout.WriteString("\r\033[K\n")
		}
		return err
	}

	if previewLines > 0 {
		// Move back to the top of the cached preview and clear it before
		// painting the fresh table in-place.
		_, _ = fmt.Fprintf(os.Stdout, "\r\033[%dA\033[J", previewLines)
	}

	if jsonOut {
		resp := quotaResponse{Version: "2", Accounts: results}
		return printJSON(resp)
	}
	return printQuotaTable(results, cfg)
}

// splitQuotaFilter resolves a quota filter argument into
// (providerFilter, accountFilter). "provider/account" splits on the first
// slash; a bare name selects the whole provider when it matches one
// (preset or custom), and is treated as an account name otherwise.
func splitQuotaFilter(cfg *config.Config, arg string) (string, string) {
	if idx := strings.Index(arg, "/"); idx >= 0 {
		return arg[:idx], arg[idx+1:]
	}
	if _, _, err := cfg.FindProvider(arg); err == nil {
		return arg, ""
	}
	return "", arg
}

func usageAccount(usage *provider.Usage) string {
	if usage == nil {
		return ""
	}
	return usage.Account
}

func accountDisplay(account, identity string) string {
	if identity != "" {
		account = identity
	}
	return display.MaskAccount(account)
}

func printJSON(data interface{}) error {
	var buf strings.Builder
	encoder := json.NewEncoder(&buf)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(data); err != nil {
		return err
	}
	return writeOutput(buf.String())
}

func renderQuotaTableString(results []accountResult, cfg *config.Config) string {
	style := tui.QuotaStyle{
		WarningThreshold: cfg.ColorThresholds.Warning,
		DangerThreshold:  cfg.ColorThresholds.Danger,
	}
	if style.WarningThreshold == 0 {
		style.WarningThreshold = 50
	}
	if style.DangerThreshold == 0 {
		style.DangerThreshold = 80
	}
	return tui.FormatQuotaOverview(toTuiResults(results), style)
}

func printQuotaTable(results []accountResult, cfg *config.Config) error {
	return writeOutput(renderQuotaTableString(results, cfg))
}

// toTuiResults maps query results to the render model, carrying the
// provider code/display split and the plain account label. When a provider
// has multiple accounts in the table (e.g. Codex, Antigravity, OpenCode Go),
// the currently active account gets a trailing "*" marker.
func toTuiResults(results []accountResult) []tui.AccountResult {
	providerCounts := make(map[string]int, len(results))
	for _, r := range results {
		providerCounts[r.Provider]++
	}
	tuiResults := make([]tui.AccountResult, len(results))
	for i, r := range results {
		var note string
		if r.Usage != nil {
			note = r.Usage.Note
		}
		name := display.SanitizeControl(r.Name)
		acctDisplay := display.SanitizeControl(r.AccountDisplay)
		acctLabel := display.SanitizeControl(display.MaskAccount(r.Account))
		if r.Active && providerCounts[r.Provider] > 1 {
			if acctDisplay != "" {
				acctDisplay += "*"
			} else if acctLabel != "" {
				acctLabel += "*"
			}
			if name != "" {
				name += "*"
			}
		}
		tuiResults[i] = tui.AccountResult{
			Name:            name,
			ProviderCode:    display.SanitizeControl(r.ProviderCode),
			ProviderDisplay: display.SanitizeControl(r.ProviderDisplay),
			ProviderShort:   display.SanitizeControl(r.ProviderShort),
			Mode:            r.Mode,
			AccountDisplay:  acctDisplay,
			AccountLabel:    acctLabel,
			Usage:           r.Usage,
			Error:           display.SanitizeControl(r.Error),
			Note:            display.SanitizeControl(note),
		}
	}
	return tuiResults
}
