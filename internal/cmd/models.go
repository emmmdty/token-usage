package cmd

import (
	"fmt"
	"sort"
	"strings"

	"errors"
	"github.com/emmmdty/token-usage/internal/client"
	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/i18n"
	"github.com/spf13/cobra"
)

var modelsCmd = &cobra.Command{
	Use:     "models [account]",
	Aliases: []string{"m"},
	Short:   "List available models (opencode provider)",
	Long: `List the models available for an OpenCode Go plan.

The optional argument is an opencode account name (or provider/account);
it defaults to the alphabetically first opencode account.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		accountName := account
		if len(args) > 0 {
			accountName = args[0]
		}
		apiKey, endpoint, err := getAPIKeyForCommand(accountName)
		if err != nil {
			return err
		}

		c := client.NewClient(apiKey, endpoint)
		models, err := c.GetModels()
		if err != nil {
			return err
		}

		if jsonOutput {
			return printJSON(models)
		}

		if len(models) == 0 {
			return writeOutput("  " + i18n.T("output.models.none") + "\n")
		}

		var b strings.Builder
		b.WriteString(i18n.T("output.models.available") + "\n\n")
		for _, model := range models {
			fmt.Fprintf(&b, "    %-30s  %s\n", model.Name, model.ID)
		}
		return writeOutput(b.String())
	},
}

// getAPIKeyForCommand resolves an opencode account key. Accepts either the
// bare account name or "provider/account"; defaults to the first opencode
// account.
func getAPIKeyForCommand(accountName string) (key, endpoint string, err error) {
	configPath, err := getConfigPath()
	if err != nil {
		return "", "", err
	}

	cfg, err := config.LoadOrCreateConfig(configPath)
	if err != nil {
		return "", "", err
	}
	configureAuthFromConfig(cfg)

	endpoint = cfg.Providers["opencode"].Endpoint
	if accountName != "" {
		if idx := strings.Index(accountName, "/"); idx >= 0 {
			providerID, acct := accountName[:idx], accountName[idx+1:]
			if providerID != "opencode" {
				return "", "", fmt.Errorf("%s", i18n.T("error.models.opencode_only", providerID))
			}
			key, err = resolveAccountKey(cfg, providerID, acct)
			return key, endpoint, err
		}
		key, err = resolveAccountKey(cfg, "opencode", accountName)
		return key, endpoint, err
	}

	var names []string
	for _, pa := range cfg.AllAccounts() {
		if pa.ProviderID == "opencode" {
			names = append(names, pa.Account)
		}
	}
	if len(names) == 0 {
		return "", "", errors.New(i18n.T("error.account.no_opencode_accounts"))
	}
	sort.Strings(names)

	key, err = resolveAccountKey(cfg, "opencode", names[0])
	return key, endpoint, err
}

// resolveAccountKey returns the plain API key for a provider/account,
// following the same local-vs-manual rules as quota queries.
func resolveAccountKey(cfg *config.Config, providerID, account string) (string, error) {
	if c, ok := cfg.Custom[providerID]; ok {
		acc := c.Accounts[account]
		if acc.Source == config.SourceLocal && acc.OpencodeAuth != "" {
			return opencodeAuthKey(acc.OpencodeAuth)
		}
		return resolveStoredKey(providerID, account)
	}
	p, ok := cfg.Providers[providerID]
	if !ok {
		return "", fmt.Errorf("%s", i18n.T("error.provider.not_found", providerID))
	}
	acc := p.Accounts[account]
	if acc.Source == config.SourceLocal {
		if providerID != "opencode" {
			return "", fmt.Errorf("%s", i18n.T("error.models.no_plain_key", providerID))
		}
		id := acc.OpencodeAuth
		if id == "" {
			id = "opencode-go"
		}
		return opencodeAuthKey(id)
	}
	return resolveStoredKey(providerID, account)
}

func init() {
	rootCmd.AddCommand(modelsCmd)
}
