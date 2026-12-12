package cmd

import (
	"bufio"
	"fmt"
	"os"
	"sort"
	"strings"

	"errors"
	"github.com/emmmdty/token-usage/internal/auth"
	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/display"
	"github.com/emmmdty/token-usage/internal/i18n"
	"github.com/emmmdty/token-usage/internal/provider"
	"github.com/mattn/go-runewidth"
	"github.com/spf13/cobra"
)

var providerCmd = &cobra.Command{
	Use:     "provider",
	Aliases: []string{"pr"},
	Short:   "Manage providers",
	Long: `Manage provider definitions and account lists.

All providers share one catalog, grouped by billing model: Token Plan
subscriptions first, then pay-as-you-go balances. Native-login providers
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

Providers are grouped by billing model (Token Plan first, then
pay-as-you-go) and sorted alphabetically inside each group. Each row shows
the display name, enabled state, account count and default account; account
details add credential source, masked key id and plan.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		cfgPath, err := getConfigPath()
		if err != nil {
			return err
		}
		cfg, err := config.LoadOrCreateConfig(cfgPath)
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

Without flags you pick from the catalog, grouped Token Plan first and then
pay-as-you-go. Already-enabled native providers are hidden. The catalog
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
					fmt.Printf(i18n.T("output.provider.add_preset_cli")+"\n", providerDisplayName(cfg, id), id)
				} else {
					fmt.Printf(i18n.T("output.provider.add_preset")+"\n", providerDisplayName(cfg, id), id)
				}
				return nil
			}
			if id == "volcengine" || id == "bailian" {
				fmt.Printf(i18n.T("output.provider.add_preset_coding")+"\n", providerDisplayName(cfg, id))
			} else {
				fmt.Printf(i18n.T("output.provider.add_preset")+"\n", providerDisplayName(cfg, id), id)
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
				fmt.Printf(i18n.T("output.provider.add_custom")+"\n", providerDisplayName(cfg, id), id)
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
	if strings.ContainsAny(name, " \n\x00:") {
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
	fmt.Printf(i18n.T("output.provider.add_custom")+"\n", providerDisplayName(cfg, name), name)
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
				padDisplay(r.id, idW),
				padDisplay(r.display, nameW),
				padDisplay(r.state, stateW),
				accountCountLabel(len(r.accounts)))
			if r.defAcc != "" {
				fmt.Fprintf(&b, "  "+i18n.T("output.provider.list.default"), display.MaskAccount(r.defAcc))
			}
			b.WriteString("\n")
			for _, name := range sortedAccountNames(r.accounts) {
				acc := r.accounts[name]
				detail := accountSourceLabel(acc)
				if acc.KeyID != "" {
					detail += "  " + i18n.T("output.provider.list.key") + ": sk-..." + acc.KeyID
				}
				if acc.Plan != "" {
					detail += "  " + i18n.T("output.provider.list.plan") + ": " + acc.Plan
				}
				if acc.OpencodeAuth != "" {
					detail += "  " + i18n.T("output.provider.list.opencode_auth") + ": " + acc.OpencodeAuth
				}
				fmt.Fprintf(&b, "      %s %s\n", padDisplay(display.MaskAccount(name), 16), detail)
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

func customPtr(cfg *config.Config, id string) *config.CustomProvider {
	if c, ok := cfg.Custom[id]; ok {
		return &c
	}
	return nil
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
	plan     string
	profile  string // volcengine: arkcli profile (multi-account)
	localRef string // volcengine: opencode.json provider entry (multi-account)
	home     string // volcengine: alternate arkcli HOME with its own login
}

// arkcliProfileOptions renders one picker line per arkcli profile:
// name (display name) [type], with the default profile marked.
func arkcliProfileOptions(profiles []provider.ArkcliProfile) []string {
	opts := make([]string, 0, len(profiles))
	for _, pr := range profiles {
		label := pr.Name
		if pr.DisplayName != "" {
			label += " (" + pr.DisplayName + ")"
		}
		if pr.Type != "" {
			label += " [" + pr.Type + "]"
		}
		if pr.IsDefault {
			label += i18n.T("output.account.default_marker")
		}
		opts = append(opts, label)
	}
	return opts
}

// addPresetProvider walks the interactive flow for a preset provider: reuse
// the locally logged-in account or store a new API key.
func addPresetProvider(cfg *config.Config, cfgPath string, reader *bufio.Reader, providerType string, opts addOpts) error {
	if providerType == "volcengine" || providerType == "bailian" {
		return errors.New(i18n.T("error.provider.use_provider_for_cli", providerType))
	}
	p := cfg.Providers[providerType]

	// Determine the plan for volcengine.
	plan := ""
	if providerType == "volcengine" {
		plan = opts.plan
		if plan == "" {
			opts2 := []string{"coding", "agent"}
			idx, err := promptSelect(reader, i18n.T("output.provider.add.subscription_type"), []string{
				i18n.T("output.provider.add.plan_coding"),
				i18n.T("output.provider.add.plan_agent"),
			})
			if err != nil {
				return err
			}
			plan = opts2[idx]
		}
		if plan != provider.PlanCoding && plan != provider.PlanAgent {
			return fmt.Errorf("%s", i18n.T("error.provider.plan_invalid"))
		}
	}

	// `tu add` is the manual-key path: it never scans local tools on its
	// own. An explicit --use-local is still honoured, and CLI-only
	// providers validate their login before anything is written.
	useLocal := opts.useLocal
	localDesc := ""
	if useLocal || providerType == "antigravity" {
		localDesc = detectLocalAccount(cfg, providerType)
	}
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
	}

	// Resolve the arkcli profile for volcengine accounts. Each Volcano
	// account login is one arkcli profile. Interactive binding is only
	// offered when the flow will not take a local account or an API key —
	// key-backed accounts match their profile by key suffix automatically.
	profile := opts.profile
	if providerType == "volcengine" && profile == "" && opts.apiKey == "" && !useLocal && provider.ArkcliAvailable() {
		profiles, err := provider.ArkcliProfiles(opts.home)
		if err == nil && len(profiles) > 0 {
			yes, err := promptYesNo(reader, "  "+i18n.T("prompt.profile_bind"), true)
			if err != nil {
				return err
			}
			if yes {
				idx, err := promptSelect(reader, i18n.T("prompt.profile_select"), arkcliProfileOptions(profiles))
				if err != nil {
					return err
				}
				profile = profiles[idx].Name
			}
		}
	}

	var accountName string
	var acc config.Account

	switch {
	case useLocal && localDesc != "":
		if providerType == "volcengine" {
			// opencode.json can carry several Volcano accounts; register
			// one local account per entry, pinned to its provider id.
			return addVolcengineLocalAccounts(cfg, cfgPath, p, plan, profile, opts)
		}
		accountName = opts.name
		if accountName == "" {
			accountName = "local"
		}
		acc = config.Account{Source: config.SourceLocal, Plan: plan, CreatedAt: timeNow()}
		if providerType == "opencode" {
			// Pin the auth.json entry and keep the key tail for display.
			if key, keyErr := opencodeAuthKey("opencode-go"); keyErr == nil {
				acc.OpencodeAuth = "opencode-go"
				acc.KeyID = auth.ExtractKeyID(key)
			}
		}
		ensureProviderEnabled(cfg, providerType, true)
	case providerType == "volcengine" && profile != "":
		// Profile-only account: the arkcli login IS the credential, no API
		// key needed. Validate the profile live so broken bindings never
		// reach the config.
		fmt.Println("  " + i18n.T("output.provider.add.validating_profile"))
		probe := provider.NewVolcengineProvider("", plan, profile, opts.home)
		if _, err := probe.GetUsage(); err != nil {
			return fmt.Errorf("%s", i18n.T("error.account.key_validation_failed", err))
		}

		accountName = opts.name
		if accountName == "" {
			name, err := promptInput(reader, i18n.T("prompt.account_name"))
			if err != nil {
				return err
			}
			accountName = name
		}
		if strings.ContainsAny(accountName, "/\n\x00:") {
			return errors.New(i18n.T("error.account.name_invalid"))
		}
		if _, exists := p.Accounts[accountName]; exists {
			return fmt.Errorf("%s", i18n.T("error.account.already_exists", display.MaskAccount(accountName), providerType))
		}
		acc = config.Account{Source: config.SourceArkcli, Plan: plan, Profile: profile, CreatedAt: timeNow()}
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
		if strings.ContainsAny(accountName, "/\n\x00:") {
			return errors.New(i18n.T("error.account.name_invalid"))
		}
		// Check before storing: a failed add must not overwrite the key of
		// an existing account.
		if _, exists := p.Accounts[accountName]; exists {
			return fmt.Errorf("%s", i18n.T("error.account.already_exists", display.MaskAccount(accountName), providerType))
		}

		// Validate now so broken keys never reach the config.
		fmt.Println("  " + i18n.T("output.provider.add.validating_key"))
		if err := validateProviderKey(providerType, plan, apiKey, p.Endpoint); err != nil {
			return fmt.Errorf("%s", i18n.T("error.account.key_validation_failed", err))
		}

		if err := auth.StoreAPIKey("token-usage", providerType+"/"+accountName, apiKey); err != nil {
			return fmt.Errorf("%s", i18n.T("error.account.key_store_failed", err))
		}
		acc = config.Account{
			Source:    config.SourceManual,
			KeyID:     auth.ExtractKeyID(apiKey),
			Plan:      plan,
			Profile:   profile,
			CreatedAt: timeNow(),
		}
		ensureProviderEnabled(cfg, providerType, true)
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

	fmt.Printf("%s", i18n.T("output.provider.add.preset_added", presetDisplayName(providerType, plan), display.MaskAccount(accountName), sourceLabel(acc.Source)))
	fmt.Println("  " + i18n.T("output.provider.add.run_quota"))
	return nil
}

// addVolcengineLocalAccounts registers local-source accounts for the
// Volcano entries found in opencode.json. Several entries (one per Volcano
// account, e.g. one per phone) become one account each, pinned to its
// opencode.json provider id via Account.OpencodeProvider.
func addVolcengineLocalAccounts(cfg *config.Config, cfgPath string, p config.PresetProvider, plan, profile string, opts addOpts) error {
	home, _ := os.UserHomeDir()
	credPath := p.CredentialPath("volcengine", home)
	entries, err := volcengineOpencodeEntries(credPath)
	if err != nil || len(entries) == 0 {
		return fmt.Errorf("%s", i18n.T("error.volcengine.no_entries", credPath))
	}

	reader := bufio.NewReader(os.Stdin)
	if opts.name != "" || opts.localRef != "" {
		chosen, err := pickVolcengineEntry(entries, opts, reader)
		if err != nil {
			return err
		}
		entries = []volcengineOpencodeEntry{chosen}
	} else if len(entries) > 1 {
		yes, err := promptYesNo(reader, "  "+i18n.T("prompt.volcengine.add_all", len(entries)), true)
		if err != nil {
			return err
		}
		if !yes {
			ids := make([]string, 0, len(entries))
			for _, e := range entries {
				ids = append(ids, e.ID)
			}
			idx, err := promptSelect(reader, i18n.T("prompt.volcengine.pick_entry"), ids)
			if err != nil {
				return err
			}
			entries = []volcengineOpencodeEntry{entries[idx]}
		}
	}

	if p.Accounts == nil {
		p.Accounts = map[string]config.Account{}
	}
	firstAdded := ""
	for _, e := range entries {
		name := opts.name
		if name == "" || len(entries) > 1 {
			name = deriveVolcengineAccountName(e.ID)
		}
		// Never double-bind one entry: two accounts on the same key would
		// render identical quota rows. Rebind by removing the old account
		// first.
		if owner := volcengineEntryOwner(p.Accounts, e.ID); owner != "" && owner != name {
			fmt.Printf("  %s\n", i18n.T("output.volcengine.entry_skipped", e.ID, display.MaskAccount(owner)))
			continue
		}
		acc := config.Account{
			Source:           config.SourceLocal,
			Plan:             plan,
			Profile:          profile,
			OpencodeProvider: e.ID,
			ArkcliHome:       opts.home,
			CreatedAt:        timeNow(),
		}
		// Re-adding refreshes the binding in place instead of piling up
		// duplicates; a name owned by a non-local account is rejected.
		if existing, ok := p.Accounts[name]; ok {
			if existing.Source != config.SourceLocal {
				return fmt.Errorf("%s", i18n.T("error.account.already_exists", display.MaskAccount(name), "volcengine"))
			}
			acc.CreatedAt = existing.CreatedAt
			acc.LastVerified = existing.LastVerified
		}
		p.Accounts[name] = acc
		if firstAdded == "" {
			firstAdded = name
		}
		fmt.Printf("%s", i18n.T("output.volcengine.entry_added", name, e.ID))
	}

	p.Enabled = true
	if p.DefaultAccount == "" {
		p.DefaultAccount = firstAdded
	}
	cfg.Providers["volcengine"] = p
	if err := config.SaveConfig(cfg, cfgPath); err != nil {
		return err
	}

	if !provider.ArkcliAvailable() {
		fmt.Println()
		for _, line := range strings.Split(i18n.T("output.provider.add.arkcli_note"), "\n") {
			fmt.Println("  " + line)
		}
		fmt.Println()
	}
	fmt.Println("  " + i18n.T("output.provider.add.run_quota"))
	return nil
}

// volcengineEntryOwner returns the name of the local account already bound
// to the opencode.json entry, or "".
func volcengineEntryOwner(accounts map[string]config.Account, entryID string) string {
	for name, a := range accounts {
		if a.Source == config.SourceLocal && a.OpencodeProvider == entryID {
			return name
		}
	}
	return ""
}

// pickVolcengineEntry narrows the opencode.json entries to the one an
// explicit --name / --opencode-provider refers to.
func pickVolcengineEntry(entries []volcengineOpencodeEntry, opts addOpts, reader *bufio.Reader) (volcengineOpencodeEntry, error) {
	ids := make([]string, 0, len(entries))
	for _, e := range entries {
		ids = append(ids, e.ID)
	}
	list := strings.Join(ids, ", ")

	if opts.localRef != "" {
		for _, e := range entries {
			if e.ID == opts.localRef {
				return e, nil
			}
		}
		return volcengineOpencodeEntry{}, fmt.Errorf("%s", i18n.T("error.volcengine.entry_not_found", opts.localRef, list))
	}
	for _, e := range entries {
		if deriveVolcengineAccountName(e.ID) == opts.name {
			return e, nil
		}
	}
	if len(entries) == 1 {
		return entries[0], nil
	}
	return volcengineOpencodeEntry{}, fmt.Errorf("%s", i18n.T("error.volcengine.name_unmappable", opts.name, list))
}

// deriveVolcengineAccountName maps an opencode.json provider id to an
// account name ("Volcano-Engine-coding-plan-2" -> "coding-plan-2").
func deriveVolcengineAccountName(opencodeID string) string {
	n := strings.ToLower(opencodeID)
	n = strings.TrimPrefix(n, "volcano-engine-")
	n = strings.NewReplacer("/", "-", ":", "-", "\n", "").Replace(n)
	if n == "" {
		n = "local"
	}
	return n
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
	case "claude":
		p := cfg.Providers["claude"]
		path := p.CredentialPath(providerType, home)
		if fileExists(path) {
			return i18n.T("provider.local.claude", path)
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
			for accName := range c.Accounts {
				_ = auth.DeleteAPIKey("token-usage", id+"/"+accName)
			}
			delete(cfg.Custom, id)
			if err := config.SaveConfig(cfg, cfgPath); err != nil {
				return err
			}
			fmt.Printf("%s", i18n.T("output.provider.remove.custom_removed", display)+"\n")
			return nil
		}
		if _, ok := cfg.Providers[id]; ok {
			display := providerDisplayName(cfg, id)
			ensureProviderEnabled(cfg, id, false)
			if err := config.SaveConfig(cfg, cfgPath); err != nil {
				return err
			}
			fmt.Printf("%s", i18n.T("output.provider.remove.preset_disabled", display, id)+"\n")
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
