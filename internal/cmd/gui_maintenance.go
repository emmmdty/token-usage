package cmd

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/emmmdty/token-usage/internal/auth"
	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/display"
	"github.com/emmmdty/token-usage/internal/i18n"
	"github.com/emmmdty/token-usage/internal/provider"
)

// Test seams for the GUI update endpoints. Production points at the shared
// CLI helpers; tests replace these to avoid network calls.
var (
	guiUpdateCheck   = checkForUpdate
	guiUpdateInstall = func(info updateInfo) error { return installUpdate(info, io.Discard) }
)

// --- Update -----------------------------------------------------------------

type guiUpdateCheckResponse struct {
	Current         string `json:"current"`
	Latest          string `json:"latest"`
	UpdateAvailable bool   `json:"update_available"`
	UpToDate        bool   `json:"up_to_date"`
	SkippedNewer    bool   `json:"skipped_newer"`
	ReleaseTag      string `json:"release_tag"`
}

func (b *guiBackend) handleUpdateCheck(w http.ResponseWriter, r *http.Request, cfg *config.Config, cfgPath string) {
	info, err := guiUpdateCheck()
	if err != nil {
		writeGUIError(w, newGUIError(http.StatusBadGateway, i18n.T("error.update.failed_check", err), "update_check_failed"))
		return
	}
	writeJSON(w, http.StatusOK, guiUpdateCheckResponse{
		Current:         display.SanitizeControl(info.Current),
		Latest:          display.SanitizeControl(info.Latest),
		UpdateAvailable: info.UpdateAvailable,
		UpToDate:        info.UpToDate,
		SkippedNewer:    info.SkippedNewer,
		ReleaseTag:      display.SanitizeControl(info.ReleaseTag),
	})
}

type guiUpdateInstallRequest struct {
	Confirm bool `json:"confirm"`
}

type guiUpdateInstallResponse struct {
	OK              bool   `json:"ok"`
	Updated         bool   `json:"updated"`
	Current         string `json:"current"`
	Latest          string `json:"latest"`
	Message         string `json:"message"`
	RestartRequired bool   `json:"restart_required"`
}

func (b *guiBackend) handleUpdateInstall(w http.ResponseWriter, r *http.Request, cfg *config.Config, cfgPath string) {
	var req guiUpdateInstallRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	if !req.Confirm {
		writeGUIError(w, newGUIError(http.StatusBadRequest, i18n.T("gui.api.confirm_required"), "confirm_required"))
		return
	}
	info, err := guiUpdateCheck()
	if err != nil {
		writeGUIError(w, newGUIError(http.StatusBadGateway, i18n.T("error.update.failed_check", err), "update_check_failed"))
		return
	}
	base := guiUpdateInstallResponse{
		OK:      true,
		Current: display.SanitizeControl(info.Current),
		Latest:  display.SanitizeControl(info.Latest),
	}
	if !info.UpdateAvailable {
		writeJSON(w, http.StatusOK, base)
		return
	}
	if err := guiUpdateInstall(info); err != nil {
		writeGUIError(w, newGUIError(http.StatusBadGateway, err.Error(), "update_install_failed"))
		return
	}
	base.Updated = true
	base.RestartRequired = true
	writeJSON(w, http.StatusOK, base)
}

// --- Alias ------------------------------------------------------------------

type guiAliasResponse struct {
	Supported     bool   `json:"supported"`
	Shell         string `json:"shell"`
	RCFile        string `json:"rc_file"`
	Installed     bool   `json:"installed"`
	ForeignAlias  bool   `json:"foreign_alias"`
	PlatformError string `json:"platform_error"`
}

func (b *guiBackend) handleAliasGet(w http.ResponseWriter, r *http.Request, cfg *config.Config, cfgPath string) {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		writeGUIError(w, newGUIError(http.StatusInternalServerError, i18n.T("error.alias.home", err), "alias_home"))
		return
	}
	shell := os.Getenv("SHELL")
	rcFile := rcFileFor(shell, homeDir)
	platformErr := checkAliasPlatform()
	supported := platformErr == nil
	platformMessage := ""
	if platformErr != nil {
		platformMessage = platformErr.Error()
	}
	hasAlias := aliasExists(rcFile, "tu")
	toolAlias := toolAliasExists(rcFile, "tu")
	writeJSON(w, http.StatusOK, guiAliasResponse{
		Supported:     supported,
		Shell:         display.SanitizeControl(shell),
		RCFile:        display.SanitizeControl(rcFile),
		Installed:     toolAlias,
		ForeignAlias:  hasAlias && !toolAlias,
		PlatformError: display.SanitizeControl(platformMessage),
	})
}

type guiConfirmRequest struct {
	Confirm bool `json:"confirm"`
}

