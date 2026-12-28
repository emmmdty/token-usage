package cmd

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/emmmdty/token-usage/internal/agy"
	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/display"
	"github.com/emmmdty/token-usage/internal/i18n"
	"github.com/mattn/go-runewidth"
	"github.com/spf13/cobra"
)

var (
	agyLoginName string
	agyAdoptName string
	agyRemoveYes bool
)

var newAgyManager = func(cfg *config.Config) (*agy.Manager, error) {
	return agy.NewManager(cfg)
}

func loadAgyConfigAndManager() (*config.Config, *agy.Manager, error) {
	cfgPath, err := getConfigPath()
	if err != nil {
		return nil, nil, err
	}
	cfg, err := config.LoadConfig(cfgPath)
	if err != nil {
		return nil, nil, err
	}
	configureAuthFromConfig(cfg)
	mgr, err := newAgyManager(cfg)
	if err != nil {
		return nil, nil, err
	}
	return cfg, mgr, nil
}

func loadAgyManager() (*agy.Manager, error) {
	_, mgr, err := loadAgyConfigAndManager()
	return mgr, err
}

var agyCmd = &cobra.Command{
	Use:   "agy",
	Short: i18n.T("cmd.agy.short"),
	Long:  i18n.T("cmd.agy.long"),
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		filter := "antigravity"
		if account != "" {
			filter = "antigravity/" + account
		}
		return runQuotaOverview(filter, jsonOutput, outputFile)
	},
}

var agyLoginCmd = &cobra.Command{
	Use:   "login",
	Short: i18n.T("cmd.agy.login.short"),
	Long:  i18n.T("cmd.agy.login.long"),
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		if agyLoginName != "" && !validAccountName(agyLoginName) {
			return fmt.Errorf("%s", i18n.T("error.account.name_invalid"))
		}
		mgr, err := loadAgyManager()
		if err != nil {
			return err
		}
		mgr.Stdin = cmd.InOrStdin()
		if jsonOutput {
			mgr.Stdout = cmd.ErrOrStderr()
			mgr.Stderr = cmd.ErrOrStderr()
		} else {
			mgr.Stdout = cmd.OutOrStdout()
			mgr.Stderr = cmd.ErrOrStderr()
		}
		acct, err := mgr.Login(commandContext(cmd), agyLoginName)
		if err != nil {
			return err
		}
		if jsonOutput {
			return printJSON(map[string]interface{}{
				"name":    acct.Name,
				"account": display.MaskAccount(acct.Doc.DisplayIdentity()),
				"status":  "saved",
			})
		}
		var out strings.Builder
		fmt.Fprintf(&out, "%s\n", i18n.T("output.agy.login.success", acct.Name, display.MaskAccount(acct.Doc.DisplayIdentity())))
		fmt.Fprintf(&out, "%s\n", i18n.T("output.agy.login.hint_switch", acct.Name))
		return writeOutput(out.String())
	},
}

var agyListCmd = &cobra.Command{
	Use:     "list",
	Aliases: []string{"ls"},
	Short:   i18n.T("cmd.agy.list.short"),
	Long:    i18n.T("cmd.agy.list.long"),
	Args:    cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		mgr, err := loadAgyManager()
		if err != nil {
			return err
		}
		report, err := mgr.List()
		if err != nil {
			return err
		}
		for i := range report.Accounts {
			report.Accounts[i].DisplayID = display.MaskAccount(report.Accounts[i].DisplayID)
		}
		if jsonOutput {
			return printJSON(report)
		}
		return writeOutput(renderAgyList(report))
	},
}

var agyStatusCmd = &cobra.Command{
	Use:   "status",
	Short: i18n.T("cmd.agy.status.short"),
	Long:  i18n.T("cmd.agy.status.long"),
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		mgr, err := loadAgyManager()
		if err != nil {
			return err
		}
		rep := mgr.Status(commandContext(cmd))
		if jsonOutput {
			return printJSON(rep)
		}
		return writeOutput(renderAgyStatus(rep))
	},
}

