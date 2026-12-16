package cmd

import (
	"fmt"
	"strings"

	"github.com/emmmdty/token-usage/internal/codex"
	"github.com/emmmdty/token-usage/internal/i18n"
	"github.com/spf13/cobra"
)

var (
	codexUnscopeDryRun bool
	codexUnscopeYes    bool
	codexUnscopeAll    bool

	codexRestoreDryRun bool
	codexRestoreYes    bool
	codexRestoreAll    bool
	codexRestoreBackup string

	codexRepairDryRun bool
	codexRepairYes    bool
	codexRepairAll    bool
)

func prepareCodexSessionManager(cmd *cobra.Command) (*codex.Manager, error) {
	mgr, err := loadCodexManager()
	if err != nil {
		return nil, err
	}
	mgr.Stdin = cmd.InOrStdin()
	mgr.Stdout = cmd.OutOrStdout()
	mgr.Stderr = cmd.ErrOrStderr()
	return mgr, nil
}

var codexSessionsCmd = &cobra.Command{
	Use:   "sessions",
	Short: "Inspect and repair Codex session metadata",
	Long: `Inspect local Codex rollout/session metadata and safely repair legacy
account-scoping changes. Session writes are explicit, transactional, checked
against running Codex processes and daemons, and preserve first-line byte
length so paginated history SQLite offsets stay valid.`,
}

