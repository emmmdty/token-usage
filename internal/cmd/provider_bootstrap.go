package cmd

import (
	"bufio"
	"fmt"
	"os"

	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/i18n"
	"github.com/emmmdty/token-usage/internal/localtools"
	"github.com/emmmdty/token-usage/internal/provider"
)

// bootstrapProviderAccounts is the `tu provider` follow-up: scan only the
// selected provider's local sources, offer the discovered accounts, and
// optionally add a manually entered key as well.
func bootstrapProviderAccounts(cfg *config.Config, cfgPath string, reader *bufio.Reader, providerID string) error {
	if !stdinIsTerminal() {
		// Non-interactive callers only create/enable the provider definition;
		// accounts are added explicitly with `import`/`add` or flags.
		return nil
	}
	switch providerID {
	case "volcengine":
		return bootstrapVolcengine(cfg, cfgPath, reader)
	case "bailian":
		return bootstrapBailian(cfg, cfgPath, reader)
	case "antigravity":
		if !antigravityAvailable() {
			fmt.Println("  " + i18n.T("provider.antigravity.cli_required"))
			return nil
		}
	}

	if cfg.ScanWindows == nil && localtools.IsWSL() {
		yes, err := promptYesNo(reader, "  "+i18n.T("prompt.scan_windows"), false)
		if err != nil {
			return err
		}
		cfg.ScanWindows = &yes
		if err := config.SaveConfig(cfg, cfgPath); err != nil {
			return err
		}
	}
	includeWindows := cfg.ScanWindows != nil && *cfg.ScanWindows
	tools := toolsForProvider(cfg, providerID)
	var cands []localtools.Candidate
	if tools != nil {
		cands, _ = localtools.ScanTools(tools, localtools.ScanOptions{IncludeWindows: includeWindows})
	}
	var matching []localtools.Candidate
	for _, c := range cands {
		if !c.Supported {
			continue
		}
		if c.Target.Preset && c.Target.ProviderID == providerID {
			matching = append(matching, c)
			continue
		}
		if !c.Target.Preset {
			if c.Target.ProviderID == providerID {
				matching = append(matching, c)
			} else if existing, ok := findEquivalentProvider(cfg, providerTemplate{
				QueryType: c.Target.QueryType,
				BaseURL:   c.Target.BaseURL,
			}); ok && existing == providerID {
				matching = append(matching, c)
			}
		}
	}
	if len(matching) > 0 {
		options := make([]string, len(matching))
		selected := make([]bool, len(matching))
		for i, c := range matching {
			options[i] = importOptionLabel(c)
			selected[i] = true
		}
		selected, err := promptMultiSelect(reader, i18n.T("output.provider.add.detected_local", providerDisplayName(cfg, providerID)), options, selected)
		if err != nil {
			return err
		}
		for i, c := range matching {
			if !selected[i] {
				continue
			}
			if err := validateCandidate(c); err != nil {
				fmt.Fprintf(os.Stderr, "  %s\n", i18n.T("output.import.validation_failed", importLabel(c), err))
				continue
			}
			if _, err := importCandidate(cfg, c); err != nil {
				fmt.Fprintf(os.Stderr, "  %s\n", i18n.T("output.import.failed", importLabel(c), err))
			}
		}
		if err := config.SaveConfig(cfg, cfgPath); err != nil {
			return err
		}
	}

	if providerID == "antigravity" {
		return nil
	}
	// Also allow a manual key. `tu add` is the fast path for this; here we
	// ask once because the user explicitly chose "provider".
	yes, err := promptYesNo(reader, "  "+i18n.T("prompt.provider_manual_key"), false)
	if err != nil {
		return err
	}
	if !yes {
		return nil
	}
	if _, ok := cfg.Custom[providerID]; ok {
		return addCustomAccount(cfg, cfgPath, reader, providerID, "", "")
	}
	return addPresetProvider(cfg, cfgPath, reader, providerID, addOpts{})
}

// toolsForProvider narrows a provider bootstrap to the local agents that can
// plausibly hold its credentials.
func toolsForProvider(cfg *config.Config, providerID string) []string {
	switch providerID {
	case "opencode":
		return []string{"opencode"}
	case "antigravity":
		return []string{"antigravity"}
	case "claude", "codex":
		return []string{providerID}
	}
	queryType := ""
	if c, ok := cfg.Custom[providerID]; ok {
		queryType = c.QueryType
	}
	switch queryType {
	case "deepseek-dsh":
		return []string{"dsh"}
	case "deepseek":
		return []string{"opencode", "dsh"}
	case "minimax", "minimax-balance":
		return []string{"mcode", "opencode", "dsh"}
	case "kimi":
		return []string{"kimi-code", "opencode", "dsh"}
	case "zai-glm":
		return []string{"zcode", "opencode", "dsh"}
	case "moonshot":
		return []string{"opencode", "dsh"}
	case "openrouter", "siliconflow", "openai-compatible":
		return []string{"opencode", "zcode", "dsh"}
	}
	return []string{"opencode", "dsh", "mcode", "zcode", "kimi-code"}
}

