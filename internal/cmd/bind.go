package cmd

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/emmmdty/token-usage/internal/agy"
	"github.com/emmmdty/token-usage/internal/codex"
	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/display"
	"github.com/emmmdty/token-usage/internal/i18n"
	"github.com/spf13/cobra"
)

var (
	bindDir      string
	bindProvider string
	bindShowAll  bool
)

var bindCmd = &cobra.Command{
	Use:   "bind",
	Short: "Bind project directories to preferred Codex or Antigravity accounts",
	Long: `Manage workspace-level account preferences for Codex and Antigravity.

Running 'token-usage bind' with no subcommand is read-only and shows the
binding matching the current directory (or all bindings with --all). Use
'bind set' to associate a directory with a managed account and 'bind apply'
(or alias 'use') to switch active logins to match the current workspace.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return runBindShow(bindDir, bindShowAll, jsonOutput)
	},
}

var bindSetCmd = &cobra.Command{
	Use:   "set <codex|antigravity> <account>",
	Short: "Bind a directory to a managed Codex or Antigravity account",
	Args:  cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		return runBindSet(args[0], args[1], bindDir)
	},
}

var bindApplyCmd = &cobra.Command{
	Use:     "apply",
	Aliases: []string{"use"},
	Short:   "Switch active accounts to match the current directory binding",
	Args:    cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return runBindApply(bindDir, bindProvider)
	},
}

var bindRmCmd = &cobra.Command{
	Use:     "rm",
	Aliases: []string{"remove", "unbind"},
	Short:   "Remove a workspace account binding",
	Args:    cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return runBindRemove(bindDir, bindProvider)
	},
}

func init() {
	bindCmd.Flags().StringVar(&bindDir, "dir", "", "target workspace directory (defaults to current directory)")
	bindCmd.Flags().BoolVar(&bindShowAll, "all", false, "list all configured workspace bindings")

	bindSetCmd.Flags().StringVar(&bindDir, "dir", "", "target workspace directory (defaults to current directory)")
	bindApplyCmd.Flags().StringVar(&bindDir, "dir", "", "target workspace directory (defaults to current directory)")
	bindApplyCmd.Flags().StringVar(&bindProvider, "provider", "", "limit to one provider (codex|antigravity)")
	bindRmCmd.Flags().StringVar(&bindDir, "dir", "", "target workspace directory (defaults to current directory)")
	bindRmCmd.Flags().StringVar(&bindProvider, "provider", "", "remove only one provider from the directory binding")

	bindCmd.AddCommand(bindSetCmd)
	bindCmd.AddCommand(bindApplyCmd)
	bindCmd.AddCommand(bindRmCmd)
	rootCmd.AddCommand(bindCmd)
}

func normalizeBindProvider(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "codex":
		return "codex", nil
	case "antigravity", "agy", "gemini":
		return "antigravity", nil
	default:
		return "", fmt.Errorf("%s", i18n.T("error.bind.unsupported_provider", raw))
	}
}

func resolveBindDir(dir string) (string, error) {
	if strings.TrimSpace(dir) == "" {
		wd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		dir = wd
	}
	return config.NormalizeWorkspacePath(dir), nil
}

func sameWorkspacePath(a, b string) bool {
	na := config.NormalizeWorkspacePath(a)
	nb := config.NormalizeWorkspacePath(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(na, nb)
	}
	return na == nb
}

func validateManagedAccountExists(cfg *config.Config, prov, account string) (string, error) {
	switch prov {
	case "codex":
		mgr, err := codex.NewManager(cfg)
		if err != nil {
			return "", err
		}
		stored, _, err := mgr.Store.ListAccounts()
		if err != nil {
			return "", err
		}
		for _, sa := range stored {
			if strings.EqualFold(sa.Name, account) {
				return sa.Name, nil
			}
		}
		return "", fmt.Errorf("%s", i18n.T("codex.error.account_not_found", account))
	case "antigravity":
		mgr, err := agy.NewManager(cfg)
		if err != nil {
			return "", err
		}
		stored, _, err := mgr.Store.ListAccounts()
		if err != nil {
			return "", err
		}
		for _, sa := range stored {
			if strings.EqualFold(sa.Name, account) {
				return sa.Name, nil
			}
		}
		return "", fmt.Errorf("%s", i18n.T("agy.error.account_not_found", account))
	default:
		return "", fmt.Errorf("%s", i18n.T("error.bind.unsupported_provider", prov))
	}
}

func runBindShow(dir string, showAll, asJSON bool) error {
	cfgPath, err := getConfigPath()
	if err != nil {
		return err
	}
	cfg, err := config.LoadConfig(cfgPath)
	if err != nil {
		return err
	}
	targetDir, err := resolveBindDir(dir)
	if err != nil {
		return err
	}

	matched, hasMatch := cfg.MatchWorkspaceBinding(targetDir)
	if asJSON {
		payload := struct {
			Dir      string                    `json:"dir"`
			Matched  *config.WorkspaceBinding  `json:"matched,omitempty"`
			Bindings []config.WorkspaceBinding `json:"bindings"`
		}{
			Dir:      targetDir,
			Matched:  matched,
			Bindings: cfg.WorkspaceBindings,
		}
		if payload.Bindings == nil {
			payload.Bindings = []config.WorkspaceBinding{}
		}
		return printJSON(payload)
	}

	var buf strings.Builder
	if showAll {
		if len(cfg.WorkspaceBindings) == 0 {
			buf.WriteString(i18n.T("output.bind.none_all") + "\n")
			return writeOutput(buf.String())
		}
		for _, wb := range cfg.WorkspaceBindings {
			buf.WriteString(formatWorkspaceBindingLine(wb) + "\n")
		}
		return writeOutput(buf.String())
	}

	if !hasMatch {
		buf.WriteString(i18n.T("output.bind.none_for_dir", targetDir) + "\n")
		return writeOutput(buf.String())
	}
	buf.WriteString(formatWorkspaceBindingLine(*matched) + "\n")
	return writeOutput(buf.String())
}

func formatWorkspaceBindingLine(wb config.WorkspaceBinding) string {
	keys := make([]string, 0, len(wb.Accounts))
	for k := range wb.Accounts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s=%s", k, display.MaskAccount(wb.Accounts[k])))
	}
	return fmt.Sprintf("%s -> %s", display.SanitizeControl(filepath.Clean(wb.Path)), strings.Join(parts, ", "))
}

func runBindSet(rawProvider, account, dir string) error {
	prov, err := normalizeBindProvider(rawProvider)
	if err != nil {
		return err
	}
	targetDir, err := resolveBindDir(dir)
	if err != nil {
		return err
	}
	cfgPath, err := getConfigPath()
	if err != nil {
		return err
	}
	cfg, err := config.LoadConfig(cfgPath)
	if err != nil {
		return err
	}
	canonicalName, err := validateManagedAccountExists(cfg, prov, account)
	if err != nil {
		return err
	}

	updated := false
	for i := range cfg.WorkspaceBindings {
		if sameWorkspacePath(cfg.WorkspaceBindings[i].Path, targetDir) {
			if cfg.WorkspaceBindings[i].Accounts == nil {
				cfg.WorkspaceBindings[i].Accounts = map[string]string{}
			}
			cfg.WorkspaceBindings[i].Accounts[prov] = canonicalName
			updated = true
			break
		}
	}
	if !updated {
		cfg.WorkspaceBindings = append(cfg.WorkspaceBindings, config.WorkspaceBinding{
			Path:     targetDir,
			Accounts: map[string]string{prov: canonicalName},
		})
	}
	if err := config.SaveConfig(cfg, cfgPath); err != nil {
		return err
	}
	return writeOutput(i18n.T("output.bind.saved", targetDir, prov, display.MaskAccount(canonicalName)) + "\n")
}

func runBindRemove(dir, rawProvider string) error {
	targetDir, err := resolveBindDir(dir)
	if err != nil {
		return err
	}
	var provFilter string
	if strings.TrimSpace(rawProvider) != "" {
		provFilter, err = normalizeBindProvider(rawProvider)
		if err != nil {
			return err
		}
	}
	cfgPath, err := getConfigPath()
	if err != nil {
		return err
	}
	cfg, err := config.LoadConfig(cfgPath)
	if err != nil {
		return err
	}

	out := make([]config.WorkspaceBinding, 0, len(cfg.WorkspaceBindings))
	removed := false
	for _, wb := range cfg.WorkspaceBindings {
		if !sameWorkspacePath(wb.Path, targetDir) {
			out = append(out, wb)
			continue
		}
		if provFilter == "" {
			removed = true
			continue
		}
		if _, ok := wb.Accounts[provFilter]; ok {
			delete(wb.Accounts, provFilter)
			removed = true
		}
		if len(wb.Accounts) > 0 {
			out = append(out, wb)
		}
	}
	if !removed {
		return fmt.Errorf("%s", i18n.T("output.bind.none_for_dir", targetDir))
	}
	cfg.WorkspaceBindings = out
	if err := config.SaveConfig(cfg, cfgPath); err != nil {
		return err
	}
	return writeOutput(i18n.T("output.bind.removed", targetDir) + "\n")
}

func runBindApply(dir, rawProvider string) error {
	targetDir, err := resolveBindDir(dir)
	if err != nil {
		return err
	}
	var provFilter string
	if strings.TrimSpace(rawProvider) != "" {
		provFilter, err = normalizeBindProvider(rawProvider)
		if err != nil {
			return err
		}
	}
	cfgPath, err := getConfigPath()
	if err != nil {
		return err
	}
	cfg, err := config.LoadConfig(cfgPath)
	if err != nil {
		return err
	}
	wb, ok := cfg.MatchWorkspaceBinding(targetDir)
	if !ok {
		return fmt.Errorf("%s", i18n.T("output.bind.none_for_dir", targetDir))
	}

	ctx := context.Background()
	keys := make([]string, 0, len(wb.Accounts))
	for k := range wb.Accounts {
		if provFilter != "" && k != provFilter {
			continue
		}
		keys = append(keys, k)
	}
	// Switch codex before antigravity so running-process refusals fail before
	// mutating antigravity's login, and preflight all account targets first.
	sort.Slice(keys, func(i, j int) bool {
		if keys[i] == "codex" && keys[j] != "codex" {
			return true
		}
		if keys[j] == "codex" && keys[i] != "codex" {
			return false
		}
		return keys[i] < keys[j]
	})
	if len(keys) == 0 {
		return fmt.Errorf("%s", i18n.T("output.bind.none_for_dir", targetDir))
	}
	for _, prov := range keys {
		if _, err := validateManagedAccountExists(cfg, prov, wb.Accounts[prov]); err != nil {
			return err
		}
	}

	var buf strings.Builder
	for _, prov := range keys {
		acct := wb.Accounts[prov]
		switch prov {
		case "codex":
			mgr, err := codex.NewManager(cfg)
			if err != nil {
				if buf.Len() > 0 {
					_ = writeOutput(buf.String())
				}
				return err
			}
			res, err := mgr.Switch(ctx, acct)
			if err != nil {
				if buf.Len() > 0 {
					_ = writeOutput(buf.String())
				}
				return err
			}
			if res.AlreadyActive {
				buf.WriteString(i18n.T("output.bind.already_active", prov, display.MaskAccount(res.AccountName)) + "\n")
			} else {
				buf.WriteString(i18n.T("output.bind.switched", prov, display.MaskAccount(res.AccountName)) + "\n")
			}
		case "antigravity":
			mgr, err := agy.NewManager(cfg)
			if err != nil {
				if buf.Len() > 0 {
					_ = writeOutput(buf.String())
				}
				return err
			}
			res, err := mgr.Switch(ctx, acct)
			if err != nil {
				if buf.Len() > 0 {
					_ = writeOutput(buf.String())
				}
				return err
			}
			if res.AlreadyActive {
				buf.WriteString(i18n.T("output.bind.already_active", prov, display.MaskAccount(res.AccountName)) + "\n")
			} else {
				buf.WriteString(i18n.T("output.bind.switched", prov, display.MaskAccount(res.AccountName)) + "\n")
			}
		}
	}
	return writeOutput(buf.String())
}
