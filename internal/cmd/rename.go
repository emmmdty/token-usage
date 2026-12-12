package cmd

import (
	"fmt"
	"strings"

	"github.com/emmmdty/token-usage/internal/auth"
	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/display"
	"github.com/emmmdty/token-usage/internal/i18n"
	"github.com/spf13/cobra"
)

var renameCmd = &cobra.Command{
	Use:   "rename <provider>/<account> <new-name>",
	Short: "Rename an account",
	Long: `Rename an account without touching its credential.

Imported local accounts are named after the source tool (for example
OpenCode) or a readable identity. Use this command to give them a name you
recognize. The provider's default account follows the rename.`,
	Args: cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		cfgPath, err := getConfigPath()
		if err != nil {
			return err
		}
		cfg, err := config.LoadOrCreateConfig(cfgPath)
		if err != nil {
			return err
		}
		providerID, accountName, err := resolveProviderAccount(cfg, []string{args[0]})
		if err != nil {
			return err
		}
		newName := strings.TrimSpace(args[1])
		if newName == "" || strings.ContainsAny(newName, "/\n\x00:") {
			return fmt.Errorf("%s", i18n.T("error.account.name_invalid"))
		}
		accounts, _, err := cfg.FindProvider(providerID)
		if err != nil {
			return err
		}
		if _, exists := accounts[newName]; exists {
			return fmt.Errorf("%s", i18n.T("error.account.already_exists", display.MaskAccount(newName), providerID))
		}
		oldAcc := accounts[accountName]
		if err := renameAccount(cfg, providerID, accountName, newName); err != nil {
			return err
		}
		if oldAcc.Source == config.SourceManual {
			key, keyErr := auth.GetAPIKey("token-usage", providerID+"/"+accountName)
			if keyErr == nil {
				if storeErr := auth.StoreAPIKey("token-usage", providerID+"/"+newName, key); storeErr == nil {
					_ = auth.DeleteAPIKey("token-usage", providerID+"/"+accountName)
				}
			}
		}
		if err := config.SaveConfig(cfg, cfgPath); err != nil {
			return err
		}
		fmt.Printf("%s", i18n.T("output.account.rename.renamed", display.MaskAccount(accountName), display.MaskAccount(newName), providerDisplayName(cfg, providerID)))
		return nil
	},
}

func renameAccount(cfg *config.Config, providerID, oldName, newName string) error {
	if p, ok := cfg.Providers[providerID]; ok {
		acc, exists := p.Accounts[oldName]
		if !exists {
			return fmt.Errorf("%s", i18n.T("error.account.not_found", display.MaskAccount(oldName), providerID))
		}
		delete(p.Accounts, oldName)
		p.Accounts[newName] = acc
		if p.DefaultAccount == oldName {
			p.DefaultAccount = newName
		}
		cfg.Providers[providerID] = p
		return nil
	}
	c, ok := cfg.Custom[providerID]
	if !ok {
		return fmt.Errorf("%s", i18n.T("error.config.not_found", providerID))
	}
	acc, exists := c.Accounts[oldName]
	if !exists {
		return fmt.Errorf("%s", i18n.T("error.account.not_found", display.MaskAccount(oldName), providerID))
	}
	delete(c.Accounts, oldName)
	c.Accounts[newName] = acc
	if c.DefaultAccount == oldName {
		c.DefaultAccount = newName
	}
	cfg.Custom[providerID] = c
	return nil
}

func init() {
	rootCmd.AddCommand(renameCmd)
}
