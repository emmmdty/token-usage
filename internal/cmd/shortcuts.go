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
	Long: `Add an account to a provider.

Run without arguments to choose a provider. Token Plan subscriptions are
listed first, then pay-as-you-go balances. Configured providers add another
account directly; a new template creates the provider and its first account
in one step.

This command adds a manually entered API key. Local credentials are read
only when --use-local is explicit (Antigravity is always CLI-only). Use
'token-usage import' for first-run/local discovery, or 'token-usage
provider <id>' to create a provider and scan only that provider's login.

Examples:
  token-usage add opencode work --key sk-...
  token-usage add kimi main --key <kimi-token-plan-key>
  token-usage add deepseek main --key <api-key>`,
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

Providers are grouped by billing model (Token Plan first, then
pay-as-you-go) and sorted alphabetically. Each line shows provider/account,
credential source, masked key id (manual accounts only), verification status,
and the last verified time. The arrow (->) marks the provider's default
account. Pass a provider to filter.`,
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
// suggested id is still free, grouped Token Plan first and then pay-as-you-go.
func pickAddTarget(cfg *config.Config, reader *bufio.Reader) (addTarget, error) {
	type choice struct {
		target   addTarget
		label    string
		mode     providerMode
		sortName string
	}

	choices := make([]choice, 0, len(cfg.Providers)+len(cfg.Custom)+len(customProviderTemplates)+1)
	for _, id := range configuredProviderIDs(cfg) {
		// Cloud Coding Plans are CLI-login providers; they are added via
		// `tu provider`, not the manual-key `tu add` flow.
		if id == "volcengine" || id == "bailian" {
			continue
		}
		choices = append(choices, choice{
			target:   addTarget{providerID: id},
			label:    configuredProviderLabel(cfg, id),
			mode:     providerModeOf(cfg, id),
			sortName: providerSortKey(cfg, id),
		})
	}
	for _, t := range availableTemplatesForAdd(cfg) {
		choices = append(choices, choice{
			target:   addTarget{tmpl: t, isTemplate: true},
			label:    templateLabel(t),
			mode:     t.Mode,
			sortName: t.SortKey(),
		})
	}
	choices = append(choices, choice{
		target:   addTarget{tmpl: providerTemplate{QueryType: "openai-compatible"}, isTemplate: true},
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

	idx, err := promptSelectSections(reader, i18n.T("prompt.provider_select"), sections)
	if err != nil {
		return addTarget{}, err
	}
	return choices[idx].target, nil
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

	if existingID, ok := findEquivalentProvider(cfg, tmpl); ok {
		fmt.Println("  " + i18n.T("output.provider.template_reused", existingID))
		return addCustomAccount(cfg, cfgPath, reader, existingID, accountName, acctOpencodeAuth)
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
		QueryType: tmpl.QueryType,
		BaseURL:   tmpl.BaseURL,
		Enabled:   true,
		Accounts:  map[string]config.Account{},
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