type guiAliasInstallResponse struct {
	OK          bool   `json:"ok"`
	Installed   bool   `json:"installed"`
	RCFile      string `json:"rc_file"`
	Overwritten bool   `json:"overwritten"`
}

func (b *guiBackend) handleAliasInstall(w http.ResponseWriter, r *http.Request, cfg *config.Config, cfgPath string) {
	var req guiConfirmRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	if !req.Confirm {
		writeGUIError(w, newGUIError(http.StatusBadRequest, i18n.T("gui.api.confirm_required"), "confirm_required"))
		return
	}
	if err := checkAliasPlatform(); err != nil {
		writeGUIError(w, newGUIError(http.StatusBadRequest, err.Error(), "alias_unsupported"))
		return
	}
	homeDir, err := os.UserHomeDir()
	if err != nil {
		writeGUIError(w, newGUIError(http.StatusInternalServerError, i18n.T("error.alias.home", err), "alias_home"))
		return
	}
	rcFile := rcFileFor(os.Getenv("SHELL"), homeDir)
	if aliasExists(rcFile, "tu") && !toolAliasExists(rcFile, "tu") {
		writeGUIError(w, newGUIError(http.StatusBadRequest, i18n.T("error.alias.foreign_exists", rcFile), "alias_foreign_exists"))
		return
	}
	overwritten := false
	if toolAliasExists(rcFile, "tu") {
		if err := removeAlias(rcFile, "tu"); err != nil {
			writeGUIError(w, newGUIError(http.StatusInternalServerError, err.Error(), "alias_write_failed"))
			return
		}
		overwritten = true
	} else if info, statErr := os.Stat(rcFile); statErr == nil {
		// Back up an existing rc file before appending so the confirmation
		// promise ("A backup of the file is kept before changes") holds on
		// fresh installs as well as overwrites.
		data, readErr := os.ReadFile(rcFile)
		if readErr != nil {
			writeGUIError(w, newGUIError(http.StatusInternalServerError, readErr.Error(), "alias_write_failed"))
			return
		}
		if err := os.WriteFile(rcFile+".tu-bak", data, info.Mode().Perm()); err != nil {
			writeGUIError(w, newGUIError(http.StatusInternalServerError, i18n.T("error.alias.backup", rcFile, err), "alias_write_failed"))
			return
		}
	}
	const aliasBlock = "\n# token-usage alias\nalias tu='token-usage'\n"
	f, err := os.OpenFile(rcFile, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0644)
	if err != nil {
		writeGUIError(w, newGUIError(http.StatusInternalServerError, err.Error(), "alias_write_failed"))
		return
	}
	if _, err := f.WriteString(aliasBlock); err != nil {
		_ = f.Close()
		writeGUIError(w, newGUIError(http.StatusInternalServerError, err.Error(), "alias_write_failed"))
		return
	}
	if err := f.Close(); err != nil {
		writeGUIError(w, newGUIError(http.StatusInternalServerError, err.Error(), "alias_write_failed"))
		return
	}
	writeJSON(w, http.StatusOK, guiAliasInstallResponse{
		OK:          true,
		Installed:   true,
		RCFile:      display.SanitizeControl(rcFile),
		Overwritten: overwritten,
	})
}

type guiAliasUninstallResponse struct {
	OK      bool   `json:"ok"`
	Removed bool   `json:"removed"`
	RCFile  string `json:"rc_file"`
}

func (b *guiBackend) handleAliasUninstall(w http.ResponseWriter, r *http.Request, cfg *config.Config, cfgPath string) {
	var req guiConfirmRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	if !req.Confirm {
		writeGUIError(w, newGUIError(http.StatusBadRequest, i18n.T("gui.api.confirm_required"), "confirm_required"))
		return
	}
	if err := checkAliasPlatform(); err != nil {
		writeGUIError(w, newGUIError(http.StatusBadRequest, err.Error(), "alias_unsupported"))
		return
	}
	homeDir, err := os.UserHomeDir()
	if err != nil {
		writeGUIError(w, newGUIError(http.StatusInternalServerError, i18n.T("error.alias.home", err), "alias_home"))
		return
	}
	rcFile := rcFileFor(os.Getenv("SHELL"), homeDir)
	if !toolAliasExists(rcFile, "tu") {
		writeJSON(w, http.StatusOK, guiAliasUninstallResponse{
			OK:      true,
			Removed: false,
			RCFile:  display.SanitizeControl(rcFile),
		})
		return
	}
	if err := removeAlias(rcFile, "tu"); err != nil {
		writeGUIError(w, newGUIError(http.StatusInternalServerError, err.Error(), "alias_write_failed"))
		return
	}
	writeJSON(w, http.StatusOK, guiAliasUninstallResponse{
		OK:      true,
		Removed: true,
		RCFile:  display.SanitizeControl(rcFile),
	})
}

