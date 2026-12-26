package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/emmmdty/token-usage/internal/codex"
	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/display"
	"github.com/emmmdty/token-usage/internal/i18n"
	"github.com/mattn/go-runewidth"
	"github.com/spf13/cobra"
)

var (
	codexLoginName       string
	codexLoginDevice     bool
	codexAdoptName       string
	codexSwitchStopProcs bool
	codexSwitchYes       bool
	codexRemoveYes       bool
)

// newCodexManager is a test seam for command wiring.
var newCodexManager = func(cfg *config.Config) (*codex.Manager, error) {
	return codex.NewManager(cfg)
}

func loadCodexConfigAndManager() (*config.Config, *codex.Manager, error) {
	cfgPath, err := getConfigPath()
	if err != nil {
		return nil, nil, err
	}
	cfg, err := config.LoadConfig(cfgPath)
	if err != nil {
		return nil, nil, err
	}
	configureAuthFromConfig(cfg)
	mgr, err := newCodexManager(cfg)
	if err != nil {
		return nil, nil, err
	}
	return cfg, mgr, nil
}

func loadCodexManager() (*codex.Manager, error) {
	_, mgr, err := loadCodexConfigAndManager()
	return mgr, err
}

func commandContext(cmd *cobra.Command) context.Context {
	if cmd != nil && cmd.Context() != nil {
		return cmd.Context()
	}
	return context.Background()
}

var codexCmd = &cobra.Command{
	Use:   "codex",
	Short: "Show Codex quota or manage Codex accounts",
	Long: `Show Codex quota, or manage official Codex account authorizations.

Without a subcommand this behaves like the 'token-usage codex' quota filter.
Subcommands manage Codex logins without ever refreshing tokens: login uses
the official 'codex login' in an isolated CODEX_HOME, and switch atomically
replaces $CODEX_HOME/auth.json after stopping the official daemon and
checking that no Codex session is running.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		filter := "codex"
		if account != "" {
			filter = "codex/" + account
		}
		return runQuotaOverview(filter, jsonOutput, outputFile)
	},
}

var codexLoginCmd = &cobra.Command{
	Use:   "login",
	Short: "Sign in with official Codex login and save the account",
	Long: `Run the official 'codex login' in an isolated temporary CODEX_HOME and
store the resulting auth file as a TU-managed account. The active
$CODEX_HOME/auth.json is not modified; use 'token-usage codex switch <name>'
afterwards. TU never calls OAuth refresh endpoints.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		mgr, err := loadCodexManager()
		if err != nil {
			return err
		}
		if jsonOutput {
			mgr.Stdout = cmd.ErrOrStderr()
			mgr.Stderr = cmd.ErrOrStderr()
		} else {
			mgr.Stdout = cmd.OutOrStdout()
			mgr.Stderr = cmd.ErrOrStderr()
		}
		acct, err := mgr.Login(commandContext(cmd), codexLoginName, codexLoginDevice)
		if err != nil {
			return err
		}
		if jsonOutput {
			return printJSON(map[string]interface{}{
				"name":    acct.Name,
				"account": display.MaskAccount(acct.Doc.DisplayIdentity()),
				"plan":    acct.Doc.Plan,
				"status":  "saved",
			})
		}
		var out strings.Builder
		fmt.Fprintf(&out, "%s\n", i18n.T("output.codex.login.success", acct.Name, display.MaskAccount(acct.Doc.DisplayIdentity())))
		fmt.Fprintf(&out, "%s\n", i18n.T("output.codex.login.hint_switch", acct.Name))
		return writeOutput(out.String())
	},
}

var codexListCmd = &cobra.Command{
	Use:     "list",
	Aliases: []string{"ls"},
	Short:   "List active, managed and discovered Codex accounts",
	Long: `List Codex accounts from three sources: the active $CODEX_HOME/auth.json,
TU-managed snapshots created by 'codex login' or 'codex adopt', and auth JSON
files discovered under CODEX_HOME and configured auth_dirs. Discovery reads
files by content (not extension), skips symlinks, and never modifies files.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		mgr, err := loadCodexManager()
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
		return writeOutput(renderCodexList(report))
	},
}

var codexStatusCmd = &cobra.Command{
	Use:   "status",
	Short: "Show Codex account, daemon and process status",
	Long: `Show the active Codex auth file, managed account count, app-server daemon
state, running Codex processes, and discovered auth files. This command is
read-only and does not contact any network service.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		mgr, err := loadCodexManager()
		if err != nil {
			return err
		}
		rep := mgr.Status(commandContext(cmd))
		if jsonOutput {
			return printJSON(rep)
		}
		return writeOutput(renderCodexStatus(rep))
	},
}

