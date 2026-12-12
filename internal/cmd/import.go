package cmd

import (
	"bufio"
	"fmt"
	"os"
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

	options := make([]string, len(cands))
	selected := make([]bool, len(cands))
	for i, c := range cands {
		options[i] = importLabel(c)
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

func importLabel(c localtools.Candidate) string {
	status := ""
	if !c.Supported {
		status = "  ! " + c.Reason
	} else if c.Active {
		status = "  (active)"
	}
	return fmt.Sprintf("%s → %s / %s [%s]%s",
		c.ToolLabel, c.Target.ProviderID, display.MaskAccount(c.AccountName()), c.Kind, status)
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
			fmt.Println("      " + c.SourcePath)
		}
	}
}

// importCandidate writes one discovered account into the config. Secrets are
// never copied; only the tool/ref pointer is stored. It reports false when
// the login was already covered by an implicit native account.
func importCandidate(cfg *config.Config, c localtools.Candidate) (bool, error) {
	acc := config.Account{
		Source:    config.SourceLocal,
		LocalTool: c.Tool,
		LocalRef:  c.LocalRef,
		LocalHome: c.LocalHome,
		Plan:      c.Target.Plan,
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
		// a token snapshot just because the login was discovered again.
		if c.Target.ProviderID == "claude" || c.Target.ProviderID == "codex" || c.Target.ProviderID == "antigravity" {
			for _, existing := range p.Accounts {
				if existing.Source == config.SourceLocal && existing.LocalTool == "" {
					return false, nil
				}
			}
		}
		name := accountNameFor(p.Accounts, c)
		acc.CreatedAt = timeNow()
		if existing, ok := p.Accounts[name]; ok && !existing.CreatedAt.IsZero() {
			acc.CreatedAt = existing.CreatedAt
		}
		p.Accounts[name] = acc
		p.Enabled = true
		if p.DefaultAccount == "" {
			p.DefaultAccount = name
		}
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
		// Keep the display name language-neutral; template-derived names are
		// resolved at render time so switching language does not freeze the
		// old label into config.yaml.
		displayName := defaultCustomDisplayName(c.Target.QueryType)
		if displayName == "" {
			displayName = providerID
		}
		custom = config.CustomProvider{
			QueryType:   c.Target.QueryType,
			BaseURL:     c.Target.BaseURL,
			DisplayName: displayName,
			Enabled:     true,
			Accounts:    map[string]config.Account{},
		}
	}
	if custom.Accounts == nil {
		custom.Accounts = map[string]config.Account{}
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
			if acc.Source == config.SourceLocal && acc.LocalTool == "" {
				return name
			}
		}
	}
	base := normalizeAccountName(c.AccountName())
	if _, exists := accounts[base]; !exists {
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

func normalizeAccountName(name string) string {
	name = strings.TrimSpace(name)
	name = strings.NewReplacer("/", "-", ":", "-", "\n", " ", "\x00", "").Replace(name)
	if name == "" {
		return "local"
	}
	return name
}
