package cmd

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"

	"github.com/emmmdty/token-usage/internal/auth"
	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/display"
	"github.com/emmmdty/token-usage/internal/i18n"
	"github.com/emmmdty/token-usage/internal/localtools"
	"github.com/emmmdty/token-usage/internal/provider"
)

type localImportOpts struct {
	FirstRun       bool
	DryRun         bool
	JSON           bool
	IncludeWindows bool
}

type importCandidateView struct {
	Tool       string `json:"tool"`
	Provider   string `json:"provider"`
	Account    string `json:"account"`
	Source     string `json:"source"`
	Kind       string `json:"kind"`
	Active     bool   `json:"active"`
	Supported  bool   `json:"supported"`
	Reason     string `json:"reason,omitempty"`
	LocalRef   string `json:"local_ref,omitempty"`
	LocalHome  string `json:"local_home,omitempty"`
	SourcePath string `json:"source_path,omitempty"`
}

// runLocalImport is shared by `tu import` and the first-run flow.
func runLocalImport(cfg *config.Config, cfgPath string, reader *bufio.Reader, opts localImportOpts) error {
	includeWindows := opts.IncludeWindows
	if !opts.IncludeWindows && cfg.ScanWindows != nil {
		includeWindows = *cfg.ScanWindows
	} else if !opts.IncludeWindows && localtools.IsWSL() && !opts.JSON && !opts.DryRun {
		yes, err := promptYesNo(reader, "  "+i18n.T("prompt.scan_windows"), false)
		if err != nil {
			return err
		}
		cfg.ScanWindows = &yes
		includeWindows = yes
	}

	cands, diag := localtools.Scan(localtools.ScanOptions{IncludeWindows: includeWindows})
	if len(diag) > 0 && !opts.JSON {
		for _, note := range diag {
			fmt.Fprintln(os.Stderr, "  · "+note)
		}
	}

	if opts.JSON {
		views := make([]importCandidateView, 0, len(cands))
		for _, c := range cands {
			views = append(views, importView(c))
		}
		return printJSON(views)
	}
	if opts.DryRun {
		printImportTable(cands)
		return nil
	}
	if len(cands) == 0 {
		cfg.FirstScanDone = true
		cfg.FirstScanPending = false
		if err := config.SaveConfig(cfg, cfgPath); err != nil {
			return err
		}
		fmt.Println("  " + i18n.T("output.import.none"))
		return nil
	}

	if !stdinIsTerminal() {
		return errors.New(i18n.T("error.import.non_interactive"))
	}
	options := make([]string, len(cands))
	selected := make([]bool, len(cands))
	for i, c := range cands {
		options[i] = importOptionLabel(c)
		selected[i] = c.Supported
	}
	title := i18n.T("output.import.title")
	if opts.FirstRun {
		title = i18n.T("output.import.first_title")
	}
	selected, err := promptMultiSelect(reader, title, options, selected)
	if err != nil {
		return err
	}

	// Validate selected accounts in parallel before writing anything, so a
	// dead key or expired OAuth login never becomes a permanent noisy row.
	validating := 0
	for i := range cands {
		if selected[i] && cands[i].Supported {
			validating++
		}
	}
	if validating > 0 {
		fmt.Println()
		fmt.Println("  " + i18n.T("output.import.validating", validating))
	}
	validation := make([]error, len(cands))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 6)
	for i, c := range cands {
		if !selected[i] || !c.Supported {
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, c localtools.Candidate) {
			defer wg.Done()
			defer func() { <-sem }()
			validation[i] = validateCandidate(c)
		}(i, c)
	}
	wg.Wait()

	added, skipped := 0, 0
	for i, c := range cands {
		if !selected[i] {
			continue
		}
		if !c.Supported {
			skipped++
			fmt.Printf("  %s\n", i18n.T("output.import.skipped", importLabel(c), c.Reason))
			continue
		}
		if err := validation[i]; err != nil {
			skipped++
			fmt.Printf("  %s\n", i18n.T("output.import.validation_failed", importLabel(c), err))
			continue
		}
		wrote, err := importCandidate(cfg, c)
		if err != nil {
			skipped++
			fmt.Fprintf(os.Stderr, "  %s\n", i18n.T("output.import.failed", importLabel(c), err))
			continue
		}
		if wrote {
			added++
		}
	}

	cfg.FirstScanDone = true
	cfg.FirstScanPending = false
	if err := config.SaveConfig(cfg, cfgPath); err != nil {
		return err
	}
	fmt.Printf("%s", i18n.T("output.import.done", added))
	if skipped > 0 {
		fmt.Printf("%s", i18n.T("output.import.done_skipped", skipped))
	}
	fmt.Println()
	if added > 0 {
		fmt.Println("  " + i18n.T("output.provider.add.run_quota"))
	}
	return nil
}