var codexAdoptCmd = &cobra.Command{
	Use:   "adopt [path]",
	Short: "Copy an existing auth file into TU-managed storage",
	Long: `Validate an existing Codex auth file and copy its raw bytes into the
TU-managed account store so it can be queried and switched to later. The
source file is only read, never modified or removed. Run with no path to
pick from discovered auth files interactively.`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		mgr, err := loadCodexManager()
		if err != nil {
			return err
		}
		path := ""
		if len(args) == 1 {
			path = args[0]
		} else {
			path, err = pickCodexAdoptPath(mgr)
			if err != nil {
				return err
			}
		}
		acct, err := mgr.Adopt(path, codexAdoptName)
		if err != nil {
			return err
		}
		if jsonOutput {
			return printJSON(map[string]interface{}{
				"name":    acct.Name,
				"account": display.MaskAccount(acct.Doc.DisplayIdentity()),
				"plan":    acct.Doc.Plan,
				"status":  "adopted",
			})
		}
		return writeOutput(i18n.T("output.codex.adopt.success", acct.Name, display.MaskAccount(acct.Doc.DisplayIdentity())) + "\n")
	},
}

var codexRemoveCmd = &cobra.Command{
	Use:     "remove [name]",
	Aliases: []string{"rm"},
	Short:   "Remove a TU-managed Codex account snapshot",
	Long: `Remove a managed Codex account snapshot from TU storage. The active
$CODEX_HOME/auth.json and any discovered source files are never modified.
Run with no name to choose interactively; non-interactive removal requires
--yes after the impact preview.`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		mgr, err := loadCodexManager()
		if err != nil {
			return err
		}
		name := ""
		if len(args) == 1 {
			name = args[0]
		} else {
			ref, err := pickManagedCodexRef(mgr, i18n.T("prompt.codex.select_remove"))
			if err != nil {
				return err
			}
			name = ref.Account
		}
		if _, err := mgr.Store.FindAccount(name); err != nil {
			return err
		}
		ok, err := confirmDestructive(newStdinReader(), i18n.T("prompt.confirm.remove_managed", display.MaskAccount(name)), codexRemoveYes)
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
		return writeOutput(i18n.T("output.codex.remove.success", removed.Name) + "\n")
	},
}

var codexSwitchCmd = &cobra.Command{
	Use:   "switch [name]",
	Short: "Switch the active Codex login to a managed account",
	Long: `Atomically replace the active Codex auth file with a TU-managed account.
Run with no name to pick a managed account interactively.

Before writing, TU saves the current active auth bytes into managed storage,
refuses to continue when a Codex process is running, and stops the local
app-server daemon when it is active (restarting it afterwards if it was
running before). OAuth tokens are copied as raw bytes and never refreshed.`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, mgr, err := loadCodexConfigAndManager()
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
				briefs = managedCodexQuotaBriefs(cfg, mgr)
			}
			ref, err := pickManagedCodexRefWithQuota(mgr, i18n.T("prompt.codex.select_switch"), briefs)
			if err != nil {
				return err
			}
			name = ref.Account
			if briefs != nil {
				brief := briefs[ref.Account]
				pickedBrief = &brief
			}
		}
		ctx := commandContext(cmd)
		res, err := mgr.Switch(ctx, name)
		if err != nil {
			var procErr *codex.ProcessesRunningError
			if errors.As(err, &procErr) && len(procErr.Processes) > 0 {
				if !jsonOutput {
					fmt.Fprintln(os.Stderr, err.Error())
					for _, p := range procErr.Processes {
						fmt.Fprintf(os.Stderr, "  PID %d  %s\n", p.PID, display.SanitizeControl(p.Command))
					}
				}
				shouldStop := false
				if codexSwitchStopProcs {
					ok, confirmErr := confirmDestructive(newStdinReader(), i18n.T("prompt.codex.stop_processes_switch", len(procErr.Processes), display.MaskAccount(name)), codexSwitchYes)
					if confirmErr != nil {
						return confirmErr
					}
					shouldStop = ok
				} else if !jsonOutput && stdinIsTerminal() {
					ok, confirmErr := confirmDestructive(newStdinReader(), i18n.T("prompt.codex.stop_processes_switch", len(procErr.Processes), display.MaskAccount(name)), false)
					if confirmErr != nil {
						return confirmErr
					}
					shouldStop = ok
				}
				if !shouldStop {
					return err
				}
				if _, stopErr := mgr.TerminateProcesses(ctx); stopErr != nil {
					return stopErr
				}
				res, err = mgr.Switch(ctx, name)
				if err != nil {
					return err
				}
			} else {
				return err
			}
		}
		res.Identity = display.MaskAccount(res.Identity)
		var brief quotaBrief
		if pickedBrief != nil {
			brief = *pickedBrief
		} else {
			briefs := managedCodexQuotaBriefs(cfg, mgr, res.AccountName)
			brief = briefs[res.AccountName]
		}
		var warnings []string
		if res.Warning != "" {
			warnings = append(warnings, res.Warning)
		}
		if res.DaemonRestartError != "" {
			warnings = append(warnings, i18n.T("output.codex.switch.daemon_restart_failed", res.DaemonRestartError))
		}
		if jsonOutput {
			if len(warnings) > 0 {
				res.Warning = strings.Join(warnings, "; ")
			}
			payload := struct {
				codex.SwitchResult
				Quota      string `json:"quota,omitempty"`
				QuotaError string `json:"quota_error,omitempty"`
			}{SwitchResult: res, Quota: brief.Summary}
			if brief.Summary == "" && brief.Err != nil {
				payload.QuotaError = shortQuotaError(brief.Err)
			}
			return printJSON(payload)
		}
		var out strings.Builder
		if line := quotaBriefLine(brief); line != "" {
			fmt.Fprintf(&out, "%s\n", line)
		}
		switch {
		case res.AlreadyActive:
			fmt.Fprintf(&out, "%s\n", i18n.T("output.codex.switch.already_active", res.AccountName))
		default:
			fmt.Fprintf(&out, "%s\n", i18n.T("output.codex.switch.success", res.AccountName, res.Identity))
			if res.SavedActive {
				fmt.Fprintf(&out, "%s\n", i18n.T("output.codex.switch.saved_active"))
			}
		}
		for _, w := range warnings {
			fmt.Fprintf(&out, "%s\n", i18n.T("output.codex.warning_prefix", w))
		}
		return writeOutput(out.String())
	},
}

