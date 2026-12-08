package cmd

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/i18n"
	"github.com/spf13/cobra"
)

// Top-level, action-first account commands.

var addCmd = &cobra.Command{
	Use:     "add [provider] [account]",
	Aliases: []string{"a"},
	Short:   "Add an account to an existing provider",
	Long: `Add an account to an existing provider.

Run without arguments to pick a provider that already has accounts. To create
a new provider (including the built-in templates), use
'token-usage provider add' first.

Presets detect local logins (Claude Code, Codex, opencode auth.json,
Antigravity CLI, Volcano Engine) and offer to reuse them.

Examples:
  token-usage add claude --use-local
  token-usage add opencode work --key sk-...
  token-usage add volcengine --plan coding --use-local
  token-usage add antigravity --use-local`,
	Args: cobra.MaximumNArgs(2),
	RunE: runAdd,
}

var rmCmd = &cobra.Command{
	Use:     "rm [provider] [account]",
	Aliases: []string{"remove"},
	Short:   "Remove an account",
	Long: `Remove an account and its stored API key.

Accepted argument forms:
  token-usage rm <provider> <account>
  token-usage rm <provider>/<account>
  token-usage rm <account>       # only when the name is unique
  token-usage rm                 # pick interactively

A custom provider is removed automatically once its last account is gone.`,
	Args: cobra.MaximumNArgs(2),
	RunE: runAccountRemove,
}

var lsCmd = &cobra.Command{
	Use:     "ls [provider]",
	Aliases: []string{"list"},
	Short:   "List accounts grouped by provider",
	Long: `List accounts grouped by provider.

Each line shows provider/account, credential source, masked key id (manual
accounts only), verification status, and the last verified time. The arrow
(->) marks the provider's default account. Pass a provider to filter.`,
	Args: cobra.MaximumNArgs(1),
	RunE: runAccountList,
}

// runAdd implements the add command.
func runAdd(cmd *cobra.Command, args []string) error {
	providerID := acctProvider
	accountName := ""
	if len(args) > 0 {
		providerID = args[0]
	}
	if len(args) > 1 {
		accountName = args[1]
	}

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
	if providerID == "" {
		target, err := pickAddTarget(cfg, reader)
		if err != nil {
			return err
		}
		if target.isTemplate {
			return addTemplateAccount(cfg, cfgPath, reader, target.tmpl, accountName)
		}
		providerID = target.providerID
	} else if _, _, err := cfg.FindProvider(providerID); err != nil {
		if t, ok := findTemplateByID(providerID); ok {
			return addTemplateAccount(cfg, cfgPath, reader, t, accountName)
		}
		return fmt.Errorf("%s", i18n.T("error.provider.not_found_add_hint", providerID, providerID))
	}
	return addToProvider(cfg, cfgPath, reader, providerID, accountName)
}

type addTarget struct {
	providerID string
	tmpl       providerTemplate
	isTemplate bool
}

// pickAddTarget lists configured providers plus built-in templates whose
// suggested id is still free, and a manual OpenAI-compatible option.
func pickAddTarget(cfg *config.Config, reader *bufio.Reader) (addTarget, error) {
	var existing []string
	for id := range cfg.Providers {
		existing = append(existing, id)
	}
	for id := range cfg.Custom {
		existing = append(existing, id)
	}
	sort.Strings(existing)

	templates := availableTemplatesForAdd(cfg)
	options := make([]string, 0, len(existing)+len(templates)+1)
	for _, id := range existing {
		options = append(options, providerLabel(cfg, id))
	}
	for _, t := range templates {
		options = append(options, templateLabel(t))
	}
	options = append(options, customBaseURLOption())

	idx, err := promptSelect(reader, i18n.T("prompt.provider_select"), options)
	if err != nil {
		return addTarget{}, err
	}
	if idx < len(existing) {
		return addTarget{providerID: existing[idx]}, nil
	}
	idx -= len(existing)
	if idx < len(templates) {
		return addTarget{tmpl: templates[idx], isTemplate: true}, nil
	}
	return addTarget{
		tmpl:       providerTemplate{QueryType: "openai-compatible"},
		isTemplate: true,
	}, nil
}

// addTemplateAccount creates a provider from a template and adds its first
// account in one flow.
func addTemplateAccount(cfg *config.Config, cfgPath string, reader *bufio.Reader, tmpl providerTemplate, accountName string) error {
	if tmpl.BaseURL == "" {
		v, err := promptInput(reader, i18n.T("prompt.base_url"))
		if err != nil {
			return err
		}
		tmpl.BaseURL = strings.TrimSuffix(v, "/")
	}

	name := tmpl.ID
	if name == "" {
		var err error
		name, err = promptProviderID(reader, "")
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

	if accountName == "" {
		var err error
		accountName, err = promptInputDefault(reader, i18n.T("prompt.account_name_default", "main"), "main")
		if err != nil {
			return err
		}
	}

	cfg.Custom[name] = config.CustomProvider{
		QueryType:   tmpl.QueryType,
		BaseURL:     tmpl.BaseURL,
		DisplayName: tmpl.DisplayName,
		Enabled:     true,
		Accounts:    map[string]config.Account{},
	}
	return addCustomAccount(cfg, cfgPath, reader, name, accountName, acctOpencodeAuth)
}

// addToProvider adds an account to an existing preset or custom provider.
func addToProvider(cfg *config.Config, cfgPath string, reader *bufio.Reader, providerID, accountName string) error {
	if acctOpencodeAuth != "" && !isCustom(cfg, providerID) {
		return errors.New(i18n.T("error.account.opencode_auth_custom_only"))
	}
	if isCustom(cfg, providerID) {
		return addCustomAccount(cfg, cfgPath, reader, providerID, accountName, acctOpencodeAuth)
	}
	return addPresetProvider(cfg, cfgPath, reader, providerID, addOpts{
		name:     accountName,
		apiKey:   acctKey,
		useLocal: acctUseLocal,
		plan:     acctPlan,
		profile:  acctProfile,
		localRef: acctLocalRef,
		home:     acctHome,
	})
}

func init() {
	addCmd.Flags().StringVarP(&acctProvider, "provider", "p", "", "target provider")
	addCmd.Flags().StringVar(&acctKey, "key", "", "API key (prompts interactively when omitted)")
	addCmd.Flags().BoolVar(&acctUseLocal, "use-local", false, "reuse the locally detected account")
	addCmd.Flags().StringVar(&acctPlan, "plan", "", "volcengine plan (coding|agent)")
	addCmd.Flags().StringVar(&acctProfile, "profile", "", "volcengine arkcli profile (multi-account)")
	addCmd.Flags().StringVar(&acctLocalRef, "opencode-provider", "", "volcengine: opencode.json provider entry to read the key from (multi-account)")
	addCmd.Flags().StringVar(&acctHome, "arkcli-home", "", "volcengine: alternate arkcli HOME directory holding a separate login (multi-account)")
	addCmd.Flags().StringVar(&acctOpencodeAuth, "from-opencode", "", "custom: read the key from opencode auth.json (entry id, e.g. minimax-cn)")

	lsCmd.Flags().StringVarP(&acctProvider, "provider", "p", "", "filter by provider")

	rootCmd.AddCommand(addCmd)
	rootCmd.AddCommand(rmCmd)
	rootCmd.AddCommand(lsCmd)
}