func importView(c localtools.Candidate) importCandidateView {
	return importCandidateView{
		Tool:       c.Tool,
		Provider:   c.Target.ProviderID,
		Account:    c.AccountName(),
		Source:     c.ToolLabel,
		Kind:       string(c.Kind),
		Active:     c.Active,
		Supported:  c.Supported,
		Reason:     c.Reason,
		LocalRef:   c.LocalRef,
		LocalHome:  c.LocalHome,
		SourcePath: c.SourcePath,
	}
}

func importKindLabel(kind string) string {
	switch kind {
	case string(localtools.KindAPIKey):
		return i18n.T("output.import.kind.api_key")
	case string(localtools.KindOAuth):
		return i18n.T("output.import.kind.oauth")
	case string(localtools.KindPlatform):
		return i18n.T("output.import.kind.platform_token")
	default:
		return kind
	}
}

func importLabel(c localtools.Candidate) string {
	status := ""
	if !c.Supported {
		status = "  ! " + c.Reason
	} else if c.Active {
		status = "  (" + i18n.T("output.import.active") + ")"
	}
	return display.SanitizeControl(fmt.Sprintf("%s → %s / %s [%s]%s",
		c.ToolLabel, c.Target.ProviderID, display.MaskAccount(c.AccountName()), importKindLabel(string(c.Kind)), status))
}

// importOptionLabel adds a distinguishing detail for duplicate-looking
// candidates (several credentials for the same provider/source).
func importOptionLabel(c localtools.Candidate) string {
	label := importLabel(c)
	if c.Kind == localtools.KindAPIKey {
		if keyID := auth.ExtractKeyID(c.Secret); keyID != "" {
			label += "  sk-..." + display.SanitizeControl(keyID)
		}
	} else if c.LocalRef != "" {
		label += "  [" + display.SanitizeControl(c.LocalRef) + "]"
	}
	return label
}

func printImportTable(cands []localtools.Candidate) {
	if len(cands) == 0 {
		fmt.Println("  " + i18n.T("output.import.none"))
		return
	}
	sort.SliceStable(cands, func(i, j int) bool {
		return strings.ToLower(importLabel(cands[i])) < strings.ToLower(importLabel(cands[j]))
	})
	for _, c := range cands {
		fmt.Println("  " + importLabel(c))
		if c.SourcePath != "" {
			fmt.Println("      " + display.SanitizeControl(c.SourcePath))
		}
	}
}

func sameImportHome(a, b string) bool {
	ca := filepath.Clean(a)
	cb := filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(ca, cb)
	}
	return ca == cb
}

func effectiveImportHome(home string) string {
	if home != "" {
		return home
	}
	if h, err := os.UserHomeDir(); err == nil {
		return h
	}
	return ""
}

func implicitNativeAccountCovers(acc config.Account, c localtools.Candidate) bool {
	if acc.Source != config.SourceLocal || acc.LocalTool != "" {
		return false
	}
	return sameImportHome(effectiveImportHome(acc.LocalHome), effectiveImportHome(c.LocalHome))
}