var agyAdoptCmd = &cobra.Command{
	Use:   "adopt [path]",
	Short: i18n.T("cmd.agy.adopt.short"),
	Long:  i18n.T("cmd.agy.adopt.long"),
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		mgr, err := loadAgyManager()
		if err != nil {
			return err
		}
		path := ""
		if len(args) == 1 {
			path = args[0]
		} else {
			path, err = pickAgyAdoptPath(mgr)
			if err != nil {
				return err
			}
		}
		acct, err := mgr.Adopt(path, agyAdoptName)
		if err != nil {
			return err
		}
		if jsonOutput {
			return printJSON(map[string]interface{}{
				"name":    acct.Name,
				"account": display.MaskAccount(acct.Doc.DisplayIdentity()),
				"status":  "adopted",
			})
		}
		return writeOutput(i18n.T("output.agy.adopt.success", acct.Name, display.MaskAccount(acct.Doc.DisplayIdentity())) + "\n")
	},
}

var agySwitchCmd = &cobra.Command{
	Use:   "switch [name]",
	Short: i18n.T("cmd.agy.switch.short"),
	Long:  i18n.T("cmd.agy.switch.long"),
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, mgr, err := loadAgyConfigAndManager()
		if err != nil {
			return err
		}
		name := ""
		var pickedBrief *quotaBrief
		if len(args) == 1 {
			name = args[0]
		} else {
			var briefs map[string]quotaBrief
			if stdinIsTerminal() {
				briefs = managedAgyQuotaBriefs(cfg, mgr)
			}
			ref, err := pickManagedAgyRefWithQuota(mgr, i18n.T("prompt.agy.select_switch"), briefs)
			if err != nil {
				return err
			}
			name = ref.Account
			if briefs != nil {
				brief := briefs[ref.Account]
				pickedBrief = &brief
			}
		}
		res, err := mgr.Switch(commandContext(cmd), name)
		if err != nil {
			return err
		}
		res.Identity = display.MaskAccount(res.Identity)
		var brief quotaBrief
		if !res.TokenExpired {
			if pickedBrief != nil {
				brief = *pickedBrief
			} else {
				briefs := managedAgyQuotaBriefs(cfg, mgr, res.AccountName)
				brief = briefs[res.AccountName]
			}
		}
		var warnings []string
		if res.ServerRestartError != "" {
			warnings = append(warnings, i18n.T("output.agy.switch.server_restart_failed", res.ServerRestartError))
		}
		if res.Warning != "" {
			warnings = append(warnings, res.Warning)
		}
		if jsonOutput {
			if len(warnings) > 0 {
				res.Warning = strings.Join(warnings, "; ")
			}
			payload := struct {
				agy.SwitchResult
				Quota      string `json:"quota,omitempty"`
				QuotaError string `json:"quota_error,omitempty"`
			}{SwitchResult: res, Quota: brief.Summary}
			if !res.TokenExpired && brief.Summary == "" && brief.Err != nil {
				payload.QuotaError = shortQuotaError(brief.Err)
			}
			return printJSON(payload)
		}
		var out strings.Builder
		if !res.TokenExpired {
			if line := quotaBriefLine(brief); line != "" {
				fmt.Fprintf(&out, "%s\n", line)
			}
		}
		if res.AlreadyActive {
			fmt.Fprintf(&out, "%s\n", i18n.T("output.agy.switch.already_active", res.AccountName))
		} else {
			fmt.Fprintf(&out, "%s\n", i18n.T("output.agy.switch.success", res.AccountName, res.Identity))
			if res.SavedActive {
				fmt.Fprintf(&out, "%s\n", i18n.T("output.agy.switch.saved_active"))
			}
		}
		for _, w := range warnings {
			fmt.Fprintf(&out, "%s\n", i18n.T("output.agy.warning_prefix", w))
		}
		return writeOutput(out.String())
	},
}

var agyRemoveCmd = &cobra.Command{
	Use:     "remove [name]",
	Aliases: []string{"rm"},
	Short:   i18n.T("cmd.agy.remove.short"),
	Long:    i18n.T("cmd.agy.remove.long"),
	Args:    cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		mgr, err := loadAgyManager()
		if err != nil {
			return err
		}
		name := ""
		if len(args) == 1 {
			name = args[0]
		} else {
			ref, err := pickManagedAgyRef(mgr, i18n.T("prompt.agy.select_remove"))
			if err != nil {
				return err
			}
			name = ref.Account
		}
		if _, err := mgr.Store.FindAccount(name); err != nil {
			return err
		}
		ok, err := confirmDestructive(newStdinReader(), i18n.T("prompt.confirm.remove_managed", display.MaskAccount(name)), agyRemoveYes)
		if err != nil {
			return err
		}
		if !ok {
			printCanceled()
			return nil
		}
		removed, err := mgr.Remove(name)
		if err != nil {
			return err
		}
		if jsonOutput {
			return printJSON(map[string]interface{}{
				"name":   removed.Name,
				"status": "removed",
			})
		}
		return writeOutput(i18n.T("output.agy.remove.success", removed.Name) + "\n")
	},
}