// --- Completion -------------------------------------------------------------

type guiCompletionResponse struct {
	Shell  string `json:"shell"`
	Script string `json:"script"`
}

func (b *guiBackend) handleCompletion(w http.ResponseWriter, r *http.Request, cfg *config.Config, cfgPath string) {
	shell := strings.TrimSpace(r.URL.Query().Get("shell"))
	var buf bytes.Buffer
	var err error
	switch shell {
	case "bash":
		err = rootCmd.GenBashCompletionV2(&buf, true)
	case "zsh":
		err = rootCmd.GenZshCompletion(&buf)
	case "fish":
		err = rootCmd.GenFishCompletion(&buf, true)
	case "powershell":
		err = rootCmd.GenPowerShellCompletionWithDesc(&buf)
	default:
		writeGUIError(w, newGUIError(http.StatusBadRequest, i18n.T("error.completion.unsupported", shell), "unsupported_shell"))
		return
	}
	if err != nil {
		writeGUIError(w, newGUIError(http.StatusInternalServerError, err.Error(), "completion_failed"))
		return
	}
	writeJSON(w, http.StatusOK, guiCompletionResponse{Shell: shell, Script: buf.String()})
}

// --- Account JSON export / import -------------------------------------------

type guiExportResponse struct {
	Accounts []ExportAccount `json:"accounts"`
}

func (b *guiBackend) handleAccountsExport(w http.ResponseWriter, r *http.Request, cfg *config.Config, cfgPath string) {
	accounts := make([]ExportAccount, 0)
	for _, pa := range cfg.AllAccounts() {
		accounts = append(accounts, ExportAccount{
			Provider: display.SanitizeControl(pa.ProviderID),
			Name:     display.SanitizeControl(pa.Account),
			KeyID:    display.SanitizeControl(pa.Data.KeyID),
		})
	}
	writeJSON(w, http.StatusOK, guiExportResponse{Accounts: accounts})
}

type guiImportJSONRequest struct {
	Data string `json:"data"`
}

type guiImportJSONResult struct {
	Provider       string `json:"provider"`
	AccountDisplay string `json:"account_display"`
	Status         string `json:"status"`
	Message        string `json:"message"`
}

type guiImportJSONResponse struct {
	Imported int                   `json:"imported"`
	Skipped  int                   `json:"skipped"`
	Results  []guiImportJSONResult `json:"results"`
}

func (b *guiBackend) handleAccountsImportJSON(w http.ResponseWriter, r *http.Request, cfg *config.Config, cfgPath string) {
	var req guiImportJSONRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	var importData ImportData
	if err := json.Unmarshal([]byte(req.Data), &importData); err != nil {
		writeGUIError(w, newGUIError(http.StatusBadRequest, i18n.T("error.account.import_parse", err), "import_parse"))
		return
	}
	if len(importData.Accounts) == 0 {
		writeGUIError(w, newGUIError(http.StatusBadRequest, i18n.T("error.account.import_no_accounts"), "import_no_accounts"))
		return
	}

	results := make([]guiImportJSONResult, 0, len(importData.Accounts))
	imported, skipped := 0, 0
	for _, entry := range importData.Accounts {
		providerID := entry.Provider
		if providerID == "" {
			providerID = "opencode" // legacy exports were opencode keys
		}
		maskedName := display.SanitizeControl(display.MaskAccount(entry.Name))
		result := guiImportJSONResult{
			Provider:       display.SanitizeControl(providerID),
			AccountDisplay: maskedName,
			Status:         "skipped",
		}
		skip := func(msg string) {
			skipped++
			result.Message = display.SanitizeControl(guiRedactSecret(msg, entry.APIKey))
			results = append(results, result)
		}
		if entry.Name == "" || entry.APIKey == "" {
			skip(i18n.T("output.account.import.skipping_invalid", maskedName))
			continue
		}
		if !validAccountName(entry.Name) {
			skip(i18n.T("output.account.import.skipping_chars", maskedName))
			continue
		}
		accounts, _, err := cfg.FindProvider(providerID)
		if err != nil {
			skip(i18n.T("output.account.import.skipping_provider", maskedName, display.SanitizeControl(providerID)))
			continue
		}
		if _, exists := accounts[entry.Name]; exists {
			skip(i18n.T("output.account.import.skipping_existing", display.SanitizeControl(providerID), maskedName))
			continue
		}
		if err := auth.StoreAPIKey("token-usage", providerID+"/"+entry.Name, entry.APIKey); err != nil {
			skip(i18n.T("output.account.import.skipping_storage", maskedName, err))
			continue
		}
		acc := config.Account{
			Source:    config.SourceManual,
			KeyID:     auth.ExtractKeyID(entry.APIKey),
			CreatedAt: timeNow(),
		}
		var restore func()
		if p, ok := cfg.Providers[providerID]; ok {
			before := clonePresetProvider(p)
			if p.Accounts == nil {
				p.Accounts = map[string]config.Account{}
			}
			p.Accounts[entry.Name] = acc
			if p.DefaultAccount == "" && !nativeLoginPreset(providerID) {
				p.DefaultAccount = entry.Name
			}
			cfg.Providers[providerID] = p
			restore = func() { cfg.Providers[providerID] = before }
		} else if c, ok := cfg.Custom[providerID]; ok {
			before := cloneCustomProvider(c)
			if c.Accounts == nil {
				c.Accounts = map[string]config.Account{}
			}
			c.Accounts[entry.Name] = acc
			if c.DefaultAccount == "" {
				c.DefaultAccount = entry.Name
			}
			cfg.Custom[providerID] = c
			restore = func() { cfg.Custom[providerID] = before }
		}
		if err := config.SaveConfig(cfg, cfgPath); err != nil {
			if restore != nil {
				restore()
			}
			_ = auth.DeleteAPIKey("token-usage", providerID+"/"+entry.Name)
			skip(i18n.T("output.account.import.skipping_config", maskedName, err))
			continue
		}
		imported++
		result.Status = "imported"
		result.Message = ""
		results = append(results, result)
	}
	writeJSON(w, http.StatusOK, guiImportJSONResponse{
		Imported: imported,
		Skipped:  skipped,
		Results:  results,
	})
}

