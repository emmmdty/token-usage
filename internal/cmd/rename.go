package cmd

import (
	"errors"
	"fmt"
	"strings"

	"github.com/emmmdty/token-usage/internal/auth"
	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/display"
	"github.com/emmmdty/token-usage/internal/i18n"
	"github.com/spf13/cobra"
)

var renameCmd = &cobra.Command{
	Use:   "rename [<provider>/<account>] [<new-name>]",
	Short: "Rename an account",
	Long: `Rename an account without touching its credential.

Imported local accounts are named after the source tool (for example
OpenCode) or a readable identity. Use this command to give them a name you
recognize. Managed Codex/agy snapshots can also be renamed. Run without
arguments to pick the account interactively; the provider's default account
follows a config-account rename.`,
	Args: cobra.RangeArgs(0, 2),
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
			ref, err = pickAccountRef(reader, cfg, i18n.T("prompt.account.select_rename"), refs)
		} else {
			ref, err = resolveUnifiedAccount(cfg, []string{args[0]})
		}
		if err != nil {
			return err
		}

		newName := ""
		if len(args) == 2 {
			newName = args[1]
		}
		newName = strings.TrimSpace(newName)
		if newName == "" {
			if !stdinIsTerminal() {
				return fmt.Errorf("%s", i18n.T("error.prompt.target_required", i18n.T("prompt.new_account_name")))
			}
			newName, err = promptInput(reader, i18n.T("prompt.new_account_name"))
			if err != nil {
				return err
			}
			newName = strings.TrimSpace(newName)
		}
		if !validAccountName(newName) {
			return fmt.Errorf("%s", i18n.T("error.account.name_invalid"))
		}

		if ref.Managed {
			if err := renameManagedAccount(cfg, ref, newName); err != nil {
				return err
			}
			fmt.Printf("%s", i18n.T("output.account.rename.renamed", display.SanitizeControl(display.MaskAccount(ref.Account)), display.SanitizeControl(display.MaskAccount(newName)), display.SanitizeControl(providerDisplayName(cfg, ref.ProviderID))))
			return nil
		}

		providerID, accountName := ref.ProviderID, ref.Account
		accounts, _, err := cfg.FindProvider(providerID)
		if err != nil {
			return err
		}
		if _, exists := accounts[newName]; exists {
			return fmt.Errorf("%s", i18n.T("error.account.already_exists", display.MaskAccount(newName), providerID))
		}
		oldAcc := accounts[accountName]
		// Empty source means a legacy manual key (the pre-source default).
		manual := oldAcc.Source == "" || oldAcc.Source == config.SourceManual
		newRef := providerID + "/" + newName
		var key string
		if manual {
			key, err = resolveStoredKey(providerID, accountName)
			if err != nil {
				return fmt.Errorf("%s", i18n.T("error.account.rename_read_key", err))
			}
			if err := auth.StoreAPIKey("token-usage", newRef, key); err != nil {
				return fmt.Errorf("%s", i18n.T("error.account.rename_store_key", err))
			}
		}
		cleanupNewKey := func() {
			if manual {
				_ = auth.DeleteAPIKey("token-usage", newRef)
			}
		}
		if err := renameAccount(cfg, providerID, accountName, newName); err != nil {
			cleanupNewKey()
			return err
		}
		if err := config.SaveConfig(cfg, cfgPath); err != nil {
			cleanupNewKey()
			return err
		}
		if manual {
			if err := auth.DeleteAPIKey("token-usage", providerID+"/"+accountName); err != nil {
				// Roll back the config rename so the account still matches
				// the old key that could not be deleted.
				if rbErr := renameAccount(cfg, providerID, newName, accountName); rbErr != nil {
					return fmt.Errorf("%s", i18n.T("error.rollback_failed", i18n.T("error.account.rename_delete_old_key", err), rbErr))
				}
				if saveErr := config.SaveConfig(cfg, cfgPath); saveErr != nil {
					return fmt.Errorf("%s", i18n.T("error.rollback_failed", i18n.T("error.account.rename_delete_old_key", err), saveErr))
				}
				cleanupNewKey()
				return fmt.Errorf("%s", i18n.T("error.account.rename_delete_old_key", err))
			}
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
	renameCmd.ValidArgsFunction = completeUnifiedAccountArgs(false)
	rootCmd.AddCommand(renameCmd)
}