func bootstrapVolcengine(cfg *config.Config, cfgPath string, reader *bufio.Reader) error {
	if !arkcliAvailable() {
		fmt.Println("  " + i18n.T("provider.volcengine.arkcli_required"))
		return nil
	}
	yes, err := promptYesNo(reader, "  "+i18n.T("prompt.provider_add_local_cli", "arkcli"), true)
	if err != nil || !yes {
		return err
	}
	plan := provider.PlanCoding
	idx, err := promptSelect(reader, i18n.T("output.provider.add.subscription_type"), []string{
		i18n.T("output.provider.add.plan_coding"),
		i18n.T("output.provider.add.plan_agent"),
	})
	if err != nil {
		return err
	}
	if idx == 1 {
		plan = provider.PlanAgent
	}
	fmt.Println("  " + i18n.T("output.provider.add.validating_query"))
	if _, err := provider.NewVolcengineProvider("", plan, "", "").GetUsage(); err != nil {
		fmt.Fprintf(os.Stderr, "  %v\n", err)
		return nil
	}
	p := cfg.Providers["volcengine"]
	if p.Accounts == nil {
		p.Accounts = map[string]config.Account{}
	}
	// Reuse the existing arkcli account for this plan instead of creating
	// local-2, local-3, ... on every re-run.
	for name, acc := range p.Accounts {
		accountPlan := acc.Plan
		if accountPlan == "" {
			accountPlan = provider.PlanCoding
		}
		if acc.Source != config.SourceArkcli || accountPlan != plan {
			continue
		}
		acc.LastVerified = timeNow()
		p.Accounts[name] = acc
		p.Enabled = true
		if p.DefaultAccount == "" {
			p.DefaultAccount = name
		}
		cfg.Providers["volcengine"] = p
		if err := config.SaveConfig(cfg, cfgPath); err != nil {
			return err
		}
		fmt.Printf("%s", i18n.T("output.provider.add.preset_exists", presetDisplayName("volcengine", plan), name))
		return nil
	}
	name := accountNameFor(p.Accounts, localtools.Candidate{Tool: "volcengine", ToolLabel: "Volcengine", Target: localtools.Target{Preset: true, ProviderID: "volcengine"}})
	p.Accounts[name] = config.Account{
		Source:       config.SourceArkcli,
		Plan:         plan,
		CreatedAt:    timeNow(),
		LastVerified: timeNow(),
	}
	p.Enabled = true
	if p.DefaultAccount == "" {
		p.DefaultAccount = name
	}
	cfg.Providers["volcengine"] = p
	if err := config.SaveConfig(cfg, cfgPath); err != nil {
		return err
	}
	fmt.Printf("%s", i18n.T("output.provider.add.preset_added", presetDisplayName("volcengine", plan), name, sourceLabel(config.SourceArkcli)))
	return nil
}

func bootstrapBailian(cfg *config.Config, cfgPath string, reader *bufio.Reader) error {
	if !bailianAvailable() {
		fmt.Println("  " + i18n.T("provider.bailian.cli_required"))
		return nil
	}
	yes, err := promptYesNo(reader, "  "+i18n.T("prompt.provider_add_local_cli", "bl"), true)
	if err != nil || !yes {
		return err
	}
	fmt.Println("  " + i18n.T("output.provider.add.validating_query"))
	if _, err := provider.NewBailianProvider().GetUsage(); err != nil {
		fmt.Fprintf(os.Stderr, "  %v\n", err)
		return nil
	}
	p := cfg.Providers["bailian"]
	if p.Accounts == nil {
		p.Accounts = map[string]config.Account{}
	}
	// Reuse the existing CLI account instead of creating local-2, local-3,
	// ... on every re-run. Older drafts stored this account as source=local.
	for name, acc := range p.Accounts {
		if acc.Source != config.SourceCLI && acc.Source != config.SourceLocal {
			continue
		}
		if acc.Source != config.SourceCLI {
			acc.Source = config.SourceCLI
		}
		acc.LastVerified = timeNow()
		p.Accounts[name] = acc
		p.Enabled = true
		if p.DefaultAccount == "" {
			p.DefaultAccount = name
		}
		cfg.Providers["bailian"] = p
		if err := config.SaveConfig(cfg, cfgPath); err != nil {
			return err
		}
		fmt.Printf("%s", i18n.T("output.provider.add.preset_exists", presetDisplayName("bailian", ""), name))
		return nil
	}
	name := accountNameFor(p.Accounts, localtools.Candidate{Tool: "bailian", ToolLabel: "Bailian", Target: localtools.Target{Preset: true, ProviderID: "bailian"}})
	p.Accounts[name] = config.Account{
		Source:       config.SourceCLI,
		CreatedAt:    timeNow(),
		LastVerified: timeNow(),
	}
	p.Enabled = true
	if p.DefaultAccount == "" {
		p.DefaultAccount = name
	}
	cfg.Providers["bailian"] = p
	if err := config.SaveConfig(cfg, cfgPath); err != nil {
		return err
	}
	fmt.Printf("%s", i18n.T("output.provider.add.preset_added", presetDisplayName("bailian", ""), name, sourceLabel(config.SourceCLI)))
	return nil
}