// importCandidate writes one discovered account into the config. Secrets are
// never copied; only the tool/ref pointer is stored. It reports false when
// the login was already covered by an implicit native account.
func importCandidate(cfg *config.Config, c localtools.Candidate) (bool, error) {
	acc := config.Account{
		Source:       config.SourceLocal,
		LocalTool:    c.Tool,
		LocalRef:     c.LocalRef,
		LocalHome:    c.LocalHome,
		Plan:         c.Target.Plan,
		LastVerified: timeNow(),
	}
	if c.Kind == localtools.KindAPIKey {
		acc.KeyID = auth.ExtractKeyID(c.Secret)
	}

	if c.Target.Preset {
		p, ok := cfg.Providers[c.Target.ProviderID]
		if !ok {
			p = config.PresetProvider{Accounts: map[string]config.Account{}}
		}
		if p.Accounts == nil {
			p.Accounts = map[string]config.Account{}
		}
		// Native Claude/Codex/Antigravity accounts already read their own
		// configs (including a custom creds_path); do not replace that with
		// a token snapshot just because the login was discovered again. This
		// only applies to the same HOME: a Windows/WSL profile login must
		// become a separate account with its own LocalHome.
		if c.Target.ProviderID == "claude" || c.Target.ProviderID == "codex" || c.Target.ProviderID == "antigravity" {
			for name, existing := range p.Accounts {
				if implicitNativeAccountCovers(existing, c) {
					existing.LastVerified = timeNow()
					p.Accounts[name] = existing
					cfg.Providers[c.Target.ProviderID] = p
					return false, nil
				}
			}
		}
		if name, existing, ok := findExistingSecretAccount(p.Accounts, c.Target.ProviderID, c); ok {
			existing.LastVerified = timeNow()
			if existing.Source == config.SourceLocal && existing.LocalTool == c.Tool &&
				sameImportHome(existing.LocalHome, c.LocalHome) &&
				c.LocalRef != "" && existing.LocalRef != c.LocalRef {
				existing.LocalRef = c.LocalRef
				if c.Kind == localtools.KindAPIKey {
					existing.KeyID = auth.ExtractKeyID(c.Secret)
				}
			}
			p.Accounts[name] = existing
			p.Enabled = true
			cfg.Providers[c.Target.ProviderID] = p
			return false, nil
		}
		name := accountNameFor(p.Accounts, c)
		acc.CreatedAt = timeNow()
		if existing, ok := p.Accounts[name]; ok && !existing.CreatedAt.IsZero() {
			acc.CreatedAt = existing.CreatedAt
		}
		p.Accounts[name] = acc
		p.Enabled = true
		// Native-login presets have no config-level default marker: their
		// active account is owned by the source tool (OpenCode DB, Codex,
		// agy CLI). Only custom providers keep an auto-selected default.
		cfg.Providers[c.Target.ProviderID] = p
		return true, nil
	}

	providerID := c.Target.ProviderID
	custom, ok := cfg.Custom[providerID]
	if !ok {
		// Reuse an equivalent provider created from a template.
		if existing, found := findEquivalentProvider(cfg, providerTemplate{
			QueryType: c.Target.QueryType,
			BaseURL:   c.Target.BaseURL,
		}); found {
			providerID = existing
			custom = cfg.Custom[providerID]
			ok = true
		}
	}
	if !ok {
		if _, exists := cfg.Providers[providerID]; exists {
			return false, fmt.Errorf("%s", i18n.T("error.provider.name_conflicts", providerID))
		}
		// Leave DisplayName empty: template-derived names (including region
		// suffixes) and default vendor labels are resolved at render time.
		custom = config.CustomProvider{
			QueryType: c.Target.QueryType,
			BaseURL:   c.Target.BaseURL,
			Enabled:   true,
			Accounts:  map[string]config.Account{},
		}
	}
	if custom.Accounts == nil {
		custom.Accounts = map[string]config.Account{}
	}
	if name, existing, ok := findExistingSecretAccount(custom.Accounts, providerID, c); ok {
		existing.LastVerified = timeNow()
		if existing.Source == config.SourceLocal && existing.LocalTool == c.Tool &&
			sameImportHome(existing.LocalHome, c.LocalHome) &&
			c.LocalRef != "" && existing.LocalRef != c.LocalRef {
			existing.LocalRef = c.LocalRef
			if c.Kind == localtools.KindAPIKey {
				existing.KeyID = auth.ExtractKeyID(c.Secret)
			}
		}
		custom.Accounts[name] = existing
		custom.Enabled = true
		cfg.Custom[providerID] = custom
		return false, nil
	}
	name := accountNameFor(custom.Accounts, c)
	acc.CreatedAt = timeNow()
	if existing, ok := custom.Accounts[name]; ok && !existing.CreatedAt.IsZero() {
		acc.CreatedAt = existing.CreatedAt
	}
	custom.Accounts[name] = acc
	custom.Enabled = true
	if custom.DefaultAccount == "" {
		custom.DefaultAccount = name
	}
	cfg.Custom[providerID] = custom
	return true, nil
}

func accountSharesCandidateKey(providerID, name string, acc config.Account, c localtools.Candidate) bool {
	if c.Secret == "" {
		return false
	}
	candKeyID := auth.ExtractKeyID(c.Secret)
	if candKeyID == "" {
		return false
	}
	// Local pointers already carry the persisted key suffix and are
	// reconciled by ref or label; do not re-read another tool's home from
	// the import path just to compare keys.
	if acc.Source == config.SourceLocal {
		return acc.KeyID != "" && acc.KeyID == candKeyID
	}
	if acc.Source != "" && acc.Source != config.SourceManual {
		return false
	}
	if acc.KeyID != "" && acc.KeyID != candKeyID {
		return false
	}
	if secret, err := resolveStoredKey(providerID, name); err == nil && secret != "" {
		return secret == c.Secret
	}
	// Credential store may be temporarily unreadable (locked master
	// password); the persisted key suffix is the matching identifier.
	return acc.KeyID != "" && acc.KeyID == candKeyID
}