func agyServerLabel(state agy.ServerState) string {
	switch state {
	case agy.ServerRunning:
		return i18n.T("output.agy.server.running")
	case agy.ServerStopped:
		return i18n.T("output.agy.server.stopped")
	case agy.ServerUnsupported:
		return i18n.T("output.agy.server.unsupported")
	default:
		return i18n.T("output.agy.server.unknown")
	}
}

func renderAgyList(report agy.ListReport) string {
	if len(report.Accounts) == 0 {
		return i18n.T("output.agy.list.empty") + "\n"
	}
	headers := []string{
		"",
		i18n.T("output.agy.list.name"),
		i18n.T("output.agy.list.kind"),
		i18n.T("output.agy.list.account"),
		i18n.T("output.agy.list.status"),
		i18n.T("output.agy.list.path"),
	}
	rows := make([][]string, 0, len(report.Accounts)+1)
	rows = append(rows, headers)
	for _, e := range report.Accounts {
		mark := ""
		if e.Active {
			mark = "*"
		}
		rows = append(rows, []string{
			mark,
			display.SanitizeControl(e.Name),
			i18n.T("output.agy.kind." + e.Kind),
			display.SanitizeControl(e.DisplayID),
			display.SanitizeControl(e.Status),
			display.SanitizeControl(e.Path),
		})
	}
	widths := make([]int, len(headers))
	for _, row := range rows {
		for i, cell := range row {
			if w := runewidth.StringWidth(cell); w > widths[i] {
				widths[i] = w
			}
		}
	}
	var out strings.Builder
	out.WriteString("\n")
	for ri, row := range rows {
		out.WriteString("  ")
		for i, cell := range row {
			out.WriteString(cell)
			if i < len(row)-1 {
				out.WriteString(strings.Repeat(" ", widths[i]-runewidth.StringWidth(cell)+2))
			}
		}
		out.WriteString("\n")
		if ri == 0 {
			out.WriteString("\n")
		}
	}
	for _, e := range report.Accounts {
		if e.Conflict && len(e.ConflictPaths) > 0 {
			fmt.Fprintf(&out, "\n  %s\n", display.SanitizeControl(i18n.T("output.agy.list.conflict", e.Name, strings.Join(e.ConflictPaths, ", "))))
		}
	}
	for _, note := range report.Notes {
		fmt.Fprintf(&out, "  %s\n", i18n.T("output.agy.note_prefix", display.SanitizeControl(note)))
	}
	return out.String()
}

func renderAgyStatus(rep agy.StatusReport) string {
	var out strings.Builder
	out.WriteString("\n")
	fmt.Fprintf(&out, "  %s: %s\n", i18n.T("output.agy.status.active_path"), display.SanitizeControl(rep.ActivePath))
	if rep.ActiveExists {
		fmt.Fprintf(&out, "  %s: %s (%s)\n", i18n.T("output.agy.status.active_account"), display.SanitizeControl(rep.ActiveAccount), display.SanitizeControl(rep.ActiveStatus))
	} else {
		fmt.Fprintf(&out, "  %s: %s\n", i18n.T("output.agy.status.active_account"), display.SanitizeControl(rep.ActiveStatus))
		if rep.ActiveError != "" {
			fmt.Fprintf(&out, "  %s: %s\n", i18n.T("output.agy.status.error"), display.SanitizeControl(rep.ActiveError))
		}
	}
	fmt.Fprintf(&out, "  %s: %s\n", i18n.T("output.agy.status.store"), display.SanitizeControl(rep.StoreRoot))
	fmt.Fprintf(&out, "  %s: %d\n", i18n.T("output.agy.status.managed"), rep.ManagedCount)
	fmt.Fprintf(&out, "  %s: %s\n", i18n.T("output.agy.status.server"), agyServerLabel(rep.Server))
	fmt.Fprintf(&out, "  %s: %d (%s: %d)\n", i18n.T("output.agy.status.discovered"), rep.DiscoveryCount, i18n.T("output.agy.status.conflicts"), rep.ConflictCount)
	sort.Strings(rep.Warnings)
	for _, w := range rep.Warnings {
		fmt.Fprintf(&out, "  %s\n", i18n.T("output.agy.warning_prefix", display.SanitizeControl(w)))
	}
	return out.String()
}

