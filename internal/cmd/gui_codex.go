package cmd

import (
	"context"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/emmmdty/token-usage/internal/codex"
	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/display"
	"github.com/emmmdty/token-usage/internal/i18n"
	"github.com/emmmdty/token-usage/internal/provider"
)

const (
	guiCodexLoginJobTimeout = 11 * time.Minute
	guiCodexEvalJobTimeout  = 10 * time.Minute
)

type guiCodexProcess struct {
	PID     int    `json:"pid"`
	Command string `json:"command"`
}

type guiCodexAccount struct {
	Name          string   `json:"name"`
	Kind          string   `json:"kind"`
	Active        bool     `json:"active"`
	Identity      string   `json:"identity"`
	Plan          string   `json:"plan"`
	Status        string   `json:"status"`
	Path          string   `json:"path"`
	ManagedID     string   `json:"managed_id"`
	HasRefresh    bool     `json:"has_refresh"`
	Conflict      bool     `json:"conflict"`
	ConflictPaths []string `json:"conflict_paths"`
}

type guiCodexResponse struct {
	CLIAvailable   bool              `json:"cli_available"`
	ActivePath     string            `json:"active_path"`
	StoreRoot      string            `json:"store_root"`
	ActiveExists   bool              `json:"active_exists"`
	ActiveAccount  string            `json:"active_account"`
	ActivePlan     string            `json:"active_plan"`
	ActiveStatus   string            `json:"active_status"`
	ActiveError    string            `json:"active_error"`
	Daemon         string            `json:"daemon"`
	Processes      []guiCodexProcess `json:"processes"`
	ManagedCount   int               `json:"managed_count"`
	DiscoveryCount int               `json:"discovery_count"`
	ConflictCount  int               `json:"conflict_count"`
	Warnings       []string          `json:"warnings"`
	Notes          []string          `json:"notes"`
	Accounts       []guiCodexAccount `json:"accounts"`
}

func guiSanitizeStringSlice(in []string) []string {
	out := make([]string, 0, len(in))
	for _, s := range in {
		out = append(out, display.SanitizeControl(s))
	}
	return out
}

func guiCodexProcesses(in []codex.RunningProcess) []guiCodexProcess {
	out := make([]guiCodexProcess, 0, len(in))
	for _, p := range in {
		out = append(out, guiCodexProcess{
			PID:     p.PID,
			Command: display.SanitizeControl(p.Command),
		})
	}
	return out
}

func guiCodexDaemonName(state codex.DaemonState) string {
	name := strings.TrimSpace(string(state))
	if name == "" {
		return string(codex.DaemonUnknown)
	}
	return display.SanitizeControl(name)
}

