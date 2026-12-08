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
	"github.com/emmmdty/token-usage/internal/i18n"
	"github.com/emmmdty/token-usage/internal/provider"
	"github.com/spf13/cobra"
)

var providerCmd = &cobra.Command{
	Use:     "provider",
	Aliases: []string{"pr"},
	Short:   "Manage providers",
	Long: `Manage providers and their account lists.

Built-in presets (opencode, claude, codex, antigravity, volcengine) ship
enabled with an empty or local account where applicable. Custom providers
wrap one of the built-in query implementations (zai-glm, kimi, minimax,
deepseek, openai-compatible) with your own base URL and API key, and are
only saved after a live quota query succeeds.

Run 'token-usage add' to create a provider together with its first account.`,
}

var providerListCmd = &cobra.Command{
	Use:     "list",
	Aliases: []string{"ls"},
	Short:   "List configured providers",
	Long: `List configured providers with account counts and status.

Shows, for every preset and custom provider: display name, enabled state,
number of accounts, the default account name, and per-account details
(credential source, masked key id, plan).`,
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
	Long: `Add a provider definition, or enable a built-in preset.

Custom providers are defined by an id, a query implementation, and a base
URL. They start with no accounts; add one with 'token-usage add <provider>'.

Examples:
  token-usage provider add                  # interactive
  token-usage provider add claude           # enable a preset
  token-usage provider add my-glm --query-type zai-glm \
      --base-url https://api.z.ai`,
	Args: cobra.MaximumNArgs(1),
	RunE: runProviderAdd,
}

// presetProviderIDs are the built-in providers that provider add can enable.
var presetProviderIDs = []string{"opencode", "claude", "codex", "antigravity", "volcengine"}