func managedAgyRefs(mgr *agy.Manager) []accountRef {
	report, err := mgr.List()
	if err != nil {
		return nil
	}
	var refs []accountRef
	for _, e := range report.Accounts {
		if e.Kind != "managed" {
			continue
		}
		refs = append(refs, accountRef{
			ProviderID:      "antigravity",
			Account:         e.Name,
			Identity:        display.MaskAccount(e.DisplayID),
			Source:          i18n.T("output.account.list.source_managed"),
			Status:          tokenStatusLabel(e.Status),
			Active:          e.Active,
			Managed:         true,
			ManagedProvider: "agy",
			Path:            e.Path,
		})
	}
	return refs
}

func pickManagedAgyRef(mgr *agy.Manager, title string) (accountRef, error) {
	return pickManagedAgyRefWithQuota(mgr, title, nil)
}

func pickManagedAgyRefWithQuota(mgr *agy.Manager, title string, briefs map[string]quotaBrief) (accountRef, error) {
	refs := managedAgyRefs(mgr)
	if len(refs) == 0 {
		return accountRef{}, errors.New(i18n.T("error.agy.no_managed_accounts"))
	}
	labels := make([]string, len(refs))
	for i, r := range refs {
		if briefs == nil {
			labels[i] = agyRefLabel(r)
		} else {
			labels[i] = agyRefLabelWithQuota(r, quotaBriefMeta(briefs, r.Account))
		}
	}
	if !stdinIsTerminal() {
		return accountRef{}, nonInteractiveTargetError(labels)
	}
	idx, err := promptSelect(newStdinReader(), title, labels)
	if err != nil {
		return accountRef{}, err
	}
	return refs[idx], nil
}

func agyRefLabel(r accountRef) string {
	return agyRefLabelWithQuota(r, "")
}

func agyRefLabelWithQuota(r accountRef, quota string) string {
	return managedPickerLabel(r, quota)
}

func pickAgyAdoptPath(mgr *agy.Manager) (string, error) {
	type candidate struct {
		path     string
		identity string
		active   bool
		conflict bool
	}
	discovered, _ := mgr.DiscoverAccounts()
	cands := make([]candidate, 0, len(discovered)+1)
	seen := map[string]bool{}
	for _, da := range discovered {
		cands = append(cands, candidate{
			path:     da.Path,
			identity: display.MaskAccount(da.Doc.DisplayIdentity()),
			conflict: da.Conflict,
		})
		seen[da.Path] = true
	}
	if _, doc, path, err := mgr.ReadActive(); err == nil && path != "" && !seen[path] {
		cands = append(cands, candidate{
			path:     path,
			identity: display.MaskAccount(doc.DisplayIdentity()),
			active:   true,
		})
	}
	if len(cands) == 0 {
		return "", errors.New(i18n.T("error.agy.no_adopt_candidates"))
	}
	labels := make([]string, len(cands))
	for i, c := range cands {
		label := display.SanitizeControl(c.path)
		if c.identity != "" {
			label += " · " + display.SanitizeControl(c.identity)
		}
		if c.active {
			label += " [" + i18n.T("output.import.active") + "]"
		}
		if c.conflict {
			label += " [" + i18n.T("output.account.list.conflict") + "]"
		}
		labels[i] = label
	}
	if !stdinIsTerminal() {
		return "", nonInteractiveTargetError(labels)
	}
	idx, err := promptSelect(newStdinReader(), i18n.T("prompt.agy.select_adopt"), labels)
	if err != nil {
		return "", err
	}
	return cands[idx].path, nil
}

func init() {
	agyLoginCmd.Flags().StringVar(&agyLoginName, "name", "", i18n.T("flag.name"))
	agyAdoptCmd.Flags().StringVar(&agyAdoptName, "name", "", i18n.T("flag.name"))
	agyRemoveCmd.Flags().BoolVar(&agyRemoveYes, "yes", false, i18n.T("flag.yes"))
	agySwitchCmd.ValidArgsFunction = completeManagedAccountNames("antigravity")
	agyRemoveCmd.ValidArgsFunction = completeManagedAccountNames("antigravity")
	agyCmd.AddCommand(agyLoginCmd)
	agyCmd.AddCommand(agyListCmd)
	agyCmd.AddCommand(agyStatusCmd)
	agyCmd.AddCommand(agyAdoptCmd)
	agyCmd.AddCommand(agySwitchCmd)
	agyCmd.AddCommand(agyRemoveCmd)
	rootCmd.AddCommand(agyCmd)
}