func sanitizeCell(s string) string {
	return display.SanitizeControl(s)
}

func renderCodexList(report codex.ListReport) string {
	if len(report.Accounts) == 0 {
		return i18n.T("output.codex.list.empty") + "\n"
	}
	headers := []string{
		"",
		i18n.T("output.codex.list.name"),
		i18n.T("output.codex.list.kind"),
		i18n.T("output.codex.list.account"),
		i18n.T("output.codex.list.plan"),
		i18n.T("output.codex.list.status"),
		i18n.T("output.codex.list.path"),
	}
	rows := make([][]string, 0, len(report.Accounts)+1)
	rows = append(rows, headers)
	for _, e := range report.Accounts {
		mark := ""
		if e.Active {
			mark = "*"
		}
		kind := i18n.T("output.codex.kind." + e.Kind)
		rows = append(rows, []string{
			mark, sanitizeCell(e.Name), kind, sanitizeCell(e.DisplayID), sanitizeCell(e.Plan), sanitizeCell(e.Status), sanitizeCell(e.Path),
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
			fmt.Fprintf(&out, "\n  %s\n", sanitizeCell(i18n.T("output.codex.list.conflict", e.Name, strings.Join(e.ConflictPaths, ", "))))
		}
	}
	for _, note := range report.Notes {
		fmt.Fprintf(&out, "  %s\n", i18n.T("output.codex.note_prefix", sanitizeCell(note)))
	}
	return out.String()
}

func renderCodexStatus(rep codex.StatusReport) string {
	var out strings.Builder
	out.WriteString("\n")
	fmt.Fprintf(&out, "  %s: %s\n", i18n.T("output.codex.status.active_path"), sanitizeCell(rep.ActivePath))
	if rep.ActiveExists {
		fmt.Fprintf(&out, "  %s: %s (%s)\n", i18n.T("output.codex.status.active_account"), sanitizeCell(rep.ActiveAccount), sanitizeCell(rep.ActiveStatus))
		if rep.ActivePlan != "" {
			fmt.Fprintf(&out, "  %s: %s\n", i18n.T("output.codex.status.plan"), sanitizeCell(rep.ActivePlan))
		}
	} else {
		fmt.Fprintf(&out, "  %s: %s\n", i18n.T("output.codex.status.active_account"), sanitizeCell(rep.ActiveStatus))
		if rep.ActiveError != "" {
			fmt.Fprintf(&out, "  %s: %s\n", i18n.T("output.codex.status.error"), sanitizeCell(rep.ActiveError))
		}
	}
	fmt.Fprintf(&out, "  %s: %s\n", i18n.T("output.codex.status.store"), sanitizeCell(rep.StoreRoot))
	fmt.Fprintf(&out, "  %s: %d\n", i18n.T("output.codex.status.managed"), rep.ManagedCount)
	fmt.Fprintf(&out, "  %s: %s\n", i18n.T("output.codex.status.daemon"), localizedDaemonState(rep.Daemon))
	fmt.Fprintf(&out, "  %s: %d\n", i18n.T("output.codex.status.processes"), len(rep.Processes))
	sort.Slice(rep.Processes, func(i, j int) bool { return rep.Processes[i].PID < rep.Processes[j].PID })
	for _, p := range rep.Processes {
		fmt.Fprintf(&out, "    pid=%d %s\n", p.PID, sanitizeCell(p.Command))
	}
	fmt.Fprintf(&out, "  %s: %d (%s: %d)\n", i18n.T("output.codex.status.discovered"), rep.DiscoveryCount, i18n.T("output.codex.status.conflicts"), rep.ConflictCount)
	for _, w := range rep.Warnings {
		fmt.Fprintf(&out, "  %s\n", i18n.T("output.codex.warning_prefix", sanitizeCell(w)))
	}
	return out.String()
}

func managedCodexRefs(mgr *codex.Manager) []accountRef {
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
			ProviderID:      "codex",
			Account:         e.Name,
			Identity:        display.MaskAccount(e.DisplayID),
			Source:          i18n.T("output.account.list.source_managed"),
			Status:          tokenStatusLabel(e.Status),
			Active:          e.Active,
			Managed:         true,
			ManagedProvider: "codex",
			Path:            e.Path,
		})
	}
	return refs
}

