package cmd

import (
	"errors"
	"net/http"
	"sort"
	"strings"

	"github.com/emmmdty/token-usage/internal/codex"
	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/display"
	"github.com/emmmdty/token-usage/internal/i18n"
)

// --- POST /api/v1/actions/settings/thresholds -------------------------------

type guiThresholdsRequest struct {
	Warning int `json:"warning"`
	Danger  int `json:"danger"`
}

func (b *guiBackend) handleThresholds(w http.ResponseWriter, r *http.Request, cfg *config.Config, cfgPath string) {
	var req guiThresholdsRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	if req.Warning < 1 || req.Warning > 98 || req.Danger <= req.Warning || req.Danger > 99 {
		writeAPIError(w, http.StatusBadRequest, i18n.T("gui.api.thresholds_invalid"), "thresholds_invalid")
		return
	}
	cfg.ColorThresholds.Warning = req.Warning
	cfg.ColorThresholds.Danger = req.Danger
	if err := config.SaveConfig(cfg, cfgPath); err != nil {
		writeGUIError(w, guiSaveError(err))
		return
	}
	writeJSON(w, http.StatusOK, struct {
		OK         bool          `json:"ok"`
		Thresholds guiThresholds `json:"thresholds"`
	}{
		OK:         true,
		Thresholds: guiThresholds(req),
	})
}

// --- Workspace Bindings GUI API ---------------------------------------------

type guiBindingAccount struct {
	Provider       string `json:"provider"`
	Account        string `json:"account"`
	AccountDisplay string `json:"account_display"`
}

type guiBindingEntry struct {
	Path     string              `json:"path"`
	Accounts []guiBindingAccount `json:"accounts"`
}

type guiManagedOption struct {
	Account        string `json:"account"`
	AccountDisplay string `json:"account_display"`
}

type guiBindingsResponse struct {
	Bindings []guiBindingEntry             `json:"bindings"`
	Managed  map[string][]guiManagedOption `json:"managed"`
}

func guiBindingsPayload(cfg *config.Config) guiBindingsResponse {
	entries := make([]guiBindingEntry, 0, len(cfg.WorkspaceBindings))
	for _, wb := range cfg.WorkspaceBindings {
		if strings.TrimSpace(wb.Path) == "" || len(wb.Accounts) == 0 {
			continue
		}
		keys := make([]string, 0, len(wb.Accounts))
		for k := range wb.Accounts {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		accts := make([]guiBindingAccount, 0, len(keys))
		for _, k := range keys {
			name := wb.Accounts[k]
			accts = append(accts, guiBindingAccount{
				Provider:       k,
				Account:        display.SanitizeControl(name),
				AccountDisplay: display.SanitizeControl(display.MaskAccount(name)),
			})
		}
		entries = append(entries, guiBindingEntry{
			Path:     display.SanitizeControl(wb.Path),
			Accounts: accts,
		})
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Path < entries[j].Path
	})

	managed := map[string][]guiManagedOption{
		"codex":       {},
		"antigravity": {},
	}
	if mgr, err := newCodexManager(cfg); err == nil {
		if stored, _, err := mgr.Store.ListAccounts(); err == nil {
			for _, sa := range stored {
				managed["codex"] = append(managed["codex"], guiManagedOption{
					Account:        display.SanitizeControl(sa.Name),
					AccountDisplay: display.SanitizeControl(display.MaskAccount(sa.Name)),
				})
			}
		}
	}
	if mgr, err := newAgyManager(cfg); err == nil {
		if stored, _, err := mgr.Store.ListAccounts(); err == nil {
			for _, sa := range stored {
				managed["antigravity"] = append(managed["antigravity"], guiManagedOption{
					Account:        display.SanitizeControl(sa.Name),
					AccountDisplay: display.SanitizeControl(display.MaskAccount(sa.Name)),
				})
			}
		}
	}
	return guiBindingsResponse{
		Bindings: entries,
		Managed:  managed,
	}
}

func (b *guiBackend) handleBindingsList(w http.ResponseWriter, r *http.Request, cfg *config.Config, cfgPath string) {
	writeJSON(w, http.StatusOK, guiBindingsPayload(cfg))
}

type guiBindingSetRequest struct {
	Path     string `json:"path"`
	Provider string `json:"provider"`
	Account  string `json:"account"`
}

func (b *guiBackend) handleBindingsSet(w http.ResponseWriter, r *http.Request, cfg *config.Config, cfgPath string) {
	var req guiBindingSetRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	rawPath := strings.TrimSpace(req.Path)
	if rawPath == "" {
		writeGUIError(w, guiBadRequest())
		return
	}
	prov, err := normalizeBindProvider(req.Provider)
	if err != nil {
		writeGUIError(w, newGUIError(http.StatusBadRequest, err.Error(), "unsupported_provider"))
		return
	}
	account := strings.TrimSpace(req.Account)
	if account == "" {
		writeGUIError(w, guiBadRequest())
		return
	}
	canonicalName, err := validateManagedAccountExists(cfg, prov, account)
	if err != nil {
		writeGUIError(w, newGUIError(http.StatusBadRequest, err.Error(), "account_not_found"))
		return
	}
	targetDir := config.NormalizeWorkspacePath(rawPath)
	if targetDir == "" {
		writeGUIError(w, guiBadRequest())
		return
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
		writeGUIError(w, guiSaveError(err))
		return
	}
	writeJSON(w, http.StatusOK, guiBindingsPayload(cfg))
}