type guiCodexResetCredit struct {
	Status      string `json:"status,omitempty"`
	ResetType   string `json:"reset_type,omitempty"`
	GrantedAt   string `json:"granted_at,omitempty"`
	ExpiresAt   string `json:"expires_at,omitempty"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
}

type guiCodexResetCreditsResponse struct {
	AccountDisplay string                `json:"account_display,omitempty"`
	AvailableCount int                   `json:"available_count"`
	NearestExpiry  string                `json:"nearest_expiry,omitempty"`
	Credits        []guiCodexResetCredit `json:"credits"`
}

func guiCodexResetTime(t *time.Time) string {
	if t == nil || t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// handleCodexResetCredits exposes read-only reset-credit details for one
// Codex account. It uses the same credential resolution, lock, pacer,
// minimum interval and cooldown as quota queries; it never consumes a card.
func (b *guiBackend) handleCodexResetCredits(w http.ResponseWriter, r *http.Request, cfg *config.Config, cfgPath string) {
	account := strings.TrimSpace(r.URL.Query().Get("account"))
	if account == "" {
		writeGUIError(w, newGUIError(http.StatusBadRequest, i18n.T("gui.api.account_name_invalid"), "bad_request"))
		return
	}
	targets, _, err := buildTargets(cfg, "codex", account)
	if err != nil {
		writeGUIError(w, newGUIError(http.StatusBadRequest, display.SanitizeControl(err.Error()), "codex_failed"))
		return
	}
	var chosen *queryTarget
	for i := range targets {
		t := &targets[i]
		if t.ProviderID != "codex" || t.resetQuery == nil {
			continue
		}
		if t.Account == account {
			chosen = t
			break
		}
		if chosen == nil {
			chosen = t
		}
	}
	if chosen == nil {
		writeGUIError(w, newGUIError(http.StatusNotFound, i18n.T("gui.api.account_not_found"), "account_not_found"))
		return
	}
	if r.URL.Query().Get("refresh") == "1" {
		b.quotaMu.Lock()
		defer b.quotaMu.Unlock()
		provider.SetForceRefresh(true)
		defer provider.SetForceRefresh(false)
	}
	details, err := chosen.resetQuery()
	if err != nil {
		writeGUIError(w, newGUIError(http.StatusBadGateway, display.SanitizeControl(err.Error()), "codex_reset_failed"))
		return
	}
	resp := guiCodexResetCreditsResponse{
		AccountDisplay: display.SanitizeControl(chosen.AccountLabel),
		AvailableCount: details.AvailableCount,
		NearestExpiry:  guiCodexResetTime(details.NearestExpiry),
		Credits:        make([]guiCodexResetCredit, 0, len(details.Credits)),
	}
	for _, c := range details.Credits {
		resp.Credits = append(resp.Credits, guiCodexResetCredit{
			Status:      display.SanitizeControl(c.Status),
			ResetType:   display.SanitizeControl(c.ResetType),
			GrantedAt:   guiCodexResetTime(c.GrantedAt),
			ExpiresAt:   guiCodexResetTime(c.ExpiresAt),
			Title:       display.SanitizeControl(c.Title),
			Description: display.SanitizeControl(c.Description),
		})
	}
	writeJSON(w, http.StatusOK, resp)
}

func (b *guiBackend) handleCodexOverview(w http.ResponseWriter, r *http.Request, cfg *config.Config, cfgPath string) {
	mgr, err := newCodexManager(cfg)
	if err != nil {
		writeGUIError(w, newGUIError(http.StatusInternalServerError, err.Error(), "codex_failed"))
		return
	}
	list, err := mgr.List()
	if err != nil {
		writeGUIError(w, newGUIError(http.StatusInternalServerError, err.Error(), "codex_failed"))
		return
	}
	status := mgr.Status(r.Context())

	accounts := make([]guiCodexAccount, 0, len(list.Accounts))
	for _, e := range list.Accounts {
		accounts = append(accounts, guiCodexAccount{
			Name:          display.SanitizeControl(e.Name),
			Kind:          display.SanitizeControl(e.Kind),
			Active:        e.Active,
			Identity:      display.SanitizeControl(display.MaskAccount(e.DisplayID)),
			Plan:          display.SanitizeControl(e.Plan),
			Status:        display.SanitizeControl(e.Status),
			Path:          display.SanitizeControl(e.Path),
			ManagedID:     display.SanitizeControl(e.ManagedID),
			HasRefresh:    e.HasRefresh,
			Conflict:      e.Conflict,
			ConflictPaths: guiSanitizeStringSlice(e.ConflictPaths),
		})
	}
	activeStatus := display.SanitizeControl(status.ActiveStatus)
	if activeStatus == "" {
		activeStatus = "missing"
	}
	writeJSON(w, http.StatusOK, guiCodexResponse{
		CLIAvailable:   mgr.CodexBin != "",
		ActivePath:     display.SanitizeControl(status.ActivePath),
		StoreRoot:      display.SanitizeControl(status.StoreRoot),
		ActiveExists:   status.ActiveExists,
		ActiveAccount:  display.SanitizeControl(status.ActiveAccount),
		ActivePlan:     display.SanitizeControl(status.ActivePlan),
		ActiveStatus:   activeStatus,
		ActiveError:    display.SanitizeControl(status.ActiveError),
		Daemon:         guiCodexDaemonName(status.Daemon),
		Processes:      guiCodexProcesses(status.Processes),
		ManagedCount:   status.ManagedCount,
		DiscoveryCount: status.DiscoveryCount,
		ConflictCount:  status.ConflictCount,
		Warnings:       guiSanitizeStringSlice(status.Warnings),
		Notes:          guiSanitizeStringSlice(list.Notes),
		Accounts:       accounts,
	})
}

type guiCodexAccountSummary struct {
	Name     string `json:"name"`
	Identity string `json:"identity"`
	Plan     string `json:"plan"`
}

type guiCodexAdoptResponse struct {
	OK      bool                   `json:"ok"`
	Account guiCodexAccountSummary `json:"account"`
}

func guiCodexSummaryFromStored(acct codex.StoredAccount) guiCodexAccountSummary {
	identity := ""
	plan := ""
	if acct.Doc != nil {
		identity = display.MaskAccount(acct.Doc.DisplayIdentity())
		plan = acct.Doc.Plan
	}
	return guiCodexAccountSummary{
		Name:     display.SanitizeControl(acct.Name),
		Identity: display.SanitizeControl(identity),
		Plan:     display.SanitizeControl(plan),
	}
}

type guiCodexAdoptRequest struct {
	Path string `json:"path"`
	Name string `json:"name"`
}

func (b *guiBackend) handleCodexAdopt(w http.ResponseWriter, r *http.Request, cfg *config.Config, cfgPath string) {
	var req guiCodexAdoptRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	path := strings.TrimSpace(req.Path)
	if path == "" {
		writeGUIError(w, guiBadRequest())
		return
	}
	mgr, err := newCodexManager(cfg)
	if err != nil {
		writeGUIError(w, newGUIError(http.StatusBadRequest, err.Error(), "adopt_failed"))
		return
	}
	acct, err := mgr.Adopt(path, strings.TrimSpace(req.Name))
	if err != nil {
		writeGUIError(w, newGUIError(http.StatusBadRequest, err.Error(), "adopt_failed"))
		return
	}
	writeJSON(w, http.StatusOK, guiCodexAdoptResponse{
		OK:      true,
		Account: guiCodexSummaryFromStored(acct),
	})
}

type guiCodexLoginRequest struct {
	Name       string `json:"name"`
	DeviceAuth bool   `json:"device_auth"`
}

type guiJobStartResponse struct {
	JobID string     `json:"job_id"`
	Job   guiJobView `json:"job"`
}

type guiCodexAccountResult struct {
	Account guiCodexAccountSummary `json:"account"`
}

func (b *guiBackend) handleCodexLogin(w http.ResponseWriter, r *http.Request, cfg *config.Config, cfgPath string) {
	var req guiCodexLoginRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	name := strings.TrimSpace(req.Name)
	if name != "" && !validAccountName(name) {
		writeGUIError(w, newGUIError(http.StatusBadRequest, i18n.T("gui.api.account_name_invalid"), "account_name_invalid"))
		return
	}
	mgr, err := newCodexManager(cfg)
	if err != nil {
		writeGUIError(w, newGUIError(http.StatusInternalServerError, err.Error(), "codex_failed"))
		return
	}
	if mgr.CodexBin == "" {
		writeGUIError(w, newGUIError(http.StatusBadRequest, i18n.T("gui.api.cli_unavailable", "codex"), "cli_unavailable"))
		return
	}
	deviceAuth := req.DeviceAuth
	view := b.startJob("codex_login", guiCodexLoginJobTimeout, func(ctx context.Context, out *guiJobOutput) (any, error) {
		mgr.Stdin = strings.NewReader("")
		mgr.Stdout = out
		mgr.Stderr = out
		acct, err := mgr.Login(ctx, name, deviceAuth)
		if err != nil {
			return nil, err
		}
		return guiCodexAccountResult{Account: guiCodexSummaryFromStored(acct)}, nil
	})
	writeJSON(w, http.StatusOK, guiJobStartResponse{JobID: view.ID, Job: view})
}

type guiCodexEvalRequest struct {
	Model   string `json:"model"`
	Deep    bool   `json:"deep"`
	Confirm bool   `json:"confirm"`
}

func (b *guiBackend) handleCodexEval(w http.ResponseWriter, r *http.Request, cfg *config.Config, cfgPath string) {
	var req guiCodexEvalRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	if !req.Confirm {
		writeGUIError(w, newGUIError(http.StatusBadRequest, i18n.T("gui.api.confirm_required"), "confirm_required"))
		return
	}
	mgr, err := newCodexManager(cfg)
	if err != nil {
		writeGUIError(w, newGUIError(http.StatusBadRequest, err.Error(), "eval_failed"))
		return
	}
	_, doc, err := codex.ReadAuthFile(mgr.ActivePath)
	if err != nil {
		writeGUIError(w, newGUIError(http.StatusBadRequest, i18n.T("codex.error.eval_read_auth", mgr.ActivePath, err), "eval_read_auth"))
		return
	}
	if doc.AccessToken == "" || doc.RefreshToken == "" ||
		(doc.AuthMode != "" && !strings.EqualFold(doc.AuthMode, "chatgpt")) {
		writeGUIError(w, newGUIError(http.StatusBadRequest, i18n.T("codex.error.eval_oauth_required"), "eval_oauth_required"))
		return
	}
	if doc.ExpiredAt(time.Now(), 60*time.Second) {
		writeGUIError(w, newGUIError(http.StatusBadRequest, i18n.T("codex.error.eval_expired"), "eval_expired"))
		return
	}
	if doc.AccountID == "" {
		writeGUIError(w, newGUIError(http.StatusBadRequest, i18n.T("codex.error.eval_account_id"), "eval_account_id"))
		return
	}

	endpoint := ""
	if p, exists := cfg.Providers["codex"]; exists {
		endpoint = p.Endpoint
	}
	model := req.Model
	deep := req.Deep
	view := b.startJob("codex_eval", guiCodexEvalJobTimeout, func(ctx context.Context, out *guiJobOutput) (any, error) {
		evaluator := provider.NewCodexEvaluatorWithEndpoint(doc.AccessToken, doc.AccountID, endpoint)
		report, err := evaluator.Evaluate(ctx, provider.CodexEvalOptions{Model: model, Deep: deep})
		if err != nil {
			return nil, err
		}
		report.Account = display.MaskAccount(doc.DisplayIdentity())
		sanitizeCodexEvalReport(report)
		if report.Reasons == nil {
			report.Reasons = []string{}
		}
		if report.Probes == nil {
			report.Probes = []provider.CodexEvalProbe{}
		}
		return report, nil
	})
	writeJSON(w, http.StatusOK, guiJobStartResponse{JobID: view.ID, Job: view})
}

// --- Codex sessions ---------------------------------------------------------

type guiCodexBackupSummary struct {
	Root            string `json:"root"`
	Total           int    `json:"total"`
	Committed       int    `json:"committed"`
	Pending         int    `json:"pending"`
	Corrupt         int    `json:"corrupt"`
	LatestBackupID  string `json:"latest_backup_id"`
	LatestCreatedAt string `json:"latest_created_at"`
	ModifiedFiles   int    `json:"modified_files"`
}

type guiCodexSessionsStatus struct {
	CodexHome            string                `json:"codex_home"`
	TotalSessions        int                   `json:"total_sessions"`
	Scoped               int                   `json:"scoped"`
	Unscoped             int                   `json:"unscoped"`
	CreatorFields        int                   `json:"creator_fields"`
	LegacyModified       int                   `json:"legacy_modified"`
	ProjectionRisk       int                   `json:"projection_risk"`
	Invalid              int                   `json:"invalid"`
	SkippedSymlinks      int                   `json:"skipped_symlinks"`
	UnsupportedZstd      int                   `json:"unsupported_zstd"`
	UnsupportedArchived  int                   `json:"unsupported_archived"`
	Daemon               string                `json:"daemon"`
	Processes            []guiCodexProcess     `json:"processes"`
	ResumeAccountCheck   bool                  `json:"resume_account_check"`
	SQLiteAvailable      bool                  `json:"sqlite_available"`
	SQLiteCreatorRows    int                   `json:"sqlite_creator_rows"`
	ThreadHistoryPresent bool                  `json:"thread_history_present"`
	Backups              guiCodexBackupSummary `json:"backups"`
	LegacyBackupPresent  bool                  `json:"legacy_backup_present"`
	LegacyBackupEntries  int                   `json:"legacy_backup_entries"`
	PendingRecovery      int                   `json:"pending_recovery"`
	Warnings             []string              `json:"warnings"`
}

func (b *guiBackend) handleCodexSessionsStatus(w http.ResponseWriter, r *http.Request, cfg *config.Config, cfgPath string) {
	mgr, err := newCodexManager(cfg)
	if err != nil {
		writeGUIError(w, newGUIError(http.StatusInternalServerError, err.Error(), "sessions_failed"))
		return
	}
	rep := mgr.SessionsStatus(r.Context())
	latest := ""
	if rep.Backups.LatestCreated != nil && !rep.Backups.LatestCreated.IsZero() {
		latest = rep.Backups.LatestCreated.UTC().Format(time.RFC3339)
	}
	writeJSON(w, http.StatusOK, guiCodexSessionsStatus{
		CodexHome:            display.SanitizeControl(rep.CodexHome),
		TotalSessions:        rep.Total,
		Scoped:               rep.Scoped,
		Unscoped:             rep.Unscoped,
		CreatorFields:        rep.CreatorFields,
		LegacyModified:       rep.LegacyModified,
		ProjectionRisk:       rep.ProjectionRisk,
		Invalid:              rep.Invalid,
		SkippedSymlinks:      rep.SkippedSymlinks,
		UnsupportedZstd:      rep.UnsupportedZstd,
		UnsupportedArchived:  rep.UnsupportedArchived,
		Daemon:               guiCodexDaemonName(rep.Daemon),
		Processes:            guiCodexProcesses(rep.Processes),
		ResumeAccountCheck:   rep.ResumeAccountCheck,
		SQLiteAvailable:      rep.SQLiteAvailable,
		SQLiteCreatorRows:    rep.SQLiteCreatorRows,
		ThreadHistoryPresent: rep.ThreadHistoryPresent,
		Backups: guiCodexBackupSummary{
			Root:            display.SanitizeControl(rep.Backups.Root),
			Total:           rep.Backups.Total,
			Committed:       rep.Backups.Committed,
			Pending:         rep.Backups.Pending,
			Corrupt:         rep.Backups.Corrupt,
			LatestBackupID:  display.SanitizeControl(rep.Backups.LatestBackupID),
			LatestCreatedAt: latest,
			ModifiedFiles:   rep.Backups.ModifiedFiles,
		},
		LegacyBackupPresent: rep.LegacyBackupPresent,
		LegacyBackupEntries: rep.LegacyBackupEntries,
		PendingRecovery:     rep.PendingRecovery,
		Warnings:            guiSanitizeStringSlice(rep.Warnings),
	})
}

type guiCodexSessionActionRequest struct {
	DryRun   bool     `json:"dry_run"`
	All      bool     `json:"all"`
	Sessions []string `json:"sessions"`
	BackupID string   `json:"backup_id"`
	Confirm  bool     `json:"confirm"`
}

type guiSessionFileOutcome struct {
	ThreadID  string `json:"thread_id"`
	RolloutID string `json:"rollout_id"`
	Path      string `json:"path"`
	Status    string `json:"status"`
	Reason    string `json:"reason"`
}

type guiSessionOperationResult struct {
	Command         string                  `json:"command"`
	DryRun          bool                    `json:"dry_run"`
	BackupID        string                  `json:"backup_id"`
	BackupIDs       []string                `json:"backup_ids"`
	Changed         int                     `json:"changed"`
	WouldChange     int                     `json:"would_change"`
	Skipped         int                     `json:"skipped"`
	Failed          int                     `json:"failed"`
	Unsupported     int                     `json:"unsupported"`
	SQLiteCleared   int                     `json:"sqlite_cleared"`
	SQLiteRestored  int                     `json:"sqlite_restored"`
	PendingRecovery int                     `json:"pending_recovery"`
	LegacyBackup    bool                    `json:"legacy_backup_detected"`
	Canceled        bool                    `json:"canceled"`
	Blocked         bool                    `json:"blocked"`
	BlockReason     string                  `json:"block_reason"`
	Notes           []string                `json:"notes"`
	Warnings        []string                `json:"warnings"`
	Files           []guiSessionFileOutcome `json:"files"`
}

func guiSanitizeSessionResult(op string, res codex.SessionOperationResult) guiSessionOperationResult {
	out := guiSessionOperationResult{
		Command:         display.SanitizeControl(res.Command),
		DryRun:          res.DryRun,
		BackupID:        display.SanitizeControl(res.BackupID),
		BackupIDs:       guiSanitizeStringSlice(res.BackupIDs),
		Changed:         res.Changed,
		WouldChange:     res.WouldChange,
		Skipped:         res.Skipped,
		Failed:          res.Failed,
		Unsupported:     res.Unsupported,
		SQLiteCleared:   res.SQLiteCleared,
		SQLiteRestored:  res.SQLiteRestored,
		PendingRecovery: res.PendingRecovery,
		LegacyBackup:    res.LegacyBackup,
		Canceled:        res.Canceled,
		Blocked:         res.Blocked,
		BlockReason:     display.SanitizeControl(res.BlockReason),
		Notes:           guiSanitizeStringSlice(res.Notes),
		Warnings:        guiSanitizeStringSlice(res.Warnings),
		Files:           make([]guiSessionFileOutcome, 0, len(res.Files)),
	}
	if out.Command == "" {
		out.Command = op
	}
	for _, f := range res.Files {
		out.Files = append(out.Files, guiSessionFileOutcome{
			ThreadID:  display.SanitizeControl(f.ThreadID),
			RolloutID: display.SanitizeControl(f.RolloutID),
			Path:      display.SanitizeControl(f.Path),
			Status:    display.SanitizeControl(f.Status),
			Reason:    display.SanitizeControl(f.Reason),
		})
	}
	return out
}

func (b *guiBackend) handleCodexSessionsUnscope(w http.ResponseWriter, r *http.Request, cfg *config.Config, cfgPath string) {
	b.handleCodexSessionOp(w, r, cfg, "unscope")
}

func (b *guiBackend) handleCodexSessionsRepair(w http.ResponseWriter, r *http.Request, cfg *config.Config, cfgPath string) {
	b.handleCodexSessionOp(w, r, cfg, "repair")
}

func (b *guiBackend) handleCodexSessionsRestore(w http.ResponseWriter, r *http.Request, cfg *config.Config, cfgPath string) {
	b.handleCodexSessionOp(w, r, cfg, "restore")
}

func (b *guiBackend) handleCodexSessionOp(w http.ResponseWriter, r *http.Request, cfg *config.Config, op string) {
	var req guiCodexSessionActionRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	if !req.DryRun && !req.Confirm {
		writeGUIError(w, newGUIError(http.StatusBadRequest, i18n.T("gui.api.confirm_required"), "confirm_required"))
		return
	}
	mgr, err := newCodexManager(cfg)
	if err != nil {
		writeGUIError(w, newGUIError(http.StatusBadRequest, err.Error(), "sessions_failed"))
		return
	}
	mgr.Stdin = strings.NewReader("")
	mgr.Stdout = io.Discard
	mgr.Stderr = io.Discard
	mgr.IsTTY = func() bool { return false }
	opts := codex.SessionOptions{
		DryRun:   req.DryRun,
		Yes:      !req.DryRun && req.Confirm,
		All:      req.All,
		Sessions: append([]string(nil), req.Sessions...),
		BackupID: strings.TrimSpace(req.BackupID),
	}
	var (
		res codex.SessionOperationResult
	)
	switch op {
	case "unscope":
		res, err = mgr.UnscopeSessions(r.Context(), opts)
	case "repair":
		res, err = mgr.RepairLegacySessions(r.Context(), opts)
	case "restore":
		res, err = mgr.RestoreSessions(r.Context(), opts)
	default:
		writeGUIError(w, guiBadRequest())
		return
	}
	if err != nil {
		writeGUIError(w, newGUIError(http.StatusBadRequest, err.Error(), "sessions_failed"))
		return
	}
	writeJSON(w, http.StatusOK, guiSanitizeSessionResult(op, res))
}
