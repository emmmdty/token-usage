package cmd

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/emmmdty/token-usage/internal/auth"
	"github.com/emmmdty/token-usage/internal/codex"
	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/display"
	"github.com/emmmdty/token-usage/internal/i18n"
	"github.com/emmmdty/token-usage/internal/provider"
	"github.com/emmmdty/token-usage/internal/tui"
	"github.com/spf13/cobra"
)

// countProviders counts enabled providers (preset + custom).
func countProviders(cfg *config.Config) int {
	n := 0
	for _, p := range cfg.Providers {
		if p.Enabled {
			n++
		}
	}
	for _, c := range cfg.Custom {
		if c.Enabled {
			n++
		}
	}
	return n
}

// doctorNetworkProbe is the connectivity check; a variable so tests can
// stub the network.
var doctorNetworkProbe = func() error {
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(provider.EndpointOpenCode + "/usage")
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	return nil
}

// Stubbable arkcli probes for the per-HOME SSO check.
var (
	doctorArkcliAvailable  = provider.ArkcliAvailable
	doctorArkcliHomeStatus = provider.ArkcliHomeLoginState
)

// checkArkcliSso appends one WARN per volcengine account whose arkcli HOME
// lost its volc-sso login (the server eventually rejects the refresh token
// that renews arkcli's short-lived STS credentials, degrading quota queries
// to n/a). Healthy accounts add no line. AK/SK profiles are exempt: the
// sso_expired flag is identity-level and irrelevant when queries are signed
// with a permanent access key.
func checkArkcliSso(cfg *config.Config, checks []doctorCheck) []doctorCheck {
	if !doctorArkcliAvailable() {
		return checks
	}
	volc, ok := cfg.Providers["volcengine"]
	if !ok || !volc.Enabled {
		return checks
	}
	names := make([]string, 0, len(volc.Accounts))
	for name := range volc.Accounts {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		acc := volc.Accounts[name]
		st, err := doctorArkcliHomeStatus(acc.ArkcliHome, acc.Profile)
		if err == nil && st.LoggedIn && (!st.SsoExpired || st.AuthMethod == "aksk") {
			continue
		}
		var detail string
		masked := "volcengine/" + display.MaskAccount(name)
		if err != nil {
			detail = i18n.T("output.doctor.arkcli_sso_error", masked, err)
		} else if acc.ArkcliHome != "" {
			detail = i18n.T("output.doctor.arkcli_sso_expired", masked, acc.ArkcliHome)
		} else {
			detail = i18n.T("output.doctor.arkcli_sso_expired_default", masked)
		}
		checks = append(checks, doctorCheck{name: i18n.T("output.doctor.arkcli_sso"), status: "WARN", detail: detail})
	}
	return checks
}