func pickManagedCodexRef(mgr *codex.Manager, title string) (accountRef, error) {
	return pickManagedCodexRefWithQuota(mgr, title, nil)
}

func pickManagedCodexRefWithQuota(mgr *codex.Manager, title string, briefs map[string]quotaBrief) (accountRef, error) {
	refs := managedCodexRefs(mgr)
	if len(refs) == 0 {
		return accountRef{}, errors.New(i18n.T("error.codex.no_managed_accounts"))
	}
	labels := make([]string, len(refs))
	for i, r := range refs {
		if briefs == nil {
			labels[i] = codexRefLabel(r)
		} else {
			labels[i] = codexRefLabelWithQuota(r, quotaBriefMeta(briefs, r.Account))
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

func codexRefLabel(r accountRef) string {
	return codexRefLabelWithQuota(r, "")
}

func codexRefLabelWithQuota(r accountRef, quota string) string {
	return managedPickerLabel(r, quota)
}

func pickCodexAdoptPath(mgr *codex.Manager) (string, error) {
	disc := codex.Discover(mgr.ActivePath, mgr.ExtraDirs)
	if len(disc.Accounts) == 0 {
		return "", errors.New(i18n.T("error.codex.no_adopt_candidates"))
	}
	labels := make([]string, len(disc.Accounts))
	for i, da := range disc.Accounts {
		label := display.SanitizeControl(da.Path)
		if id := display.MaskAccount(da.Doc.DisplayIdentity()); id != "" {
			label += " · " + display.SanitizeControl(id)
		}
		if da.Active {
			label += " [" + i18n.T("output.import.active") + "]"
		}
		if da.Conflict {
			label += " [" + i18n.T("output.account.list.conflict") + "]"
		}
		labels[i] = label
	}
	if !stdinIsTerminal() {
		return "", nonInteractiveTargetError(labels)
	}
	idx, err := promptSelect(newStdinReader(), i18n.T("prompt.codex.select_adopt"), labels)
	if err != nil {
		return "", err
	}
	return disc.Accounts[idx].Path, nil
}

func init() {
	codexLoginCmd.Flags().StringVar(&codexLoginName, "name", "", i18n.T("flag.name"))
	codexLoginCmd.Flags().BoolVar(&codexLoginDevice, "device-auth", false, i18n.T("flag.device_auth"))
	codexAdoptCmd.Flags().StringVar(&codexAdoptName, "name", "", i18n.T("flag.name"))
	codexRemoveCmd.Flags().BoolVar(&codexRemoveYes, "yes", false, i18n.T("flag.yes"))
	codexSwitchCmd.Flags().BoolVar(&codexSwitchStopProcs, "stop-processes", false, "stop running Codex processes after confirmation before switching")
	codexSwitchCmd.Flags().BoolVar(&codexSwitchYes, "yes", false, "skip interactive confirmation (required when not a TTY)")
	codexSwitchCmd.ValidArgsFunction = completeManagedAccountNames("codex")
	codexRemoveCmd.ValidArgsFunction = completeManagedAccountNames("codex")

	codexCmd.AddCommand(codexLoginCmd)
	codexCmd.AddCommand(codexListCmd)
	codexCmd.AddCommand(codexStatusCmd)
	codexCmd.AddCommand(codexAdoptCmd)
	codexCmd.AddCommand(codexSwitchCmd)
	codexCmd.AddCommand(codexRemoveCmd)
	rootCmd.AddCommand(codexCmd)
}
