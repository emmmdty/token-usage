package cmd

import (
	"bufio"
	"fmt"
	"os"
	"sort"
	"strings"
	"unicode"

	"errors"
	"github.com/emmmdty/token-usage/internal/auth"
	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/display"
	"github.com/emmmdty/token-usage/internal/i18n"
	"github.com/emmmdty/token-usage/internal/localtools"
	"github.com/emmmdty/token-usage/internal/provider"
	"github.com/mattn/go-runewidth"
	"github.com/spf13/cobra"
)

var providerCmd = &cobra.Command{
	Use:     "provider",
	Aliases: []string{"pr"},
	Short:   "Manage providers",
	Long: `Manage provider definitions and account lists.

All providers share one catalog, grouped by billing model: Coding Plan,
Token Plan subscriptions, then pay-as-you-go balances. Native-login providers
(opencode, Claude Code, Codex, Antigravity CLI) read local credentials;
API-key providers (Z.ai GLM, Kimi, MiniMax, DeepSeek, Moonshot,
OpenRouter, SiliconFlow) are created from catalog templates.
Cloud Coding Plans (Volcano Engine, Alibaba Bailian) are opt-in and read
their official CLI login instead of a key.

Run 'provider' with no subcommand to add a provider, scan only that
provider's local sources, and optionally add a manual key.`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return runProviderAdd(cmd, args, true)
	},
}

var providerListCmd = &cobra.Command{
	Use:     "list",
	Aliases: []string{"ls"},
	Short:   "List configured providers",
	Long: `List configured providers with account counts and status.

Providers are grouped by billing model (Coding Plan, Token Plan, then
pay-as-you-go) and sorted alphabetically inside each group. Each row shows
the display name, enabled state, account count and default account; account
details add credential source, masked key id and plan.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		cfgPath, err := getConfigPath()
		if err != nil {
			return err
		}
		cfg, err := config.LoadConfig(cfgPath)
		if err != nil {
			return err
		}
		configureAuthFromConfig(cfg)

		return writeOutput(renderProviderList(cfg))
	},
}

var providerAddCmd = &cobra.Command{
	Use:   "add [provider]",
	Short: "Add or enable a provider",
	Long: `Add or enable a provider definition (no account).

Without flags you pick from the catalog, grouped Coding Plan, Token Plan,
then pay-as-you-go. Already-enabled native providers are hidden. The catalog
fills in the query implementation and base URL.

To create a provider and add its first account in one step, use
'token-usage add <template-id>' instead.

Examples:
  token-usage provider add                  # interactive catalog
  token-usage provider add claude           # enable a native-login provider
  token-usage provider add my-glm --query-type zai-glm \
      --base-url https://api.z.ai`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return runProviderAdd(cmd, args, false)
	},
}

// presetProviderIDs are the built-in providers that provider add can enable.
var presetProviderIDs = []string{"opencode", "claude", "codex", "antigravity", "volcengine", "bailian"}

func isPresetProviderID(id string) bool {
	for _, candidate := range presetProviderIDs {
		if candidate == id {
			return true
		}
	}
	return false
}