// findExistingSecretAccount returns an account in the same provider that
// already owns the candidate's key. Manual accounts win ties so an import
// never replaces the account the user added first.
func findExistingSecretAccount(accounts map[string]config.Account, providerID string, c localtools.Candidate) (string, config.Account, bool) {
	if c.Secret == "" || len(accounts) == 0 {
		return "", config.Account{}, false
	}
	names := make([]string, 0, len(accounts))
	for name := range accounts {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		acc := accounts[name]
		if acc.Source != config.SourceLocal && accountSharesCandidateKey(providerID, name, acc, c) {
			return name, acc, true
		}
	}
	for _, name := range names {
		acc := accounts[name]
		if acc.Source == config.SourceLocal && accountSharesCandidateKey(providerID, name, acc, c) {
			return name, acc, true
		}
	}
	return "", config.Account{}, false
}

func accountNameFor(accounts map[string]config.Account, c localtools.Candidate) string {
	// Re-importing the same source refreshes the existing account.
	for name, acc := range accounts {
		if acc.LocalTool == c.Tool && acc.LocalRef == c.LocalRef && acc.LocalHome == c.LocalHome {
			return name
		}
	}
	// The preset OpenCode account already reads auth.json. Importing the
	// same auth entry must refresh that implicit account instead of adding
	// a duplicate row next to it.
	if c.Target.Preset && c.Target.ProviderID == "opencode" && strings.HasPrefix(c.LocalRef, "auth:") {
		id := strings.TrimPrefix(c.LocalRef, "auth:")
		for name, acc := range accounts {
			if acc.Source == config.SourceLocal && acc.LocalTool == "" &&
				(acc.OpencodeAuth == id || (acc.OpencodeAuth == "" && id == "opencode-go")) {
				return name
			}
		}
	}
	if c.Target.Preset && (c.Target.ProviderID == "claude" || c.Target.ProviderID == "codex" || c.Target.ProviderID == "antigravity") {
		for name, acc := range accounts {
			if implicitNativeAccountCovers(acc, c) {
				return name
			}
		}
	}
	base := normalizeAccountName(c.AccountName())
	if existing, exists := accounts[base]; exists {
		// OpenCode (and similar tools) replace a credential id when the
		// user re-logs in or rotates a key while keeping the readable label.
		// Update the existing local-account pointer in place instead of
		// creating a "name-2" duplicate and leaving the stale ref behind.
		if existing.Source == config.SourceLocal && c.AccountHint != "" &&
			existing.LocalTool == c.Tool && sameImportHome(existing.LocalHome, c.LocalHome) &&
			existing.LocalRef != "" && existing.LocalRef != c.LocalRef {
			return base
		}
	} else {
		return base
	}
	for i := 2; ; i++ {
		name := fmt.Sprintf("%s-%d", base, i)
		if _, exists := accounts[name]; !exists {
			return name
		}
	}
}

// validateCandidate performs one live quota read using the same provider
// implementation the account will use later. Unknown compatible endpoints
// are accepted without validation because there is no generic quota URL.
func validateCandidate(c localtools.Candidate) error {
	t := c.Target
	if t.Preset {
		switch t.ProviderID {
		case "opencode":
			_, err := provider.NewOpenCodeProviderWithEndpoint(c.Secret, t.BaseURL).GetUsage()
			return err
		case "claude":
			if c.Kind == localtools.KindOAuth {
				_, err := provider.NewClaudeProviderWithToken(c.Secret, t.BaseURL).GetUsage()
				return err
			}
			return nil
		case "codex":
			if c.Kind == localtools.KindOAuth {
				_, err := provider.NewCodexProviderWithToken(c.Secret, t.BaseURL).GetUsage()
				return err
			}
			return nil
		case "antigravity":
			_, err := provider.NewAntigravityProvider().GetUsage()
			return err
		default:
			return nil
		}
	}
	switch t.QueryType {
	case "openai-compatible":
		return nil
	case "minimax":
		if c.Kind == localtools.KindOAuth {
			_, err := provider.NewMiniMaxOAuthProvider(c.Secret, t.BaseURL).GetUsage()
			return err
		}
	case "kimi":
		if c.Kind == localtools.KindOAuth {
			_, err := provider.NewKimiOAuthProvider(c.Secret, t.BaseURL).GetUsage()
			return err
		}
	case "deepseek-dsh":
		_, err := provider.NewDSHDeepSeekProvider(c.Secret).GetUsage()
		return err
	}
	q, ok := provider.LookupKeyQuery(t.QueryType)
	if !ok {
		return nil
	}
	_, err := q(c.Secret, t.BaseURL)
	return err
}

func nativeLoginPreset(providerID string) bool {
	switch providerID {
	case "opencode", "claude", "codex", "antigravity":
		return true
	}
	return false
}

func normalizeAccountName(name string) string {
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, strings.TrimSpace(name))
	name = strings.NewReplacer("/", "-", ":", "-").Replace(name)
	if name == "" {
		return "local"
	}
	return name
}