func runProviderAdd(cmd *cobra.Command, args []string) error {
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

	if id == "" {
		options := append([]string{}, presetProviderIDs...)
		options = append(options, i18n.T("prompt.provider_add_custom"))
		idx, err := promptSelect(reader, i18n.T("prompt.provider_add_type"), options)
		if err != nil {
			return err
		}
		if idx < len(presetProviderIDs) {
			id = presetProviderIDs[idx]
		}
	}

	if id == "custom" {
		id = ""
	}

	if id != "" {
		if _, ok := cfg.Providers[id]; ok {
			ensureProviderEnabled(cfg, id, true)
			if err := config.SaveConfig(cfg, cfgPath); err != nil {
				return err
			}
			fmt.Printf(i18n.T("output.provider.add_preset")+"\n", id, id)
			return nil
		}
		if _, ok := cfg.Custom[id]; ok {
			return fmt.Errorf("%s", i18n.T("error.provider.custom_exists", id))
		}
	}

	name := id
	if name == "" {
		v, err := promptInput(reader, i18n.T("prompt.provider_name"))
		if err != nil {
			return err
		}
		name = v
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

	if addQueryType == "" {
		opts := append([]string{}, provider.BuiltinKeyQueries...)
		idx, err := promptSelect(reader, i18n.T("prompt.query_impl"), opts)
		if err != nil {
			return err
		}
		addQueryType = opts[idx]
	}
	if _, ok := provider.LookupKeyQuery(addQueryType); !ok {
		return fmt.Errorf("%s", i18n.T("error.provider.unknown_query_type", addQueryType, strings.Join(provider.BuiltinKeyQueries, ", ")))
	}

	baseURL := strings.TrimSuffix(addBaseURL, "/")
	if baseURL == "" {
		v, err := promptInput(reader, i18n.T("prompt.base_url"))
		if err != nil {
			return err
		}
		baseURL = strings.TrimSuffix(v, "/")
	}

	cfg.Custom[name] = config.CustomProvider{
		QueryType: addQueryType,
		BaseURL:   baseURL,
		Enabled:   true,
		Accounts:  map[string]config.Account{},
	}
	if err := config.SaveConfig(cfg, cfgPath); err != nil {
		return err
	}
	fmt.Printf(i18n.T("output.provider.add_custom")+"\n", name, name)
	return nil
}

func renderProviderList(cfg *config.Config) string {
	var b strings.Builder
	b.WriteString("\n  " + i18n.T("output.provider.list.header") + "\n\n")

	ids := make([]string, 0, len(cfg.Providers)+len(cfg.Custom))
	for id := range cfg.Providers {
		ids = append(ids, id)
	}
	for id := range cfg.Custom {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	for _, id := range ids {
		var (
			display  string
			enabled  bool
			defAcc   string
			accounts map[string]config.Account
			queryTyp string
		)
		if p, ok := cfg.Providers[id]; ok {
			enabled = p.Enabled
			defAcc = p.DefaultAccount
			accounts = p.Accounts
		} else {
			c := cfg.Custom[id]
			enabled = c.Enabled
			defAcc = c.DefaultAccount
			accounts = c.Accounts
			queryTyp = " (" + c.QueryType + ")"
		}
		display = displayName(id, planOf(accounts, defAcc), customPtr(cfg, id))
		if c, ok := cfg.Custom[id]; ok && strings.EqualFold(c.QueryType, display) {
			// "MiniMax (minimax)" is noise; the id already carries it.
			queryTyp = ""
		}

		state := i18n.T("output.provider.list.disabled")
		if enabled {
			state = i18n.T("output.provider.list.enabled")
		}
		fmt.Fprintf(&b, "  %-14s %-22s %-9s %s", id, display+queryTyp, state, i18n.T("output.provider.list.accounts", len(accounts)))
		if defAcc != "" {
			fmt.Fprintf(&b, "  "+i18n.T("output.provider.list.default"), defAcc)
		}
		b.WriteString("\n")
		for _, name := range sortedAccountNames(accounts) {
			acc := accounts[name]
			src := acc.Source
			if src == "" {
				src = config.SourceManual
			}
			detail := src
			if acc.KeyID != "" {
				detail += "  key: sk-..." + acc.KeyID
			}
			if acc.Plan != "" {
				detail += "  plan: " + acc.Plan
			}
			if acc.OpencodeAuth != "" {
				detail += "  opencode-auth: " + acc.OpencodeAuth
			}
			fmt.Fprintf(&b, "      %-16s %s\n", name, detail)
		}
	}
	b.WriteString("\n  " + i18n.T("output.provider.list.footer") + "\n\n")
	return b.String()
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
	name         string
	accName      string // custom provider: first account name (default "main")
	apiKey       string
	useLocal     bool
	plan         string
	queryType    string
	baseURL      string
	profile      string // volcengine: arkcli profile (multi-account)
	localRef     string // volcengine: opencode.json provider entry (multi-account)
	home         string // volcengine: alternate arkcli HOME with its own login
	opencodeAuth string // custom/local: read the key from opencode auth.json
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

	// Local detection.
	localDesc := detectLocalAccount(cfg, providerType)
	useLocal := opts.useLocal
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
	if localDesc != "" && !useLocal && opts.apiKey == "" {
		yes, err := promptYesNo(reader, "  "+i18n.T("output.provider.add.detected_local", localDesc), true)
		if err != nil {
			return err
		}
		useLocal = yes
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
			return fmt.Errorf("%s", i18n.T("error.account.already_exists", accountName, providerType))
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
		return fmt.Errorf("%s", i18n.T("error.account.already_exists", accountName, providerType))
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

	fmt.Printf("%s", i18n.T("output.provider.add.preset_added", providerType, accountName, acc.Source))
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
			fmt.Printf("  %s\n", i18n.T("output.volcengine.entry_skipped", e.ID, owner))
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
				return fmt.Errorf("%s", i18n.T("error.account.already_exists", name, "volcengine"))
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

// addCustomProvider collects name/type/base URL/key, validates the quota
// query live, and only persists on success.
func addCustomProvider(cfg *config.Config, cfgPath string, reader *bufio.Reader, opts addOpts) error {
	name := opts.name
	if name == "" {
		v, err := promptInput(reader, i18n.T("prompt.provider_name"))
		if err != nil {
			return err
		}
		name = v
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

	accName := opts.accName
	if accName == "" {
		accName = "main"
	}
	if strings.ContainsAny(accName, "/\n\x00:") {
		return errors.New(i18n.T("error.account.name_invalid"))
	}

	queryType := opts.queryType
	if queryType == "" {
		opts2 := make([]string, 0, len(provider.BuiltinKeyQueries))
		opts2 = append(opts2, provider.BuiltinKeyQueries...)
		idx, err := promptSelect(reader, i18n.T("prompt.query_impl"), opts2)
		if err != nil {
			return err
		}
		queryType = provider.BuiltinKeyQueries[idx]
	}
	if _, ok := provider.LookupKeyQuery(queryType); !ok {
		return fmt.Errorf("%s", i18n.T("error.provider.unknown_query_type", queryType, strings.Join(provider.BuiltinKeyQueries, ", ")))
	}

	baseURL := opts.baseURL
	if baseURL == "" {
		v, err := promptInput(reader, i18n.T("prompt.base_url"))
		if err != nil {
			return err
		}
		baseURL = v
	}
	baseURL = strings.TrimSuffix(baseURL, "/")

	apiKey := opts.apiKey
	source := config.SourceManual
	if opts.opencodeAuth != "" {
		if apiKey != "" {
			return errors.New(i18n.T("error.account.key_and_opencode_auth"))
		}
		key, keyErr := opencodeAuthKey(opts.opencodeAuth)
		if keyErr != nil {
			return keyErr
		}
		apiKey = key
		source = config.SourceLocal
	} else if apiKey == "" {
		v, err := promptSecret(i18n.T("prompt.api_key"))
		if err != nil {
			return err
		}
		apiKey = v
	}
	if apiKey == "" {
		return errors.New(i18n.T("error.account.key_empty"))
	}

	// Live validation: the provider is only saved if quota querying works.
	fmt.Println("  " + i18n.T("output.provider.add.validating_query"))
	q, _ := provider.LookupKeyQuery(queryType)
	usage, err := q(apiKey, baseURL)
	if err != nil {
		fmt.Fprintf(os.Stderr, "\n  %v\n", err)
		fmt.Fprintln(os.Stderr, "  "+i18n.T("output.provider.add.not_saved"))
		return errors.New(i18n.T("error.provider.validation_failed"))
	}

	cfg.Custom[name] = config.CustomProvider{
		QueryType:      queryType,
		BaseURL:        baseURL,
		DisplayName:    "",
		Enabled:        true,
		DefaultAccount: accName,
		Accounts: map[string]config.Account{
			accName: {
				Source:       source,
				KeyID:        auth.ExtractKeyID(apiKey),
				OpencodeAuth: opts.opencodeAuth,
				CreatedAt:    timeNow(),
				LastVerified: timeNow(),
			},
		},
	}
	if source == config.SourceManual {
		if err := auth.StoreAPIKey("token-usage", name+"/"+accName, apiKey); err != nil {
			delete(cfg.Custom, name)
			return fmt.Errorf("%s", i18n.T("error.account.key_store_failed", err))
		}
	}
	if err := config.SaveConfig(cfg, cfgPath); err != nil {
		if source == config.SourceManual {
			_ = auth.DeleteAPIKey("token-usage", name+"/"+accName)
		}
		delete(cfg.Custom, name)
		return err
	}

	fmt.Printf("%s", i18n.T("output.provider.add.custom_added", name, queryType))
	if usage.Note != "" {
		fmt.Printf("  %s\n", usage.Note)
	}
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
	case "volcengine":
		p := cfg.Providers["volcengine"]
		path := p.CredentialPath(providerType, home)
		if entries, err := volcengineOpencodeEntries(path); err == nil && len(entries) > 0 {
			return i18n.T("provider.local.volcengine", len(entries), path)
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
			for accName := range c.Accounts {
				_ = auth.DeleteAPIKey("token-usage", id+"/"+accName)
			}
			delete(cfg.Custom, id)
			if err := config.SaveConfig(cfg, cfgPath); err != nil {
				return err
			}
			fmt.Printf("%s", i18n.T("output.provider.remove.custom_removed", id)+"\n")
			return nil
		}
		if _, ok := cfg.Providers[id]; ok {
			ensureProviderEnabled(cfg, id, false)
			if err := config.SaveConfig(cfg, cfgPath); err != nil {
				return err
			}
			fmt.Printf("%s", i18n.T("output.provider.remove.preset_disabled", id, id)+"\n")
			return nil
		}
		return fmt.Errorf("%s", i18n.T("error.provider.not_found", id))
	},
}

var providerEnableCmd = &cobra.Command{
	Use:   "enable <provider>",
	Short: "Enable a provider",
	Long: `Enable a provider (preset or custom). Disabled providers are skipped
by quota/provider views and 'token-usage add' can also enable a preset.`,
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
	fmt.Printf(i18n.T("output.provider.state")+"\n", id, state)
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