// runProviderAdd implements both `tu provider` (scanAccounts=true, the
// action-first flow) and `tu provider add` (scanAccounts=false, definition
// only, matching its help text).
func validProviderID(name string) bool {
	if name == "" || strings.ContainsAny(name, " /\\:") {
		return false
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

func runProviderAdd(cmd *cobra.Command, args []string, scanAccounts bool) error {
	cfgPath, err := getConfigPath()
	if err != nil {
		return err
	}
	cfg, err := config.LoadOrCreateConfig(cfgPath)
	if err != nil {
		return err
	}
	configureAuthFromConfig(cfg)

	reader := bufio.NewReader(os.Stdin)
	id := ""
	if len(args) > 0 {
		id = args[0]
	}

	var def providerTemplate
	haveDef := false
	if id == "" {
		type choice struct {
			kind     string // preset | template | custom
			presetID string
			tmpl     providerTemplate
			label    string
			mode     providerMode
			sortName string
		}
		choices := make([]choice, 0, len(presetProviderIDs)+len(customProviderTemplates)+1)
		for _, presetID := range presetProviderIDs {
			if p, ok := cfg.Providers[presetID]; ok && p.Enabled {
				continue // already enabled; `add` is the flow for accounts
			}
			choices = append(choices, choice{
				kind:     "preset",
				presetID: presetID,
				label:    providerLabel(cfg, presetID),
				mode:     providerModeOf(cfg, presetID),
				sortName: providerSortKey(cfg, presetID),
			})
		}
		for _, t := range availableTemplatesForAdd(cfg) {
			choices = append(choices, choice{
				kind:     "template",
				tmpl:     t,
				label:    templateLabel(t),
				mode:     t.Mode,
				sortName: t.SortKey(),
			})
		}
		choices = append(choices, choice{
			kind:     "custom",
			label:    customBaseURLOption(),
			mode:     providerModeOther,
			sortName: "\uffff",
		})
		sort.SliceStable(choices, func(i, j int) bool {
			if choices[i].mode.rank() != choices[j].mode.rank() {
				return choices[i].mode.rank() < choices[j].mode.rank()
			}
			a, b := strings.ToLower(choices[i].sortName), strings.ToLower(choices[j].sortName)
			if a != b {
				return a < b
			}
			return strings.ToLower(choices[i].label) < strings.ToLower(choices[j].label)
		})

		sections := make([]selectSection, 0, len(providerModes))
		for _, mode := range providerModes {
			var items []selectItem
			for i, c := range choices {
				if c.mode == mode {
					items = append(items, selectItem{Label: c.label, Value: i})
				}
			}
			if len(items) > 0 {
				sections = append(sections, selectSection{Mode: mode, Title: mode.heading(), Items: items})
			}
		}

		idx, err := promptSelectSections(reader, i18n.T("prompt.provider_add_type"), sections)
		if err != nil {
			return err
		}
		selected := choices[idx]
		switch selected.kind {
		case "preset":
			id = selected.presetID
		case "template":
			def = selected.tmpl
			haveDef = true
		default:
			var err error
			def, err = resolveProviderDefinition(reader, "openai-compatible", "")
			if err != nil {
				return err
			}
			haveDef = true
		}
	}

	if id == "custom" {
		id = ""
	}

	if id != "" {
		if _, ok := cfg.Providers[id]; !ok && isPresetProviderID(id) {
			cfg.Providers[id] = config.PresetProvider{Accounts: map[string]config.Account{}}
		}
		if _, ok := cfg.Providers[id]; ok {
			ensureProviderEnabled(cfg, id, true)
			if err := config.SaveConfig(cfg, cfgPath); err != nil {
				return err
			}
			if !scanAccounts {
				if id == "volcengine" || id == "bailian" {
					fmt.Printf(i18n.T("output.provider.add_preset_cli")+"\n", providerDisplayName(cfg, id), display.SanitizeControl(id))
				} else {
					fmt.Printf(i18n.T("output.provider.add_preset")+"\n", providerDisplayName(cfg, id), display.SanitizeControl(id))
				}
				return nil
			}
			if id == "volcengine" || id == "bailian" {
				fmt.Printf(i18n.T("output.provider.add_preset_coding")+"\n", providerDisplayName(cfg, id))
			} else {
				fmt.Printf(i18n.T("output.provider.add_preset")+"\n", providerDisplayName(cfg, id), display.SanitizeControl(id))
			}
			return bootstrapProviderAccounts(cfg, cfgPath, reader, id)
		}
		if c, ok := cfg.Custom[id]; ok {
			if !c.Enabled {
				c.Enabled = true
				cfg.Custom[id] = c
				if err := config.SaveConfig(cfg, cfgPath); err != nil {
					return err
				}
			}
			if !scanAccounts {
				fmt.Printf(i18n.T("output.provider.add_custom")+"\n", providerDisplayName(cfg, id), display.SanitizeControl(id))
				return nil
			}
			return bootstrapProviderAccounts(cfg, cfgPath, reader, id)
		}
	}

	if !haveDef {
		def, err = resolveProviderDefinition(reader, addQueryType, addBaseURL)
		if err != nil {
			return err
		}
	}

	name := id
	if name == "" {
		name, err = promptProviderID(reader, def.ID)
		if err != nil {
			return err
		}
	}
	if !validProviderID(name) {
		return errors.New(i18n.T("error.provider.name_spaces"))
	}
	if _, exists := cfg.Providers[name]; exists {
		return fmt.Errorf("%s", i18n.T("error.provider.name_conflicts", name))
	}
	if _, exists := cfg.Custom[name]; exists {
		return fmt.Errorf("%s", i18n.T("error.provider.custom_exists", name))
	}
	if existingID, ok := findEquivalentProvider(cfg, def); ok && existingID != name {
		return fmt.Errorf("%s", i18n.T("error.provider.equivalent_exists", existingID, existingID))
	}

	cfg.Custom[name] = config.CustomProvider{
		QueryType: def.QueryType,
		BaseURL:   def.BaseURL,
		Enabled:   true,
		Accounts:  map[string]config.Account{},
	}
	if err := config.SaveConfig(cfg, cfgPath); err != nil {
		return err
	}
	fmt.Printf(i18n.T("output.provider.add_custom")+"\n", providerDisplayName(cfg, name), display.SanitizeControl(name))
	if !scanAccounts {
		return nil
	}
	return bootstrapProviderAccounts(cfg, cfgPath, reader, name)
}

func renderProviderList(cfg *config.Config) string {
	type row struct {
		id       string
		display  string
		state    string
		accounts map[string]config.Account
		defAcc   string
	}
	rowsByMode := map[providerMode][]row{}
	idW, nameW, stateW := 2, 4, 5
	for _, group := range groupProviderIDs(cfg, configuredProviderIDs(cfg)) {
		for _, id := range group.IDs {
			var r row
			r.id = id
			if p, ok := cfg.Providers[id]; ok {
				r.accounts = p.Accounts
				r.defAcc = p.DefaultAccount
				if p.Enabled {
					r.state = i18n.T("output.provider.list.enabled")
				} else {
					r.state = i18n.T("output.provider.list.disabled")
				}
			} else {
				c := cfg.Custom[id]
				r.accounts = c.Accounts
				r.defAcc = c.DefaultAccount
				if c.Enabled {
					r.state = i18n.T("output.provider.list.enabled")
				} else {
					r.state = i18n.T("output.provider.list.disabled")
				}
			}
			r.display = providerShortName(cfg, id)
			if c, ok := cfg.Custom[id]; ok {
				if _, matched := customTemplate(c, id); !matched && c.DisplayName == "" && c.QueryType != r.display {
					r.display += " (" + c.QueryType + ")"
				}
			}
			if w := runewidth.StringWidth(r.id); w > idW {
				idW = w
			}
			if w := runewidth.StringWidth(r.display); w > nameW {
				nameW = w
			}
			if w := runewidth.StringWidth(r.state); w > stateW {
				stateW = w
			}
			rowsByMode[group.Mode] = append(rowsByMode[group.Mode], r)
		}
	}

	var b strings.Builder
	b.WriteString("\n  " + i18n.T("output.provider.list.header") + "\n\n")
	b.WriteString("  " + padDisplay(i18n.T("output.provider.list.id"), idW) +
		"  " + padDisplay(i18n.T("output.provider.list.name"), nameW) +
		"  " + padDisplay(i18n.T("output.provider.list.state"), stateW) +
		"  " + i18n.T("output.provider.list.account_count") + "\n")
	for _, mode := range providerModes {
		rows := rowsByMode[mode]
		if len(rows) == 0 {
			continue
		}
		b.WriteString("\n  " + mode.heading() + "\n")
		for _, r := range rows {
			fmt.Fprintf(&b, "  %s  %s  %s  %s",
				padDisplay(display.SanitizeControl(r.id), idW),
				padDisplay(display.SanitizeControl(r.display), nameW),
				padDisplay(r.state, stateW),
				accountCountLabel(len(r.accounts)))
			if r.defAcc != "" {
				fmt.Fprintf(&b, "  "+i18n.T("output.provider.list.default"), display.SanitizeControl(display.MaskAccount(r.defAcc)))
			}
			b.WriteString("\n")
			for _, name := range sortedAccountNames(r.accounts) {
				acc := r.accounts[name]
				detail := accountSourceLabel(acc)
				if acc.KeyID != "" {
					detail += "  " + i18n.T("output.provider.list.key") + ": sk-..." + display.SanitizeControl(acc.KeyID)
				}
				if acc.Plan != "" {
					detail += "  " + i18n.T("output.provider.list.plan") + ": " + display.SanitizeControl(acc.Plan)
				}
				if acc.OpencodeAuth != "" {
					detail += "  " + i18n.T("output.provider.list.opencode_auth") + ": " + display.SanitizeControl(acc.OpencodeAuth)
				}
				fmt.Fprintf(&b, "      %s %s\n", padDisplay(display.SanitizeControl(display.MaskAccount(name)), 16), display.SanitizeControl(detail))
			}
		}
	}
	b.WriteString("\n  " + i18n.T("output.provider.list.footer") + "\n\n")
	return b.String()
}

func accountCountLabel(n int) string {
	if n == 1 {
		return i18n.T("output.provider.list.account_one")
	}
	return i18n.T("output.provider.list.accounts", n)
}

func padDisplay(s string, width int) string {
	w := runewidth.StringWidth(s)
	if w >= width {
		return s
	}
	return s + strings.Repeat(" ", width-w)
}

func planOf(accounts map[string]config.Account, def string) string {
	if acc, ok := accounts[def]; ok && acc.Plan != "" {
		return acc.Plan
	}
	for _, acc := range accounts {
		if acc.Plan != "" {
			return acc.Plan
		}
	}
	return ""
}

func sortedAccountNames(accounts map[string]config.Account) []string {
	names := make([]string, 0, len(accounts))
	for name := range accounts {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

var (
	addQueryType string
	addBaseURL   string
)

// addOpts carries the non-interactive flags used by the add command.
// Empty values trigger interactive prompts.
type addOpts struct {
	name     string
	apiKey   string
	useLocal bool
}

// addPresetProvider walks the interactive flow for a preset provider: reuse
// the locally logged-in account or store a new API key.
func addPresetProvider(cfg *config.Config, cfgPath string, reader *bufio.Reader, providerType string, opts addOpts) error {
	if providerType == "volcengine" || providerType == "bailian" {
		return errors.New(i18n.T("error.provider.use_provider_for_cli", providerType))
	}
	p := cfg.Providers[providerType]

	// `tu add` is the manual-key path: it never scans local tools on its
	// own. An explicit --use-local is still honoured, and CLI-only
	// providers validate their login before anything is written.
	useLocal := opts.useLocal
	localDesc := ""
	if useLocal || providerType == "antigravity" {
		localDesc = detectLocalAccount(cfg, providerType)
	}
	if useLocal && localDesc == "" && providerType != "antigravity" && opts.apiKey == "" {
		return fmt.Errorf("%s", i18n.T("error.provider.local_login_missing", providerType))
	}
	validated := false
	if providerType == "antigravity" {
		// Antigravity is CLI-only: there is no API key to paste, and the
		// login lives inside agy. Validate the live query before writing
		// the account so a signed-out CLI never reaches the config.
		if localDesc == "" {
			return fmt.Errorf("%s", i18n.T("provider.antigravity.cli_required"))
		}
		useLocal = true
		fmt.Println("  " + i18n.T("output.provider.add.validating_query"))
		if _, err := provider.NewAntigravityProvider().GetUsage(); err != nil {
			return fmt.Errorf("%s", i18n.T("error.antigravity.login_failed", err))
		}
		validated = true
	}

	var accountName string
	var acc config.Account

	switch {
	case useLocal && localDesc != "":
		accountName = opts.name
		acc = config.Account{Source: config.SourceLocal, CreatedAt: timeNow()}
		pinned := false
		if providerType == "opencode" {
			// Pin the auth.json entry and keep the key tail for display.
			if key, keyErr := opencodeAuthKey("opencode-go"); keyErr == nil {
				acc.OpencodeAuth = "opencode-go"
				acc.KeyID = auth.ExtractKeyID(key)
				pinned = true
			}
		}
		if !pinned && providerType == "opencode" {
			// OpenCode 2 stores credentials in its database; keep the
			// tool/ref pointer instead of falling back to auth.json.
			c, ok := detectOpenCodeCandidate()
			if !ok {
				return fmt.Errorf("%s", i18n.T("provider.local.opencode_missing"))
			}
			fmt.Println("  " + i18n.T("output.provider.add.validating_query"))
			if err := validateCandidate(c); err != nil {
				return fmt.Errorf("%s", i18n.T("error.account.key_validation_failed", err))
			}
			if accountName == "" {
				accountName = c.AccountName()
			}
			acc.LocalTool = c.Tool
			acc.LocalRef = c.LocalRef
			acc.LocalHome = c.LocalHome
			if c.Kind == localtools.KindAPIKey {
				acc.KeyID = auth.ExtractKeyID(c.Secret)
			}
			validated = true
		}
		if accountName == "" {
			accountName = "local"
		}
		ensureProviderEnabled(cfg, providerType, true)
	default:
		apiKey := opts.apiKey
		if apiKey == "" {
			secret, err := promptSecret(i18n.T("prompt.api_key"))
			if err != nil {
				return err
			}
			apiKey = secret
		}
		if apiKey == "" {
			return errors.New(i18n.T("error.account.key_empty"))
		}

		accountName = opts.name
		if accountName == "" {
			name, err := promptInput(reader, i18n.T("prompt.account_name"))
			if err != nil {
				return err
			}
			accountName = name
		}
		if !validAccountName(accountName) {
			return errors.New(i18n.T("error.account.name_invalid"))
		}
		// Check before storing: a failed add must not overwrite the key of
		// an existing account.
		if _, exists := p.Accounts[accountName]; exists {
			return fmt.Errorf("%s", i18n.T("error.account.already_exists", display.MaskAccount(accountName), providerType))
		}

		// Validate now so broken keys never reach the config.
		fmt.Println("  " + i18n.T("output.provider.add.validating_key"))
		if err := validateProviderKey(providerType, apiKey, p.Endpoint); err != nil {
			return fmt.Errorf("%s", i18n.T("error.account.key_validation_failed", err))
		}
		validated = true

		if err := auth.StoreAPIKey("token-usage", providerType+"/"+accountName, apiKey); err != nil {
			return fmt.Errorf("%s", i18n.T("error.account.key_store_failed", err))
		}
		acc = config.Account{
			Source:    config.SourceManual,
			KeyID:     auth.ExtractKeyID(apiKey),
			CreatedAt: timeNow(),
		}
		ensureProviderEnabled(cfg, providerType, true)
	}
	if validated {
		acc.LastVerified = timeNow()
	}
	if !validAccountName(accountName) {
		return errors.New(i18n.T("error.account.name_invalid"))
	}

	if p.Accounts == nil {
		p.Accounts = map[string]config.Account{}
	}
	if _, exists := p.Accounts[accountName]; exists && acc.Source != config.SourceLocal {
		return fmt.Errorf("%s", i18n.T("error.account.already_exists", display.MaskAccount(accountName), providerType))
	}
	// Adding an account (re)enables the provider.
	p.Enabled = true
	p.Accounts[accountName] = acc
	if p.DefaultAccount == "" {
		p.DefaultAccount = accountName
	}
	cfg.Providers[providerType] = p

	if err := config.SaveConfig(cfg, cfgPath); err != nil {
		if acc.Source == config.SourceManual {
			_ = auth.DeleteAPIKey("token-usage", providerType+"/"+accountName)
		}
		return err
	}

	fmt.Printf("%s", i18n.T("output.provider.add.preset_added", presetDisplayName(providerType, acc.Plan), display.MaskAccount(accountName), sourceLabel(acc.Source)))
	fmt.Println("  " + i18n.T("output.provider.add.run_quota"))
	return nil
}

// detectLocalAccount reports a human-readable description of the local
// credentials for a preset, or "" when none exist.
func detectLocalAccount(cfg *config.Config, providerType string) string {
	home, _ := os.UserHomeDir()
	switch providerType {
	case "opencode":
		if key, err := opencodeAuthKey("opencode-go"); err == nil && key != "" {
			return i18n.T("provider.local.opencode", opencodeAuthPath())
		}
		// OpenCode 2 keeps credentials in opencode.db; the localtools
		// scanner knows how to export them through the official CLI.
		if c, ok := detectOpenCodeCandidate(); ok {
			return i18n.T("provider.local.opencode", c.SourcePath)
		}
	case "claude":
		p := cfg.Providers["claude"]
		path := p.CredentialPath(providerType, home)
		if localtools.ReadClaudeToken(path) != "" {
			if fileExists(path) {
				return i18n.T("provider.local.claude", path)
			}
			return i18n.T("provider.local.claude_keychain")
		}
	case "codex":
		p := cfg.Providers["codex"]
		path := p.CredentialPath(providerType, home)
		if fileExists(path) {
			return i18n.T("provider.local.codex", path)
		}
	case "antigravity":
		if provider.AntigravityAvailable() {
			if path := provider.AntigravityTokenPath(); fileExists(path) {
				return i18n.T("provider.local.antigravity_cli", path)
			}
			return i18n.T("provider.local.antigravity")
		}
	}
	return ""
}

// detectOpenCodeCandidate returns one supported OpenCode Go login from any
// OpenCode storage version (legacy auth.json or the v2 database).
func detectOpenCodeCandidate() (localtools.Candidate, bool) {
	cands, _ := localtools.ScanTools([]string{"opencode"}, localtools.ScanOptions{})
	for _, c := range cands {
		if c.Supported && c.Target.Preset && c.Target.ProviderID == "opencode" {
			return c, true
		}
	}
	return localtools.Candidate{}, false
}

func ensureProviderEnabled(cfg *config.Config, providerType string, enabled bool) {
	p := cfg.Providers[providerType]
	p.Enabled = enabled
	cfg.Providers[providerType] = p
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

var providerRemoveCmd = &cobra.Command{
	Use:     "remove <provider>",
	Aliases: []string{"rm"},
	Short:   "Remove a custom provider or disable a preset",
	Long: `Remove a provider.

For custom providers this deletes the provider, all of its accounts, and
their stored API keys. Built-in presets are only disabled (their accounts
are kept); re-enable with 'token-usage provider enable <provider>'.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		id := args[0]
		cfgPath, err := getConfigPath()
		if err != nil {
			return err
		}
		cfg, err := config.LoadOrCreateConfig(cfgPath)
		if err != nil {
			return err
		}
		configureAuthFromConfig(cfg)

		if c, ok := cfg.Custom[id]; ok {
			display := providerDisplayName(cfg, id)
			accountNames := make([]string, 0, len(c.Accounts))
			for accName := range c.Accounts {
				accountNames = append(accountNames, accName)
			}
			delete(cfg.Custom, id)
			if err := config.SaveConfig(cfg, cfgPath); err != nil {
				return err
			}
			var cleanupErr error
			for _, accName := range accountNames {
				if err := auth.DeleteAPIKey("token-usage", id+"/"+accName); err != nil && cleanupErr == nil {
					cleanupErr = err
				}
			}
			fmt.Printf("%s", i18n.T("output.provider.remove.custom_removed", display)+"\n")
			if cleanupErr != nil {
				return fmt.Errorf("%s", i18n.T("error.provider.remove_key_cleanup", cleanupErr))
			}
			return nil
		}
		if _, ok := cfg.Providers[id]; ok {
			displayName := providerDisplayName(cfg, id)
			ensureProviderEnabled(cfg, id, false)
			if err := config.SaveConfig(cfg, cfgPath); err != nil {
				return err
			}
			fmt.Printf("%s", i18n.T("output.provider.remove.preset_disabled", displayName, display.SanitizeControl(id))+"\n")
			return nil
		}
		return fmt.Errorf("%s", i18n.T("error.provider.not_found", id))
	},
}

var providerEnableCmd = &cobra.Command{
	Use:   "enable <provider>",
	Short: "Enable a provider",
	Long: `Enable a provider (preset or custom). Disabled providers are skipped by
the default usage view and provider list, and 'token-usage add' can also
enable a preset.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return setProviderEnabled(args[0], true)
	},
}

var providerDisableCmd = &cobra.Command{
	Use:   "disable <provider>",
	Short: "Disable a provider",
	Long: `Disable a provider (preset or custom) without deleting its accounts.
Queries skip disabled providers until re-enabled.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return setProviderEnabled(args[0], false)
	},
}

func setProviderEnabled(id string, enabled bool) error {
	cfgPath, err := getConfigPath()
	if err != nil {
		return err
	}
	cfg, err := config.LoadOrCreateConfig(cfgPath)
	if err != nil {
		return err
	}
	if p, ok := cfg.Providers[id]; ok {
		p.Enabled = enabled
		cfg.Providers[id] = p
	} else if c, ok := cfg.Custom[id]; ok {
		c.Enabled = enabled
		cfg.Custom[id] = c
	} else {
		return fmt.Errorf("%s", i18n.T("error.provider.not_found", id))
	}
	if err := config.SaveConfig(cfg, cfgPath); err != nil {
		return err
	}
	state := i18n.T("output.provider.list.disabled")
	if enabled {
		state = i18n.T("output.provider.list.enabled")
	}
	fmt.Printf(i18n.T("output.provider.state")+"\n", providerDisplayName(cfg, id), state)
	return nil
}

func init() {
	providerAddCmd.Flags().StringVar(&addQueryType, "query-type", "", "custom query implementation (zai-glm|kimi|minimax|deepseek|openai-compatible)")
	providerAddCmd.Flags().StringVar(&addBaseURL, "base-url", "", "custom provider base URL")

	providerCmd.AddCommand(providerListCmd)
	providerCmd.AddCommand(providerAddCmd)
	providerCmd.AddCommand(providerRemoveCmd)
	providerCmd.AddCommand(providerEnableCmd)
	providerCmd.AddCommand(providerDisableCmd)
	rootCmd.AddCommand(providerCmd)
}