var codexSessionsStatusCmd = &cobra.Command{
	Use:   "status",
	Short: "Show Codex session sharing status and backup summary",
	Long: `Show a read-only overview of $CODEX_HOME/sessions: scoped and unscoped
rollout count, creator fields, legacy helper modifications, paginated history
projection risks, running Codex processes/daemon, cli_resume_account_check,
state_5.sqlite creator rows, TU session backups and old helper backups.
Compressed and archived sessions are reported as unsupported.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		mgr, err := prepareCodexSessionManager(cmd)
		if err != nil {
			return err
		}
		rep := mgr.SessionsStatus(commandContext(cmd))
		if jsonOutput {
			return printJSON(rep)
		}
		return writeOutput(renderCodexSessionsStatus(rep))
	},
}

var codexUnscopeCmd = &cobra.Command{
	Use:   "unscope [SESSION_ID...]",
	Short: "Make Codex sessions visible across accounts",
	Long: `Remove account_scoped, creator_user_id and creator_account_id from
Codex rollout first lines and clear matching state_5.sqlite creator columns so
sessions can be resumed under another signed-in account.

This is local client-side filtering, not server authorization: cross-account
session content will be sent to the current account's API. The command shows a
preview first, requires --yes in non-interactive use, stops the official daemon
and refuses when any Codex process is running. Every modified file is backed up
in TU storage and keeps its original first-line byte length. Use --dry-run to
preview without writing anything.`,
	Args: cobra.ArbitraryArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		mgr, err := prepareCodexSessionManager(cmd)
		if err != nil {
			return err
		}
		res, err := mgr.UnscopeSessions(commandContext(cmd), codex.SessionOptions{
			DryRun:   codexUnscopeDryRun,
			Yes:      codexUnscopeYes,
			All:      codexUnscopeAll,
			Sessions: args,
		})
		if err != nil {
			return err
		}
		if jsonOutput {
			return printJSON(res)
		}
		return writeOutput(renderCodexSessionResult(res))
	},
}

var codexRestoreCmd = &cobra.Command{
	Use:   "restore [SESSION_ID...]",
	Short: "Restore Codex sessions from TU versioned backups",
	Long: `Restore original rollout first lines (and state_5.sqlite creator rows)
from TU's own versioned session backups under ~/.config/token-usage/codex.

Only files whose current first line exactly matches the TU-written expected
checksum are restored; files changed by an official revert, fork, migration or
compression are skipped and reported as conflicts. Paths are re-resolved by
thread ID when a rollout moved. Use --backup ID to target one backup, --dry-run
to preview, and --yes for non-interactive execution.`,
	Args: cobra.ArbitraryArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		if cmd.Flags().Changed("backup") && strings.TrimSpace(codexRestoreBackup) == "" {
			return fmt.Errorf("%s", i18n.T("codex.error.backup_id_empty"))
		}
		mgr, err := prepareCodexSessionManager(cmd)
		if err != nil {
			return err
		}
		res, err := mgr.RestoreSessions(commandContext(cmd), codex.SessionOptions{
			DryRun:   codexRestoreDryRun,
			Yes:      codexRestoreYes,
			All:      codexRestoreAll,
			Sessions: args,
			BackupID: codexRestoreBackup,
		})
		if err != nil {
			return err
		}
		if jsonOutput {
			return printJSON(res)
		}
		return writeOutput(renderCodexSessionResult(res))
	},
}

var codexSessionsRepairCmd = &cobra.Command{
	Use:   "repair [SESSION_ID...]",
	Short: "Safely repair sessions changed by the legacy helper",
	Long: `Audit rollout files touched by old codex-account/unscope helpers
(explicit account_scoped=false and/or creator fields) and safely clean their
metadata while keeping each current first-line byte length unchanged. This
avoids shortening first lines and breaking thread_history_1.sqlite offsets.

The old ~/.codex/accounts/unscope-backup.jsonl is never trusted or restored
directly. A dry-run is available, writes require explicit confirmation (--yes
when non-interactive), and every file is backed up in TU storage first.`,
	Args: cobra.ArbitraryArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		mgr, err := prepareCodexSessionManager(cmd)
		if err != nil {
			return err
		}
		res, err := mgr.RepairLegacySessions(commandContext(cmd), codex.SessionOptions{
			DryRun:   codexRepairDryRun,
			Yes:      codexRepairYes,
			All:      codexRepairAll,
			Sessions: args,
		})
		if err != nil {
			return err
		}
		if jsonOutput {
			return printJSON(res)
		}
		return writeOutput(renderCodexSessionResult(res))
	},
}

func localizedDaemonState(state codex.DaemonState) string {
	switch state {
	case codex.DaemonRunning:
		return i18n.T("output.codex.daemon.running")
	case codex.DaemonStopped:
		return i18n.T("output.codex.daemon.stopped")
	case codex.DaemonUnsupported:
		return i18n.T("output.codex.daemon.unsupported")
	default:
		return i18n.T("output.codex.daemon.unknown")
	}
}

func renderCodexSessionsStatus(rep codex.SessionsStatus) string {
	var out strings.Builder
	out.WriteString("\n")
	fmt.Fprintf(&out, "  %s: %s\n", i18n.T("output.codex.sessions.status.codex_home"), sanitizeCell(rep.CodexHome))
	fmt.Fprintf(&out, "  %s: %d (%s: %d, %s: %d, %s: %d)\n",
		i18n.T("output.codex.sessions.status.total"), rep.Total,
		i18n.T("output.codex.sessions.status.scoped"), rep.Scoped,
		i18n.T("output.codex.sessions.status.unscoped"), rep.Unscoped,
		i18n.T("output.codex.sessions.status.invalid"), rep.Invalid)
	fmt.Fprintf(&out, "  %s: %d\n", i18n.T("output.codex.sessions.status.creator_fields"), rep.CreatorFields)
	fmt.Fprintf(&out, "  %s: %d\n", i18n.T("output.codex.sessions.status.legacy_modified"), rep.LegacyModified)
	fmt.Fprintf(&out, "  %s: %d\n", i18n.T("output.codex.sessions.status.projection_risk"), rep.ProjectionRisk)
	fmt.Fprintf(&out, "  %s: %d\n", i18n.T("output.codex.sessions.status.symlinks"), rep.SkippedSymlinks)
	fmt.Fprintf(&out, "  %s: %d (%s: %d, %s: %d)\n",
		i18n.T("output.codex.sessions.status.unsupported"), rep.UnsupportedZstd+rep.UnsupportedArchived,
		i18n.T("output.codex.sessions.status.unsupported_zstd"), rep.UnsupportedZstd,
		i18n.T("output.codex.sessions.status.unsupported_archived"), rep.UnsupportedArchived)
	fmt.Fprintf(&out, "  %s: %d\n", i18n.T("output.codex.status.processes"), len(rep.Processes))
	fmt.Fprintf(&out, "  %s: %s\n", i18n.T("output.codex.status.daemon"), localizedDaemonState(rep.Daemon))
	resumeState := i18n.T("output.codex.sessions.state.disabled")
	if rep.ResumeAccountCheck {
		resumeState = i18n.T("output.codex.sessions.state.enabled")
	}
	fmt.Fprintf(&out, "  %s: %s\n", i18n.T("output.codex.sessions.status.resume_check"), resumeState)
	sqliteRows := fmt.Sprintf("%d", rep.SQLiteCreatorRows)
	if rep.SQLiteCreatorRows < 0 {
		sqliteRows = i18n.T("output.codex.sessions.state.unknown")
	}
	sqliteState := i18n.T("output.codex.sessions.state.unavailable")
	if rep.SQLiteAvailable {
		sqliteState = i18n.T("output.codex.sessions.state.available")
	}
	fmt.Fprintf(&out, "  %s: %s (%s: %s)\n", i18n.T("output.codex.sessions.status.sqlite_creators"), sqliteRows,
		i18n.T("output.codex.sessions.status.sqlite"), sqliteState)
	historyState := i18n.T("output.codex.sessions.state.missing")
	if rep.ThreadHistoryPresent {
		historyState = i18n.T("output.codex.sessions.state.present")
	}
	fmt.Fprintf(&out, "  %s: %s\n", i18n.T("output.codex.sessions.status.thread_history"), historyState)
	fmt.Fprintf(&out, "  %s: %d (%s: %d, %s: %d, %s: %d, %s: %d)\n",
		i18n.T("output.codex.sessions.status.backups"), rep.Backups.Total,
		i18n.T("output.codex.sessions.status.backups_committed"), rep.Backups.Committed,
		i18n.T("output.codex.sessions.status.backups_pending"), rep.Backups.Pending,
		i18n.T("output.codex.sessions.status.backups_corrupt"), rep.Backups.Corrupt,
		i18n.T("output.codex.sessions.status.backups_modified"), rep.Backups.ModifiedFiles)
	if rep.Backups.Root != "" {
		fmt.Fprintf(&out, "  %s: %s\n", i18n.T("output.codex.sessions.status.backups_root"), sanitizeCell(rep.Backups.Root))
	}
	if rep.LegacyBackupPresent {
		fmt.Fprintf(&out, "  %s: %s (%d)\n", i18n.T("output.codex.sessions.status.legacy_backup"),
			i18n.T("output.codex.sessions.state.found"), rep.LegacyBackupEntries)
	} else {
		fmt.Fprintf(&out, "  %s: %s\n", i18n.T("output.codex.sessions.status.legacy_backup"),
			i18n.T("output.codex.sessions.state.none"))
	}
	fmt.Fprintf(&out, "  %s: %d\n", i18n.T("output.codex.sessions.status.pending_recovery"), rep.PendingRecovery)
	for _, w := range rep.Warnings {
		fmt.Fprintf(&out, "  %s\n", i18n.T("output.codex.warning_prefix", sanitizeCell(w)))
	}
	return out.String()
}

func renderCodexSessionResult(res codex.SessionOperationResult) string {
	var out strings.Builder
	out.WriteString("\n")
	if res.Canceled {
		fmt.Fprintf(&out, "  %s\n", i18n.T("output.codex.sessions.result.canceled"))
		return out.String()
	}
	if res.DryRun {
		fmt.Fprintf(&out, "  %s\n", i18n.T("output.codex.sessions.result.dry_run"))
	} else {
		fmt.Fprintf(&out, "  %s\n", i18n.T("output.codex.sessions.result.done"))
	}
	fmt.Fprintf(&out, "  %s: %s\n", i18n.T("output.codex.sessions.result.command"), res.Command)
	if res.DryRun {
		fmt.Fprintf(&out, "  %s: %d\n", i18n.T("output.codex.sessions.result.would_change"), res.WouldChange)
	} else {
		fmt.Fprintf(&out, "  %s: %d\n", i18n.T("output.codex.sessions.result.changed"), res.Changed)
	}
	fmt.Fprintf(&out, "  %s: %d\n", i18n.T("output.codex.sessions.result.skipped"), res.Skipped)
	fmt.Fprintf(&out, "  %s: %d\n", i18n.T("output.codex.sessions.result.failed"), res.Failed)
	if res.Unsupported > 0 {
		fmt.Fprintf(&out, "  %s: %d\n", i18n.T("output.codex.sessions.result.unsupported"), res.Unsupported)
	}
	if res.SQLiteCleared > 0 {
		fmt.Fprintf(&out, "  %s: %d\n", i18n.T("output.codex.sessions.result.sqlite_cleared"), res.SQLiteCleared)
	}
	if res.SQLiteRestored > 0 {
		fmt.Fprintf(&out, "  %s: %d\n", i18n.T("output.codex.sessions.result.sqlite_restored"), res.SQLiteRestored)
	}
	if res.BackupID != "" {
		fmt.Fprintf(&out, "  %s: %s\n", i18n.T("output.codex.sessions.result.backup_id"), res.BackupID)
	}
	if len(res.BackupIDs) > 0 {
		fmt.Fprintf(&out, "  %s: %s\n", i18n.T("output.codex.sessions.result.backup_ids"), sanitizeCell(strings.Join(res.BackupIDs, ", ")))
	}
	if res.Blocked && res.BlockReason != "" {
		fmt.Fprintf(&out, "  %s: %s\n", i18n.T("output.codex.sessions.result.blocked"), sanitizeCell(res.BlockReason))
	}
	if res.PendingRecovery > 0 {
		fmt.Fprintf(&out, "  %s: %d\n", i18n.T("output.codex.sessions.result.pending_recovery"), res.PendingRecovery)
	}
	for _, n := range res.Notes {
		fmt.Fprintf(&out, "  %s\n", i18n.T("output.codex.note_prefix", sanitizeCell(n)))
	}
	for _, w := range res.Warnings {
		fmt.Fprintf(&out, "  %s\n", i18n.T("output.codex.warning_prefix", sanitizeCell(w)))
	}
	return out.String()
}

func init() {
	codexUnscopeCmd.Flags().BoolVar(&codexUnscopeDryRun, "dry-run", false, i18n.T("flag.dry_run"))
	codexUnscopeCmd.Flags().BoolVar(&codexUnscopeYes, "yes", false, i18n.T("flag.yes"))
	codexUnscopeCmd.Flags().BoolVar(&codexUnscopeAll, "all", false, i18n.T("flag.all"))

	codexRestoreCmd.Flags().BoolVar(&codexRestoreDryRun, "dry-run", false, i18n.T("flag.dry_run"))
	codexRestoreCmd.Flags().BoolVar(&codexRestoreYes, "yes", false, i18n.T("flag.yes"))
	codexRestoreCmd.Flags().BoolVar(&codexRestoreAll, "all", false, i18n.T("flag.all"))
	codexRestoreCmd.Flags().StringVar(&codexRestoreBackup, "backup", "", i18n.T("flag.backup"))

	codexSessionsRepairCmd.Flags().BoolVar(&codexRepairDryRun, "dry-run", false, i18n.T("flag.dry_run"))
	codexSessionsRepairCmd.Flags().BoolVar(&codexRepairYes, "yes", false, i18n.T("flag.yes"))
	codexSessionsRepairCmd.Flags().BoolVar(&codexRepairAll, "all", false, i18n.T("flag.all"))

	codexSessionsCmd.AddCommand(codexSessionsStatusCmd)
	codexSessionsCmd.AddCommand(codexSessionsRepairCmd)
	codexCmd.AddCommand(codexSessionsCmd)
	codexCmd.AddCommand(codexUnscopeCmd)
	codexCmd.AddCommand(codexRestoreCmd)
}
