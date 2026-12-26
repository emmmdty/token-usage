package cmd

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"unicode"

	"errors"
	"github.com/emmmdty/token-usage/internal/auth"
	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/display"
	"github.com/emmmdty/token-usage/internal/fsutil"
	"github.com/emmmdty/token-usage/internal/i18n"
	"github.com/emmmdty/token-usage/internal/provider"
	"github.com/mattn/go-runewidth"
	"github.com/spf13/cobra"
)

var (
	acctProvider     string
	acctKey          string
	acctUseLocal     bool
	acctOpencodeAuth string
)

func isCustom(cfg *config.Config, id string) bool {
	_, ok := cfg.Custom[id]
	return ok
}

func cloneAccountMap(in map[string]config.Account) map[string]config.Account {
	if in == nil {
		return nil
	}
	out := make(map[string]config.Account, len(in))
	for name, acc := range in {
		out[name] = acc
	}
	return out
}

func clonePresetProvider(p config.PresetProvider) config.PresetProvider {
	p.Accounts = cloneAccountMap(p.Accounts)
	return p
}

func cloneCustomProvider(c config.CustomProvider) config.CustomProvider {
	c.Accounts = cloneAccountMap(c.Accounts)
	return c
}

// addCustomAccount stores an additional API key under an existing custom
// provider, validating it live first.
func addCustomAccount(cfg *config.Config, cfgPath string, reader *bufio.Reader, providerID, name, opencodeAuth string) error {
	custom := cfg.Custom[providerID]
	q, ok := provider.LookupKeyQuery(custom.QueryType)
	if !ok {
		return fmt.Errorf("%s", i18n.T("error.query.unknown_type", custom.QueryType))
	}
	if custom.Accounts == nil {
		custom.Accounts = map[string]config.Account{}
	}

	apiKey := acctKey
	source := config.SourceManual
	if opencodeAuth != "" {
		if apiKey != "" {
			return errors.New(i18n.T("error.account.key_and_opencode_auth"))
		}
		key, err := opencodeAuthKey(opencodeAuth)
		if err != nil {
			return err
		}
		apiKey = key
		source = config.SourceLocal
	} else if apiKey == "" {
		if hint := providerKeyHint(cfg, providerID); hint != "" {
			fmt.Println("  " + hint)
		}
		secret, err := promptSecret(i18n.T("prompt.api_key"))
		if err != nil {
			return err
		}
		apiKey = secret
	}
	if apiKey == "" {
		return errors.New(i18n.T("error.account.key_empty"))
	}

	accountName := name
	if accountName == "" {
		if !stdinIsTerminal() {
			return errors.New(i18n.T("error.prompt.target_required", i18n.T("prompt.account_name")))
		}
		v, err := promptInput(reader, i18n.T("prompt.account_name"))
		if err != nil {
			return err
		}
		accountName = v
	}
	if !validAccountName(accountName) {
		return errors.New(i18n.T("error.account.name_invalid"))
	}
	if _, exists := custom.Accounts[accountName]; exists {
		return fmt.Errorf("%s", i18n.T("error.account.already_exists", display.MaskAccount(accountName), providerID))
	}

	fmt.Println("  " + i18n.T("output.provider.add.validating_query"))
	if _, err := q(apiKey, custom.BaseURL); err != nil {
		fmt.Fprintf(os.Stderr, "\n  %v\n", err)
		return errors.New(i18n.T("error.account.not_saved"))
	}

	if source == config.SourceManual {
		if err := auth.StoreAPIKey("token-usage", providerID+"/"+accountName, apiKey); err != nil {
			return fmt.Errorf("%s", i18n.T("error.account.key_store_failed", err))
		}
	}
	custom.Accounts[accountName] = config.Account{
		Source:       source,
		KeyID:        auth.ExtractKeyID(apiKey),
		OpencodeAuth: opencodeAuth,
		CreatedAt:    timeNow(),
		LastVerified: timeNow(),
	}
	if custom.DefaultAccount == "" {
		custom.DefaultAccount = accountName
	}
	custom.Enabled = true
	cfg.Custom[providerID] = custom
	if err := config.SaveConfig(cfg, cfgPath); err != nil {
		if source == config.SourceManual {
			_ = auth.DeleteAPIKey("token-usage", providerID+"/"+accountName)
		}
		return err
	}
	fmt.Printf("%s", i18n.T("output.account.add.added", display.SanitizeControl(display.MaskAccount(accountName)), providerDisplayName(cfg, providerID)))
	return nil
}