// --- Provider definition (no account) ---------------------------------------

type guiProviderAddRequest struct {
	ProviderID  string `json:"provider_id"`
	QueryType   string `json:"query_type"`
	BaseURL     string `json:"base_url"`
	DisplayName string `json:"display_name"`
}

type guiProviderAddResponse struct {
	OK         bool   `json:"ok"`
	ProviderID string `json:"provider_id"`
	Display    string `json:"display"`
}

func (b *guiBackend) handleProviderAdd(w http.ResponseWriter, r *http.Request, cfg *config.Config, cfgPath string) {
	var req guiProviderAddRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	providerID := strings.TrimSpace(req.ProviderID)
	queryType := strings.TrimSpace(req.QueryType)
	baseURL := strings.TrimSuffix(strings.TrimSpace(req.BaseURL), "/")
	displayName := display.SanitizeControl(strings.TrimSpace(req.DisplayName))

	if providerID == "" || !validProviderID(providerID) {
		writeGUIError(w, newGUIError(http.StatusBadRequest, i18n.T("gui.api.provider_id_invalid"), "provider_id_invalid"))
		return
	}
	if _, ok := cfg.Providers[providerID]; ok || isPresetProviderID(providerID) {
		writeGUIError(w, newGUIError(http.StatusBadRequest, i18n.T("error.provider.name_conflicts", providerID), "name_conflicts"))
		return
	}
	if _, ok := cfg.Custom[providerID]; ok {
		writeGUIError(w, newGUIError(http.StatusBadRequest, i18n.T("error.provider.custom_exists", providerID), "custom_exists"))
		return
	}
	if queryType == "" || !guiBuiltinKeyQuery(queryType) {
		msg := i18n.T("error.provider.unknown_query_type", queryType, strings.Join(provider.BuiltinKeyQueries, ", "))
		writeGUIError(w, newGUIError(http.StatusBadRequest, msg, "unknown_query_type"))
		return
	}
	if baseURL == "" {
		writeGUIError(w, newGUIError(http.StatusBadRequest, i18n.T("provider.vendors.openai.base_url_required"), "base_url_required"))
		return
	}
	if eq, ok := findEquivalentProvider(cfg, providerTemplate{QueryType: queryType, BaseURL: baseURL}); ok {
		msg := i18n.T("error.provider.equivalent_exists", eq, eq)
		writeGUIError(w, newGUIError(http.StatusBadRequest, msg, "equivalent_exists"))
		return
	}
	cfg.Custom[providerID] = config.CustomProvider{
		QueryType:   queryType,
		BaseURL:     baseURL,
		DisplayName: displayName,
		Enabled:     true,
		Accounts:    map[string]config.Account{},
	}
	if err := config.SaveConfig(cfg, cfgPath); err != nil {
		writeGUIError(w, guiSaveError(err))
		return
	}
	writeJSON(w, http.StatusOK, guiProviderAddResponse{
		OK:         true,
		ProviderID: display.SanitizeControl(providerID),
		Display:    display.SanitizeControl(providerDisplayName(cfg, providerID)),
	})
}
