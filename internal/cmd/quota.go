package cmd

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/display"
	"github.com/emmmdty/token-usage/internal/i18n"
	"github.com/emmmdty/token-usage/internal/models"
	"github.com/emmmdty/token-usage/internal/provider"
	"github.com/emmmdty/token-usage/internal/tui"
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
	Usage           *models.Usage `json:"quota,omitempty"`
	Error           string        `json:"error,omitempty"`
}

type quotaResponse struct {
	Version  string          `json:"version"`
	Accounts []accountResult `json:"accounts"`
}

// fetchAndRender resolves targets, queries them concurrently, and hands the
// results to the chosen renderer.
func fetchAndRender(cfg *config.Config, providerFilter, accountFilter string, jsonOut bool) ([]accountResult, error) {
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

	if !jsonOut && term.IsTerminal(int(os.Stdout.Fd())) {
		fmt.Fprintf(os.Stderr, i18n.T("output.quota.fetching"), len(targets))
	}

	results := runQueryTargets(cfg, targets)

	out := make([]accountResult, 0, len(results))
	for _, r := range results {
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
		}
		if r.Err != nil {
			ar.Error = r.Err.Error()
		} else {
			ar.Usage = models.FromProviderUsage(r.Usage)
			ar.PlanType = r.Usage.PlanType
		}
		out = append(out, ar)
	}

	sort.Slice(out, func(i, j int) bool {
		mi, mj := providerMode(out[i].Mode), providerMode(out[j].Mode)
		if mi.rank() != mj.rank() {
			return mi.rank() < mj.rank()
		}
		an, bn := strings.ToLower(providerSortKey(cfg, out[i].Provider)), strings.ToLower(providerSortKey(cfg, out[j].Provider))
		if an != bn {
			return an < bn
		}
		if out[i].Provider != out[j].Provider {
			return out[i].Provider < out[j].Provider
		}
		return out[i].Account < out[j].Account
	})
	return out, nil
}

func runQuotaOverview(accountFilter string, jsonOut bool, outPath string) error {
	configPath, err := getConfigPath()
	if err != nil {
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
	if !cfg.FirstScanDone && !jsonOut && outPath == "" && term.IsTerminal(int(os.Stdin.Fd())) &&
		(firstRun || cfg.FirstScanPending || len(cfg.AllAccounts()) == 0) {
		if err := runLocalImport(cfg, configPath, bufio.NewReader(os.Stdin), localImportOpts{FirstRun: true}); err != nil {
			return err
		}
	}

	// Accept "provider/account", a bare provider name, or a bare account
	// name as filters.
	providerFilter, accountFilter := splitQuotaFilter(cfg, accountFilter)

	results, err := fetchAndRender(cfg, providerFilter, accountFilter, jsonOut)
	if err != nil {
		return err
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

func printQuotaTable(results []accountResult, cfg *config.Config) error {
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

	output := tui.FormatQuotaOverview(toTuiResults(results), style)
	return writeOutput(output)
}

// toTuiResults maps query results to the render model, carrying the
// provider code/display split and the plain account label.
func toTuiResults(results []accountResult) []tui.AccountResult {
	tuiResults := make([]tui.AccountResult, len(results))
	for i, r := range results {
		var note string
		if r.Usage != nil {
			note = r.Usage.Note
		}
		tuiResults[i] = tui.AccountResult{
			Name:            display.SanitizeControl(r.Name),
			ProviderCode:    display.SanitizeControl(r.ProviderCode),
			ProviderDisplay: display.SanitizeControl(r.ProviderDisplay),
			ProviderShort:   display.SanitizeControl(r.ProviderShort),
			Mode:            r.Mode,
			AccountDisplay:  display.SanitizeControl(r.AccountDisplay),
			AccountLabel:    display.SanitizeControl(display.MaskAccount(r.Account)),
			Usage:           r.Usage,
			Error:           display.SanitizeControl(r.Error),
			Note:            display.SanitizeControl(note),
		}
	}
	return tuiResults
}