// runAccountList loads config and renders the account list.
func validAccountName(name string) bool {
	if name == "" || strings.ContainsAny(name, "/\\:") {
		return false
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

func runAccountList(cmd *cobra.Command, args []string) error {
	providerFilter := acctProvider
	if len(args) > 0 {
		providerFilter = args[0]
	}
	cfgPath, err := getConfigPath()
	if err != nil {
		return err
	}
	cfg, err := config.LoadConfig(cfgPath)
	if err != nil {
		return err
	}
	configureAuthFromConfig(cfg)

	return writeOutput(renderAccountList(cfg, providerFilter))
}

func renderAccountList(cfg *config.Config, providerFilter string) string {
	// Group accounts by provider in stable order. Managed Codex/agy
	// snapshots are appended to the same provider groups so users do not
	// have to learn a second account listing command.
	type configRow struct {
		pa          config.ProviderAccount
		displayName string
		identity    string
	}
	type group struct {
		id       string
		display  string
		mode     providerMode
		def      string
		accounts []configRow
		managed  []accountRef
	}
	managed := managedAccountRefs(cfg, providerFilter)
	managedActive := map[string]bool{}
	for _, mr := range managed {
		if mr.Active {
			managedActive[mr.ProviderID] = true
		}
	}
	liveInfo := readLiveLocalActiveInfo(cfg, providerFilter)

	groups := map[string]*group{}
	var order []string
	for _, pa := range cfg.AllAccounts() {
		if providerFilter != "" && pa.ProviderID != providerFilter {
			continue
		}
		if implicitInertAccount(cfg, pa) {
			continue
		}
		if managedActive[pa.ProviderID] && liveInfo.isActiveLocal(pa) {
			continue
		}
		g, ok := groups[pa.ProviderID]
		if !ok {
			g = &group{
				id:      pa.ProviderID,
				display: providerShortName(cfg, pa.ProviderID),
				mode:    providerModeOf(cfg, pa.ProviderID),
				def:     defaultAccountFor(cfg, pa.ProviderID),
			}
			groups[pa.ProviderID] = g
			order = append(order, pa.ProviderID)
		}
		dispName, ident, _ := liveInfo.liveMeta(pa)
		if dispName == "" {
			dispName = pa.Account
		}
		g.accounts = append(g.accounts, configRow{pa: pa, displayName: dispName, identity: ident})
	}
	for _, mr := range managed {
		g, ok := groups[mr.ProviderID]
		if !ok {
			g = &group{
				id:      mr.ProviderID,
				display: providerShortName(cfg, mr.ProviderID),
				mode:    providerModeOf(cfg, mr.ProviderID),
				def:     defaultAccountFor(cfg, mr.ProviderID),
			}
			groups[mr.ProviderID] = g
			order = append(order, mr.ProviderID)
		}
		g.managed = append(g.managed, mr)
	}
	if len(order) == 0 {
		return i18n.T("output.account.list.empty") + "\n"
	}
	sort.SliceStable(order, func(i, j int) bool {
		a, b := groups[order[i]], groups[order[j]]
		if a.mode.rank() != b.mode.rank() {
			return a.mode.rank() < b.mode.rank()
		}
		an, bn := strings.ToLower(providerSortKey(cfg, a.id)), strings.ToLower(providerSortKey(cfg, b.id))
		if an != bn {
			return an < bn
		}
		return order[i] < order[j]
	})

	nameWidth := 7
	for _, id := range order {
		for _, row := range groups[id].accounts {
			w := runewidth.StringWidth(display.SanitizeControl(row.pa.ProviderID) + "/" + display.SanitizeControl(display.MaskAccount(row.displayName)))
			if w+2 > nameWidth {
				nameWidth = w + 2
			}
		}
		for _, mr := range groups[id].managed {
			w := runewidth.StringWidth(display.SanitizeControl(mr.ProviderID) + "/" + display.SanitizeControl(display.MaskAccount(mr.Account)))
			if w+2 > nameWidth {
				nameWidth = w + 2
			}
		}
	}

	var out strings.Builder
	out.WriteString("\n")
	lastMode := providerMode("")
	for _, id := range order {
		g := groups[id]
		if g.mode != lastMode {
			out.WriteString("  " + g.mode.heading() + "\n\n")
			lastMode = g.mode
		}
		fmt.Fprintf(&out, "  %s\n", display.SanitizeControl(g.display))
		for _, row := range g.accounts {
			pa := row.pa
			acc := pa.Data
			status, lastVerified := configAccountVerification(acc)
			marker := "  "
			if pa.Account == g.def {
				marker = "-> "
			}
			keyID := ""
			if acc.KeyID != "" {
				keyID = "  " + i18n.T("output.account.list.key") + ": sk-..." + display.SanitizeControl(acc.KeyID)
			}
			identity := ""
			if row.identity != "" {
				identity = "  " + i18n.T("output.account.list.identity") + ": " + display.SanitizeControl(row.identity)
			}
			profile := ""
			if acc.Profile != "" {
				profile = "  " + i18n.T("output.account.list.profile") + ": " + display.SanitizeControl(acc.Profile)
			}
			home := ""
			if acc.ArkcliHome != "" {
				home = "  " + i18n.T("output.account.list.arkcli_home") + ": " + display.SanitizeControl(acc.ArkcliHome)
			}
			plan := ""
			if acc.Plan != "" {
				plan = "  " + i18n.T("output.account.list.plan") + ": " + display.SanitizeControl(acc.Plan)
			}
			authRef := ""
			if acc.OpencodeAuth != "" {
				authRef = "  " + i18n.T("output.account.list.opencode_auth") + ": " + display.SanitizeControl(acc.OpencodeAuth)
			}
			padded := display.SanitizeControl(pa.ProviderID) + "/" + display.SanitizeControl(display.MaskAccount(row.displayName))
			padded += strings.Repeat(" ", nameWidth-runewidth.StringWidth(padded))
			fmt.Fprintf(&out, "  %s%s  %s: %s%s%s  %s: %s  %s: %s%s%s%s%s\n",
				marker, padded,
				i18n.T("output.account.list.source"), display.SanitizeControl(accountSourceLabel(acc)),
				keyID, identity,
				i18n.T("output.account.list.status"), status,
				i18n.T("output.account.list.last_verified"), lastVerified,
				profile, plan, home, authRef)
		}
		for _, mr := range g.managed {
			marker := "  "
			if mr.Active {
				marker = "* "
			}
			padded := display.SanitizeControl(mr.ProviderID) + "/" + display.SanitizeControl(display.MaskAccount(mr.Account))
			padded += strings.Repeat(" ", nameWidth-runewidth.StringWidth(padded))
			detail := i18n.T("output.account.list.source") + ": " + display.SanitizeControl(mr.Source)
			if mr.Identity != "" {
				detail += "  " + i18n.T("output.account.list.identity") + ": " + display.SanitizeControl(mr.Identity)
			}
			detail += "  " + i18n.T("output.account.list.status") + ": " + display.SanitizeControl(mr.Status)
			if mr.Active {
				detail += "  " + i18n.T("output.account.list.active")
			}
			fmt.Fprintf(&out, "  %s%s  %s\n", marker, padded, detail)
		}
		out.WriteString("\n")
	}
	return out.String()
}

// runAccountRemove removes one config or managed account, optionally
// choosing it interactively, after previewing the impact and confirming.
func runAccountRemove(cmd *cobra.Command, args []string) error {
	cfgPath, err := getConfigPath()
	if err != nil {
		return err
	}
	cfg, err := config.LoadConfig(cfgPath)
	if err != nil {
		return err
	}
	configureAuthFromConfig(cfg)

	reader := newStdinReader()
	var ref accountRef
	if len(args) == 0 {
		refs := unifiedAccountRefs(cfg, "")
		if len(refs) == 0 {
			return errors.New(i18n.T("error.account.none_configured"))
		}
		if !stdinIsTerminal() {
			return nonInteractiveTargetError(accountOptionLabels(cfg, refs))
		}
		ref, err = pickAccountRef(reader, cfg, i18n.T("prompt.account.select_remove"), refs)
	} else {
		ref, err = resolveUnifiedAccount(cfg, args)
	}
	if err != nil {
		return err
	}

	label := managedRefLabel(ref)
	var prompt string
	if ref.Managed {
		prompt = i18n.T("prompt.confirm.remove_managed", label)
	} else {
		prompt = i18n.T("prompt.confirm.remove_account", label)
	}
	confirmed, err := confirmDestructive(reader, prompt, rmYes)
	if err != nil {
		return err
	}
	if !confirmed {
		printCanceled()
		return nil
	}

	if ref.Managed {
		if err := removeManagedAccount(cfg, ref); err != nil {
			return err
		}
		fmt.Printf("%s", i18n.T("output.account.remove.managed_removed", display.SanitizeControl(label)))
		return nil
	}

	providerID, accountName := ref.ProviderID, ref.Account
	providerName := providerDisplayName(cfg, providerID)
	oldPreset, hadPreset := cfg.Providers[providerID]
	if hadPreset {
		oldPreset = clonePresetProvider(oldPreset)
	}
	oldCustom, hadCustom := cfg.Custom[providerID]
	if hadCustom {
		oldCustom = cloneCustomProvider(oldCustom)
	}
	var accountData config.Account
	if hadPreset {
		accountData = oldPreset.Accounts[accountName]
	} else if hadCustom {
		accountData = oldCustom.Accounts[accountName]
	}
	manual := accountData.Source == "" || accountData.Source == config.SourceManual
	providerRemoved := removeAccount(cfg, providerID, accountName)
	if err := config.SaveConfig(cfg, cfgPath); err != nil {
		return err
	}

	if manual {
		if err := auth.DeleteAPIKey("token-usage", providerID+"/"+accountName); err != nil {
			restore := func() error {
				if hadPreset {
					cfg.Providers[providerID] = oldPreset
				} else {
					delete(cfg.Providers, providerID)
				}
				if hadCustom {
					cfg.Custom[providerID] = oldCustom
				} else {
					delete(cfg.Custom, providerID)
				}
				return config.SaveConfig(cfg, cfgPath)
			}
			if rollbackErr := restore(); rollbackErr != nil {
				return fmt.Errorf("%s", i18n.T("error.rollback_failed", i18n.T("error.account.key_delete_failed", err), rollbackErr))
			}
			return fmt.Errorf("%s", i18n.T("error.account.key_delete_failed", err))
		}
	}
	fmt.Printf("%s", i18n.T("output.account.remove.removed", display.SanitizeControl(display.MaskAccount(accountName)), display.SanitizeControl(providerName)))
	if providerRemoved {
		fmt.Printf("%s", i18n.T("output.account.remove.provider_removed", providerName))
	}
	return nil
}

// removeAccount deletes one account from cfg. It reports whether the parent
// custom provider was left empty and therefore removed too.
func removeAccount(cfg *config.Config, providerID, accountName string) (providerRemoved bool) {
	if p, ok := cfg.Providers[providerID]; ok {
		delete(p.Accounts, accountName)
		if p.DefaultAccount == accountName {
			p.DefaultAccount = ""
		}
		cfg.Providers[providerID] = p
		return false
	}
	c, ok := cfg.Custom[providerID]
	if !ok {
		return false
	}
	delete(c.Accounts, accountName)
	if c.DefaultAccount == accountName {
		c.DefaultAccount = ""
	}
	if len(c.Accounts) == 0 {
		delete(cfg.Custom, providerID)
		return true
	}
	cfg.Custom[providerID] = c
	return false
}

// matchAccount accepts either the raw account name or its masked display,
// so users can copy the name shown by `ls` into `rm` and `-n` filters.
func matchAccount(name, query string) bool {
	return name == query || display.MaskAccount(name) == query
}

// resolveProviderAccount turns CLI args into a (provider, account) pair.
// Accepts "provider account" or just "account" when the name is unique.
func resolveProviderAccount(cfg *config.Config, args []string) (string, string, error) {
	if len(args) == 2 {
		providerID, accountName := args[0], args[1]
		accounts, _, err := cfg.FindProvider(providerID)
		if err != nil {
			return "", "", err
		}
		var matches []string
		for raw := range accounts {
			if matchAccount(raw, accountName) {
				matches = append(matches, raw)
			}
		}
		switch len(matches) {
		case 0:
			return "", "", fmt.Errorf("%s", i18n.T("error.account.not_found", display.MaskAccount(accountName), providerID))
		case 1:
			return providerID, matches[0], nil
		default:
			sort.Strings(matches)
			shown := make([]string, len(matches))
			for i, name := range matches {
				shown[i] = display.MaskAccount(name)
			}
			return "", "", fmt.Errorf("%s", i18n.T("error.account.ambiguous_masked", display.MaskAccount(accountName), strings.Join(shown, ", ")))
		}
	}
	if len(args) == 1 {
		parts := strings.SplitN(args[0], "/", 2)
		if len(parts) == 2 {
			return resolveProviderAccount(cfg, parts)
		}
		var matches []config.ProviderAccount
		for _, pa := range cfg.AllAccounts() {
			if matchAccount(pa.Account, args[0]) {
				matches = append(matches, pa)
			}
		}
		switch len(matches) {
		case 0:
			return "", "", fmt.Errorf("%s", i18n.T("error.account.not_found_simple", display.MaskAccount(args[0])))
		case 1:
			return matches[0].ProviderID, matches[0].Account, nil
		default:
			var ids []string
			for _, m := range matches {
				ids = append(ids, m.ProviderID+"/"+display.MaskAccount(m.Account))
			}
			return "", "", fmt.Errorf("%s", i18n.T("error.account.ambiguous", display.MaskAccount(args[0]), strings.Join(ids, ", ")))
		}
	}
	return "", "", errors.New(i18n.T("error.account.usage_remove"))
}

type ExportAccount struct {
	Provider string `json:"provider"`
	Name     string `json:"name"`
	KeyID    string `json:"key_id"`
}

type ExportData struct {
	Accounts []ExportAccount `json:"accounts"`
}

type ImportAccount struct {
	Provider string `json:"provider,omitempty"`
	Name     string `json:"name"`
	APIKey   string `json:"api_key"`
}

type ImportData struct {
	Accounts []ImportAccount `json:"accounts"`
}

var exportCmd = &cobra.Command{
	Use:     "export",
	Aliases: []string{"ae"},
	Short:   "Export account metadata (no secrets)",
	Long: `Export account metadata as JSON.

The output contains provider id, account name, and masked key id only —
API keys are never written. Use with --output to write to a file.`,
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

		var exportData ExportData
		for _, pa := range cfg.AllAccounts() {
			exportData.Accounts = append(exportData.Accounts, ExportAccount{
				Provider: pa.ProviderID,
				Name:     pa.Account,
				KeyID:    pa.Data.KeyID,
			})
		}
		if len(exportData.Accounts) == 0 {
			return fmt.Errorf("%s", i18n.T("error.account.export_no_accounts"))
		}

		jsonData, err := json.MarshalIndent(exportData, "", "  ")
		if err != nil {
			return fmt.Errorf("%s", i18n.T("error.account.export_serialize", err))
		}
		if outputFile != "" {
			if err := fsutil.WriteFileAtomic(outputFile, jsonData, 0600); err != nil {
				return fmt.Errorf("%s", i18n.T("error.config.file_write", err))
			}
			fmt.Printf("%s", i18n.T("output.account.export.exported", outputFile)+"\n")
		} else {
			fmt.Println(string(jsonData))
		}
		return nil
	},
}

var (
	localImportDryRun  bool
	localImportJSON    bool
	localImportWindows bool
)

var importCmd = &cobra.Command{
	Use:     "import [file]",
	Aliases: []string{"ai"},
	Short:   "Import locally detected accounts or a JSON file",
	Long: `Import accounts from local Coding Agents, or from a JSON file.

Without a file argument, scan OpenCode, DSH, MiniMax Code, ZCode and
Kimi Code for local logins and offer a multi-select import. This is also
the first-run flow. No secret is copied: the config stores a tool/ref
pointer and every query re-reads the source.

With a JSON file, the legacy export format is imported:
  {
    "accounts": [
      {"provider": "opencode", "name": "work", "api_key": "sk-..."}
    ]
  }

Examples:
  token-usage import
  token-usage import --dry-run
  token-usage import --include-windows
  token-usage import accounts.json`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if len(args) > 0 && (localImportDryRun || localImportJSON || localImportWindows) {
			return errors.New(i18n.T("error.account.import_file_flags"))
		}
		cfgPath, err := getConfigPath()
		if err != nil {
			return err
		}
		cfg, err := config.LoadConfig(cfgPath)
		if err != nil {
			return err
		}
		configureAuthFromConfig(cfg)

		if len(args) == 0 {
			return runLocalImport(cfg, cfgPath, bufio.NewReader(os.Stdin), localImportOpts{
				DryRun:         localImportDryRun,
				JSON:           localImportJSON,
				IncludeWindows: localImportWindows,
			})
		}
		return importAccountsFile(cfg, cfgPath, args[0])
	},
}