type guiBindingRemoveRequest struct {
	Path     string `json:"path"`
	Provider string `json:"provider,omitempty"`
}

func (b *guiBackend) handleBindingsRemove(w http.ResponseWriter, r *http.Request, cfg *config.Config, cfgPath string) {
	var req guiBindingRemoveRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	rawPath := strings.TrimSpace(req.Path)
	if rawPath == "" {
		writeGUIError(w, guiBadRequest())
		return
	}
	var provFilter string
	if strings.TrimSpace(req.Provider) != "" {
		p, err := normalizeBindProvider(req.Provider)
		if err != nil {
			writeGUIError(w, newGUIError(http.StatusBadRequest, err.Error(), "unsupported_provider"))
			return
		}
		provFilter = p
	}
	targetDir := config.NormalizeWorkspacePath(rawPath)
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
		writeGUIError(w, newGUIError(http.StatusNotFound, i18n.T("output.bind.none_for_dir", targetDir), "binding_not_found"))
		return
	}
	cfg.WorkspaceBindings = out
	if err := config.SaveConfig(cfg, cfgPath); err != nil {
		writeGUIError(w, guiSaveError(err))
		return
	}
	writeJSON(w, http.StatusOK, guiBindingsPayload(cfg))
}

type guiBindingApplyRequest struct {
	Path          string `json:"path"`
	Confirm       bool   `json:"confirm"`
	StopProcesses bool   `json:"stop_processes,omitempty"`
}

func (b *guiBackend) handleBindingsApply(w http.ResponseWriter, r *http.Request, cfg *config.Config, cfgPath string) {
	var req guiBindingApplyRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	if !req.Confirm {
		writeAPIError(w, http.StatusBadRequest, i18n.T("gui.api.confirm_required"), "confirm_required")
		return
	}
	targetDir := config.NormalizeWorkspacePath(strings.TrimSpace(req.Path))
	if targetDir == "" {
		writeGUIError(w, guiBadRequest())
		return
	}
	wb, ok := cfg.MatchWorkspaceBinding(targetDir)
	if !ok {
		writeGUIError(w, newGUIError(http.StatusNotFound, i18n.T("output.bind.none_for_dir", targetDir), "binding_not_found"))
		return
	}

	keys := make([]string, 0, len(wb.Accounts))
	for k := range wb.Accounts {
		keys = append(keys, k)
	}
	// Run codex ahead of antigravity so any 409 processes_running conflict
	// returns before mutating antigravity's active login.
	sort.Slice(keys, func(i, j int) bool {
		if keys[i] == "codex" && keys[j] != "codex" {
			return true
		}
		if keys[j] == "codex" && keys[i] != "codex" {
			return false
		}
		return keys[i] < keys[j]
	})

	// Preflight bound targets so a missing account fails before mutating
	// another provider in the same workspace binding.
	for _, prov := range keys {
		acct := wb.Accounts[prov]
		if _, err := validateManagedAccountExists(cfg, prov, acct); err != nil {
			writeGUIError(w, newGUIError(http.StatusBadRequest, err.Error(), "switch_failed"))
			return
		}
	}

	switched := make([]guiBindingAccount, 0, len(keys))
	for _, prov := range keys {
		acct := wb.Accounts[prov]
		switch prov {
		case "codex":
			mgr, err := newCodexManager(cfg)
			if err != nil {
				writeGUIError(w, newGUIError(http.StatusBadRequest, err.Error(), "switch_failed"))
				return
			}
			if req.StopProcesses {
				if _, stopErr := mgr.TerminateProcesses(r.Context()); stopErr != nil {
					var procErr *codex.ProcessesRunningError
					if errors.As(stopErr, &procErr) {
						writeSwitchProcessesConflict(w, procErr)
						return
					}
					writeGUIError(w, newGUIError(http.StatusBadRequest, stopErr.Error(), "switch_failed"))
					return
				}
			}
			res, err := mgr.Switch(r.Context(), acct)
			if err != nil {
				var procErr *codex.ProcessesRunningError
				if errors.As(err, &procErr) {
					writeSwitchProcessesConflict(w, procErr)
					return
				}
				writeGUIError(w, newGUIError(http.StatusBadRequest, err.Error(), "switch_failed"))
				return
			}
			name := res.AccountName
			if name == "" {
				name = acct
			}
			switched = append(switched, guiBindingAccount{
				Provider:       "codex",
				Account:        display.SanitizeControl(name),
				AccountDisplay: display.SanitizeControl(display.MaskAccount(name)),
			})
		case "antigravity":
			mgr, err := newAgyManager(cfg)
			if err != nil {
				writeGUIError(w, newGUIError(http.StatusBadRequest, err.Error(), "switch_failed"))
				return
			}
			res, err := mgr.Switch(r.Context(), acct)
			if err != nil {
				writeGUIError(w, newGUIError(http.StatusBadRequest, err.Error(), "switch_failed"))
				return
			}
			name := res.AccountName
			if name == "" {
				name = acct
			}
			switched = append(switched, guiBindingAccount{
				Provider:       "antigravity",
				Account:        display.SanitizeControl(name),
				AccountDisplay: display.SanitizeControl(display.MaskAccount(name)),
			})
		}
	}

	writeJSON(w, http.StatusOK, struct {
		OK       bool                `json:"ok"`
		Switched []guiBindingAccount `json:"switched"`
	}{
		OK:       true,
		Switched: switched,
	})
}