var doctorCmd = &cobra.Command{
	Use:   "doctor",
	Short: "Diagnose configuration and connectivity issues",
	Long: `Diagnose configuration and connectivity issues.

Checks: config file readability, account/provider counts, credential store
(keyring or encrypted fallback), arkcli/agy availability (full Volcano Engine
and Antigravity quota windows), network reachability, and opencode's auth.json
presence.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		checks := collectDoctorChecks()
		failCount := doctorFailCount(checks)
		if err := writeOutput(renderDoctorReport(checks, tui.CurrentOptions())); err != nil {
			return err
		}
		// Surface failures through the exit code so scripts and CI can act
		// on the verdict (warnings deliberately do not fail).
		if failCount > 0 {
			return fmt.Errorf("%s", i18n.T("error.doctor.checks_failed", failCount))
		}
		return nil
	},
}

// collectDoctorChecks runs every read-only diagnostic check. The CLI doctor
// command and the GUI /doctor endpoint share it so their results stay aligned.
func collectDoctorChecks() []doctorCheck {
	checks := []doctorCheck{}

	configPath, err := getConfigPath()
	if err != nil {
		checks = append(checks, doctorCheck{name: i18n.T("output.doctor.config_path"), status: "FAIL", detail: err.Error()})
	} else {
		cfg, err := config.LoadConfig(configPath)
		if err != nil {
			checks = append(checks, doctorCheck{name: i18n.T("output.doctor.config_file"), status: "FAIL", detail: err.Error()})
		} else {
			configureAuthFromConfig(cfg)
			checks = append(checks, doctorCheck{name: i18n.T("output.doctor.config_file"), status: "OK", detail: configPath})
			accounts := cfg.AllAccounts()
			checks = append(checks, doctorCheck{
				name:   i18n.T("output.doctor.accounts"),
				status: "OK",
				detail: i18n.T("output.doctor.accounts_detail", len(accounts), countProviders(cfg)),
			})
			// arkcli availability only matters when a Volcano account
			// is configured; don't warn users who never enabled it.
			if volc, ok := cfg.Providers["volcengine"]; ok && volc.Enabled && len(volc.Accounts) > 0 {
				if doctorArkcliAvailable() {
					checks = append(checks, doctorCheck{name: i18n.T("output.doctor.arkcli"), status: "OK", detail: i18n.T("output.doctor.arkcli_ok")})
				} else {
					checks = append(checks, doctorCheck{
						name:   i18n.T("output.doctor.arkcli"),
						status: "WARN",
						detail: i18n.T("output.doctor.arkcli_warn"),
					})
				}
			}
			checks = checkArkcliSso(cfg, checks)
			// Antigravity needs its official CLI on PATH; only warn
			// when an account actually depends on it.
			if ag, ok := cfg.Providers["antigravity"]; ok && ag.Enabled && len(ag.Accounts) > 0 {
				if antigravityAvailable() {
					checks = append(checks, doctorCheck{name: i18n.T("output.doctor.agy"), status: "OK", detail: i18n.T("output.doctor.agy_ok")})
				} else {
					checks = append(checks, doctorCheck{name: i18n.T("output.doctor.agy"), status: "WARN", detail: i18n.T("output.doctor.agy_warn")})
				}
			}
			checks = checkCodexStatus(cfg, checks)
			checks = checkInsecureProviderURLs(cfg, checks)
		}
	}

	if auth.IsKeyringAvailable() {
		checks = append(checks, doctorCheck{name: i18n.T("output.doctor.keyring"), status: "OK", detail: i18n.T("output.doctor.keyring_ok")})
	} else {
		checks = append(checks, doctorCheck{name: i18n.T("output.doctor.keyring"), status: "WARN", detail: i18n.T("output.doctor.keyring_warn")})
	}

	if doctorNetworkProbe() != nil {
		checks = append(checks, doctorCheck{name: i18n.T("output.doctor.network"), status: "FAIL", detail: i18n.T("output.doctor.network_fail")})
	} else {
		checks = append(checks, doctorCheck{name: i18n.T("output.doctor.network"), status: "OK", detail: i18n.T("output.doctor.network_ok")})
	}

	// OpenCode 2 keeps credentials in opencode.db; the scanner also
	// falls back to legacy auth.json.
	_, opencodeOK := detectOpenCodeCandidate()
	if !opencodeOK {
		_, authErr := opencodeAuthKey("opencode-go")
		opencodeOK = authErr == nil
	}
	if opencodeOK {
		checks = append(checks, doctorCheck{name: i18n.T("output.doctor.opencode_auth"), status: "OK", detail: i18n.T("output.doctor.opencode_auth_ok")})
	} else {
		checks = append(checks, doctorCheck{name: i18n.T("output.doctor.opencode_auth"), status: "WARN", detail: i18n.T("output.doctor.opencode_auth_warn")})
	}

	return checks
}

func doctorFailCount(checks []doctorCheck) int {
	failCount := 0
	for _, c := range checks {
		if c.status == "FAIL" {
			failCount++
		}
	}
	return failCount
}

// renderDoctorReport renders checks with the shared TUI theme and display-width
// aware columns so CJK names align and long details never overflow.
func renderDoctorReport(checks []doctorCheck, opts tui.Options) string {
	theme := tui.ThemeFor(opts)
	width := opts.Width
	if width <= 0 {
		width = 80
	}

	nameW := tui.DisplayWidth(i18n.T("output.doctor.config_file"))
	for _, c := range checks {
		if w := tui.DisplayWidth(c.name); w > nameW {
			nameW = w
		}
	}
	if maxName := width / 3; maxName >= 12 && nameW > maxName {
		nameW = maxName
	}
	if nameW < 1 {
		nameW = 1
	}

	iconW := 1
	for _, glyph := range []string{theme.Glyphs.StatusOK, theme.Glyphs.StatusWarn, theme.Glyphs.StatusFail} {
		if w := tui.DisplayWidth(glyph); w > iconW {
			iconW = w
		}
	}

	var out strings.Builder
	for _, c := range checks {
		glyph := theme.Glyphs.StatusOK
		iconStyle := theme.Success
		switch c.status {
		case "WARN":
			glyph = theme.Glyphs.StatusWarn
			iconStyle = theme.Warning
		case "FAIL":
			glyph = theme.Glyphs.StatusFail
			iconStyle = theme.Danger
		}
		icon := iconStyle.Render(tui.PadRight(glyph, iconW))
		name := theme.Bold.Render(tui.PadRight(tui.Truncate(c.name, nameW, theme.Glyphs.Ellipsis), nameW))
		prefixWidth := 2 + iconW + 1 + nameW + 1
		detail := tui.Truncate(display.SanitizeControl(c.detail), max(width-prefixWidth, 1), theme.Glyphs.Ellipsis)
		fmt.Fprintf(&out, "  %s %s %s\n", icon, name, detail)
	}

	failed := false
	for _, c := range checks {
		if c.status == "FAIL" {
			failed = true
			break
		}
	}
	verdict := i18n.T("output.doctor.all_passed")
	verdictStyle := theme.Success
	if failed {
		verdict = i18n.T("output.doctor.some_failed")
		verdictStyle = theme.Danger
	}
	out.WriteString("\n  " + verdictStyle.Render(tui.Truncate(verdict, max(width-2, 1), theme.Glyphs.Ellipsis)) + "\n")
	return out.String()
}

type doctorCheck struct {
	name   string
	status string
	detail string
}

// checkCodexStatus adds read-only Codex checks only when the user has an
// active Codex auth file or managed snapshots; fresh installs stay quiet.
func checkCodexStatus(cfg *config.Config, checks []doctorCheck) []doctorCheck {
	cx, ok := cfg.Providers["codex"]
	if !ok || !cx.Enabled {
		return checks
	}
	mgr, err := codex.NewManager(cfg)
	if err != nil {
		return append(checks, doctorCheck{name: i18n.T("output.doctor.codex_auth"), status: "WARN", detail: err.Error()})
	}
	_, doc, readErr := codex.ReadAuthFile(mgr.ActivePath)
	managed, notes, storeErr := mgr.Store.ListAccounts()
	hasActive := readErr == nil || !os.IsNotExist(readErr)
	_, metaStatErr := os.Stat(filepath.Join(mgr.Store.Root, "accounts.json"))
	hasStore := storeErr != nil || len(managed) > 0 || len(notes) > 0 || metaStatErr == nil
	if !hasActive && !hasStore {
		// Fresh install with no Codex data stays quiet.
		return checks
	}
	if readErr == nil {
		status := "OK"
		detail := i18n.T("output.doctor.codex_auth_ok", codex.MaskedIdentity(doc), mgr.ActivePath)
		if doc.ExpiredAt(time.Now(), 60*time.Second) {
			status = "WARN"
			detail = i18n.T("output.doctor.codex_auth_expired", codex.MaskedIdentity(doc), mgr.ActivePath)
		}
		checks = append(checks, doctorCheck{name: i18n.T("output.doctor.codex_auth"), status: status, detail: detail})
	} else if !os.IsNotExist(readErr) {
		checks = append(checks, doctorCheck{
			name:   i18n.T("output.doctor.codex_auth"),
			status: "WARN",
			detail: i18n.T("output.doctor.codex_auth_warn", mgr.ActivePath, readErr),
		})
	}
	if storeErr != nil {
		checks = append(checks, doctorCheck{
			name:   i18n.T("output.doctor.codex_store"),
			status: "WARN",
			detail: i18n.T("output.doctor.codex_store_error", storeErr),
		})
	} else if len(managed) > 0 || len(notes) > 0 {
		status := "OK"
		if len(notes) > 0 {
			status = "WARN"
		}
		checks = append(checks, doctorCheck{
			name:   i18n.T("output.doctor.codex_store"),
			status: status,
			detail: i18n.T("output.doctor.codex_store_detail", len(managed), mgr.Store.Root),
		})
	}
	if mgr.CodexBin == "" && (readErr == nil || len(managed) > 0) {
		checks = append(checks, doctorCheck{
			name:   i18n.T("output.doctor.codex_cli"),
			status: "WARN",
			detail: i18n.T("output.doctor.codex_cli_warn"),
		})
	}
	return checks
}

// checkInsecureProviderURLs emits a non-blocking WARN when any enabled
// provider is configured with a non-loopback plaintext http:// URL so users
// are alerted that API keys/tokens travel unencrypted.
func checkInsecureProviderURLs(cfg *config.Config, checks []doctorCheck) []doctorCheck {
	var insecure []string
	check := func(id, raw string) {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			return
		}
		u, err := url.Parse(raw)
		if err != nil || !strings.EqualFold(u.Scheme, "http") || u.Host == "" {
			return
		}
		if isLoopbackHost(u.Hostname()) {
			return
		}
		insecure = append(insecure, fmt.Sprintf("%s (%s)", id, u.Host))
	}
	for id, p := range cfg.Providers {
		if p.Enabled {
			check(id, p.Endpoint)
		}
	}
	for id, c := range cfg.Custom {
		if c.Enabled {
			check(id, c.BaseURL)
		}
	}
	if len(insecure) == 0 {
		return checks
	}
	sort.Strings(insecure)
	return append(checks, doctorCheck{
		name:   i18n.T("output.doctor.insecure_http"),
		status: "WARN",
		detail: i18n.T("output.doctor.insecure_http_warn", strings.Join(insecure, ", ")),
	})
}

func init() {
	rootCmd.AddCommand(doctorCmd)
}
