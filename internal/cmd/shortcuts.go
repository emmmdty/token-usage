package cmd

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"sort"

	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/i18n"
	"github.com/spf13/cobra"
)

// Top-level, action-first account commands.

var addCmd = &cobra.Command{
	Use:     "add [provider] [account]",
	Aliases: []string{"a"},
	Short:   "Add an account (creates the provider when needed)",
	Long: `Add an account to a provider.

Run without arguments to pick an existing provider, or create a new custom
provider on the spot. Presets detect local logins (Claude Code, Codex,
opencode auth.json, Antigravity CLI, Volcano Engine) and offer to reuse them.

A custom provider created here is saved together with its first account,
after a live quota check. To define a provider without adding an account,
use 'token-usage provider add'.

Examples:
  token-usage add claude --use-local
  token-usage add opencode work --key sk-...
  token-usage add volcengine --plan coding --use-local
  token-usage add antigravity --use-local
  token-usage add my-glm main --query-type zai-glm \
      --base-url https://api.z.ai --key <api-key>`,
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
		providerID, err = pickProviderToAdd(cfg, reader)
		if err != nil {
			return err
		}
	}

	if _, _, err := cfg.FindProvider(providerID); err == nil {
		return addToProvider(cfg, cfgPath, reader, providerID, accountName)
	}

	// "custom" is a mode, not a provider id, when no such provider exists.
	if providerID == "custom" {
		providerID = ""
	}

	if providerID != "" {
		fmt.Printf("  "+i18n.T("output.provider.add.creating")+"\n", providerID)
	}

	return addCustomProvider(cfg, cfgPath, reader, addOpts{
		name:         providerID,
		accName:      accountName,
		apiKey:       acctKey,
		queryType:    addQueryType,
		baseURL:      addBaseURL,
		opencodeAuth: acctOpencodeAuth,
	})
}

// pickProviderToAdd lists configured providers plus a "new custom provider"
// entry.
func pickProviderToAdd(cfg *config.Config, reader *bufio.Reader) (string, error) {
	var known []string
	for _, pa := range cfg.AllAccounts() {
		known = appendUnique(known, pa.ProviderID)
	}
	for id := range cfg.Providers {
		known = appendUnique(known, id)
	}
	for id := range cfg.Custom {
		known = appendUnique(known, id)
	}
	sort.Strings(known)

	options := append([]string{}, known...)
	options = append(options, i18n.T("prompt.add.new_custom"))
	idx, err := promptSelect(reader, i18n.T("prompt.provider_select"), options)
	if err != nil {
		return "", err
	}
	if idx == len(options)-1 {
		return "custom", nil
	}
	return known[idx], nil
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
	addCmd.Flags().StringVar(&addQueryType, "query-type", "", "custom query implementation (zai-glm|kimi|minimax|deepseek|openai-compatible)")
	addCmd.Flags().StringVar(&addBaseURL, "base-url", "", "custom provider base URL")

	lsCmd.Flags().StringVarP(&acctProvider, "provider", "p", "", "filter by provider")

	rootCmd.AddCommand(addCmd)
	rootCmd.AddCommand(rmCmd)
	rootCmd.AddCommand(lsCmd)
}