// importAccountsFile preserves the original JSON import behaviour.
func importAccountsFile(cfg *config.Config, cfgPath, path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("%s", i18n.T("error.account.import_read", err))
	}
	var importData ImportData
	if err := json.Unmarshal(data, &importData); err != nil {
		return fmt.Errorf("%s", i18n.T("error.account.import_parse", err))
	}
	if len(importData.Accounts) == 0 {
		return errors.New(i18n.T("error.account.import_no_accounts"))
	}

	var imported, skipped int
	for _, entry := range importData.Accounts {
		providerID := entry.Provider
		if providerID == "" {
			providerID = "opencode" // legacy exports were opencode keys
		}
		if entry.Name == "" || entry.APIKey == "" {
			fmt.Printf("%s", i18n.T("output.account.import.skipping_invalid", display.SanitizeControl(entry.Name))+"\n")
			skipped++
			continue
		}
		if !validAccountName(entry.Name) {
			fmt.Printf("%s", i18n.T("output.account.import.skipping_chars", display.SanitizeControl(entry.Name))+"\n")
			skipped++
			continue
		}

		accounts, _, err := cfg.FindProvider(providerID)
		if err != nil {
			fmt.Printf("%s", i18n.T("output.account.import.skipping_provider", display.SanitizeControl(entry.Name), display.SanitizeControl(providerID))+"\n")
			skipped++
			continue
		}
		if _, exists := accounts[entry.Name]; exists {
			fmt.Printf("%s", i18n.T("output.account.import.skipping_existing", display.SanitizeControl(providerID), display.SanitizeControl(entry.Name))+"\n")
			skipped++
			continue
		}

		if err := auth.StoreAPIKey("token-usage", providerID+"/"+entry.Name, entry.APIKey); err != nil {
			fmt.Printf("%s", i18n.T("output.account.import.skipping_storage", display.SanitizeControl(entry.Name), err)+"\n")
			skipped++
			continue
		}

		acc := config.Account{
			Source:    config.SourceManual,
			KeyID:     auth.ExtractKeyID(entry.APIKey),
			CreatedAt: timeNow(),
		}
		var restore func()
		if p, ok := cfg.Providers[providerID]; ok {
			before := clonePresetProvider(p)
			if p.Accounts == nil {
				p.Accounts = map[string]config.Account{}
			}
			p.Accounts[entry.Name] = acc
			if p.DefaultAccount == "" && !nativeLoginPreset(providerID) {
				p.DefaultAccount = entry.Name
			}
			cfg.Providers[providerID] = p
			restore = func() { cfg.Providers[providerID] = before }
		} else if c, ok := cfg.Custom[providerID]; ok {
			before := cloneCustomProvider(c)
			if c.Accounts == nil {
				c.Accounts = map[string]config.Account{}
			}
			c.Accounts[entry.Name] = acc
			if c.DefaultAccount == "" {
				c.DefaultAccount = entry.Name
			}
			cfg.Custom[providerID] = c
			restore = func() { cfg.Custom[providerID] = before }
		}
		if err := config.SaveConfig(cfg, cfgPath); err != nil {
			if restore != nil {
				restore()
			}
			_ = auth.DeleteAPIKey("token-usage", providerID+"/"+entry.Name)
			fmt.Printf("%s", i18n.T("output.account.import.skipping_config", display.SanitizeControl(entry.Name), err)+"\n")
			skipped++
			continue
		}
		fmt.Printf("%s", i18n.T("output.account.import.imported", providerID, display.SanitizeControl(entry.Name))+"\n")
		imported++
	}
	fmt.Printf("%s", i18n.T("output.account.import.complete", imported, skipped))
	return nil
}

func init() {
	importCmd.Flags().BoolVar(&localImportDryRun, "dry-run", false, "list detected local accounts without importing")
	importCmd.Flags().BoolVar(&localImportJSON, "json", false, "print detected local accounts as JSON")
	importCmd.Flags().BoolVar(&localImportWindows, "include-windows", false, "also scan Windows-side configs when running under WSL")
	rootCmd.AddCommand(exportCmd)
	rootCmd.AddCommand(importCmd)
}
