package cmd

import (
	"context"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/emmmdty/token-usage/internal/agy"
	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/display"
	"github.com/emmmdty/token-usage/internal/i18n"
)

const guiAgyLoginJobTimeout = 11 * time.Minute

var guiEmailAddressPattern = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`)

func guiMaskEmailAddresses(s string) string {
	return guiEmailAddressPattern.ReplaceAllStringFunc(s, display.MaskAccount)
}

type guiAgyAccount struct {
	Name          string   `json:"name"`
	Kind          string   `json:"kind"`
	Active        bool     `json:"active"`
	Identity      string   `json:"identity"`
	Status        string   `json:"status"`
	Path          string   `json:"path"`
	ManagedID     string   `json:"managed_id"`
	HasRefresh    bool     `json:"has_refresh"`
	Conflict      bool     `json:"conflict"`
	ConflictPaths []string `json:"conflict_paths"`
}

type guiAgyResponse struct {
	CLIAvailable   bool            `json:"cli_available"`
	ActivePath     string          `json:"active_path"`
	StoreRoot      string          `json:"store_root"`
	ActiveExists   bool            `json:"active_exists"`
	ActiveAccount  string          `json:"active_account"`
	ActiveStatus   string          `json:"active_status"`
	ActiveError    string          `json:"active_error"`
	Server         string          `json:"server"`
	ManagedCount   int             `json:"managed_count"`
	DiscoveryCount int             `json:"discovery_count"`
	ConflictCount  int             `json:"conflict_count"`
	Warnings       []string        `json:"warnings"`
	Notes          []string        `json:"notes"`
	Accounts       []guiAgyAccount `json:"accounts"`
}

func guiAgyServerName(state agy.ServerState) string {
	name := strings.TrimSpace(string(state))
	if name == "" {
		return string(agy.ServerUnknown)
	}
	return display.SanitizeControl(name)
}

func (b *guiBackend) handleAgyOverview(w http.ResponseWriter, r *http.Request, cfg *config.Config, cfgPath string) {
	mgr, err := newAgyManager(cfg)
	if err != nil {
		writeGUIError(w, newGUIError(http.StatusInternalServerError, err.Error(), "agy_failed"))
		return
	}
	list, err := mgr.List()
	if err != nil {
		writeGUIError(w, newGUIError(http.StatusInternalServerError, err.Error(), "agy_failed"))
		return
	}
	status := mgr.Status(r.Context())

	accounts := make([]guiAgyAccount, 0, len(list.Accounts))
	for _, e := range list.Accounts {
		accounts = append(accounts, guiAgyAccount{
			Name:          display.SanitizeControl(e.Name),
			Kind:          display.SanitizeControl(e.Kind),
			Active:        e.Active,
			Identity:      display.SanitizeControl(display.MaskAccount(e.DisplayID)),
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
	writeJSON(w, http.StatusOK, guiAgyResponse{
		CLIAvailable:   mgr.AgyBin != "",
		ActivePath:     display.SanitizeControl(status.ActivePath),
		StoreRoot:      display.SanitizeControl(status.StoreRoot),
		ActiveExists:   status.ActiveExists,
		ActiveAccount:  display.SanitizeControl(status.ActiveAccount),
		ActiveStatus:   activeStatus,
		ActiveError:    display.SanitizeControl(status.ActiveError),
		Server:         guiAgyServerName(status.Server),
		ManagedCount:   status.ManagedCount,
		DiscoveryCount: status.DiscoveryCount,
		ConflictCount:  status.ConflictCount,
		Warnings:       guiSanitizeStringSlice(status.Warnings),
		Notes:          guiSanitizeStringSlice(list.Notes),
		Accounts:       accounts,
	})
}

type guiAgyAdoptRequest struct {
	Path string `json:"path"`
	Name string `json:"name"`
}

type guiAgyAccountSummary struct {
	Name     string `json:"name"`
	Identity string `json:"identity"`
}

type guiAgyAdoptResponse struct {
	OK      bool                 `json:"ok"`
	Account guiAgyAccountSummary `json:"account"`
}

func (b *guiBackend) handleAgyAdopt(w http.ResponseWriter, r *http.Request, cfg *config.Config, cfgPath string) {
	var req guiAgyAdoptRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	path := strings.TrimSpace(req.Path)
	if path == "" {
		writeGUIError(w, guiBadRequest())
		return
	}
	mgr, err := newAgyManager(cfg)
	if err != nil {
		writeGUIError(w, newGUIError(http.StatusBadRequest, err.Error(), "adopt_failed"))
		return
	}
	acct, err := mgr.Adopt(path, strings.TrimSpace(req.Name))
	if err != nil {
		writeGUIError(w, newGUIError(http.StatusBadRequest, err.Error(), "adopt_failed"))
		return
	}
	identity := ""
	if acct.Doc != nil {
		identity = display.MaskAccount(acct.Doc.DisplayIdentity())
	}
	writeJSON(w, http.StatusOK, guiAgyAdoptResponse{
		OK: true,
		Account: guiAgyAccountSummary{
			Name:     display.SanitizeControl(acct.Name),
			Identity: display.SanitizeControl(identity),
		},
	})
}

type guiAgyLoginRequest struct {
	Name string `json:"name"`
}

type guiAgyAccountResult struct {
	Account guiAgyAccountSummary `json:"account"`
}

func (b *guiBackend) handleAgyLogin(w http.ResponseWriter, r *http.Request, cfg *config.Config, cfgPath string) {
	var req guiAgyLoginRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	name := strings.TrimSpace(req.Name)
	if name != "" && !validAccountName(name) {
		writeGUIError(w, newGUIError(http.StatusBadRequest, i18n.T("gui.api.account_name_invalid"), "account_name_invalid"))
		return
	}
	mgr, err := newAgyManager(cfg)
	if err != nil {
		writeGUIError(w, newGUIError(http.StatusInternalServerError, err.Error(), "agy_failed"))
		return
	}
	if mgr.AgyBin == "" {
		writeGUIError(w, newGUIError(http.StatusBadRequest, i18n.T("gui.api.cli_unavailable", "agy"), "cli_unavailable"))
		return
	}
	view, err := b.startJobWithInput("agy_login", guiAgyLoginJobTimeout, func(ctx context.Context, out *guiJobOutput, stdin *os.File) (any, error) {
		mgr.Stdin = stdin
		mgr.Stdout = out
		mgr.Stderr = out
		acct, err := mgr.Login(ctx, name)
		if err != nil {
			return nil, err
		}
		identity := ""
		if acct.Doc != nil {
			identity = display.MaskAccount(acct.Doc.DisplayIdentity())
		}
		return guiAgyAccountResult{
			Account: guiAgyAccountSummary{
				Name:     display.SanitizeControl(acct.Name),
				Identity: display.SanitizeControl(identity),
			},
		}, nil
	})
	if err != nil {
		writeGUIError(w, newGUIError(http.StatusInternalServerError, err.Error(), "login_failed"))
		return
	}
	writeJSON(w, http.StatusOK, guiJobStartResponse{JobID: view.ID, Job: view})
}
