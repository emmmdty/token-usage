package cmd

import (
	"net/http"
	"strings"

	"github.com/emmmdty/token-usage/internal/auth"
	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/display"
	"github.com/emmmdty/token-usage/internal/i18n"
	"github.com/emmmdty/token-usage/internal/provider"
)

// registerExtraRoutes mounts the parity endpoints (Codex, agy, maintenance,
// jobs) on the GUI API mux. It must be called before the catch-all handler.
func (b *guiBackend) registerExtraRoutes(mux *http.ServeMux) {
	getJob := b.endpoint(http.MethodGet, false, false, b.handleJobGet)
	cancelJob := b.endpoint(http.MethodPost, false, false, b.handleJobCancel)
	inputJob := b.endpoint(http.MethodPost, false, false, b.handleJobInput)
	mux.HandleFunc("/api/v1/jobs/", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/cancel") {
			cancelJob(w, r)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/input") {
			inputJob(w, r)
			return
		}
		getJob(w, r)
	})

	mux.HandleFunc("/api/v1/codex", b.endpoint(http.MethodGet, false, false, b.handleCodexOverview))
	mux.HandleFunc("/api/v1/codex/reset-credits", b.endpoint(http.MethodGet, false, false, b.handleCodexResetCredits))
	mux.HandleFunc("/api/v1/actions/codex/adopt", b.endpoint(http.MethodPost, false, true, b.handleCodexAdopt))
	mux.HandleFunc("/api/v1/actions/codex/login", b.endpoint(http.MethodPost, false, true, b.handleCodexLogin))
	mux.HandleFunc("/api/v1/actions/codex/eval", b.endpoint(http.MethodPost, false, true, b.handleCodexEval))
	mux.HandleFunc("/api/v1/codex/sessions", b.endpoint(http.MethodGet, false, false, b.handleCodexSessionsStatus))
	mux.HandleFunc("/api/v1/actions/codex/sessions/unscope", b.endpoint(http.MethodPost, false, true, b.handleCodexSessionsUnscope))
	mux.HandleFunc("/api/v1/actions/codex/sessions/repair", b.endpoint(http.MethodPost, false, true, b.handleCodexSessionsRepair))
	mux.HandleFunc("/api/v1/actions/codex/sessions/restore", b.endpoint(http.MethodPost, false, true, b.handleCodexSessionsRestore))

	mux.HandleFunc("/api/v1/agy", b.endpoint(http.MethodGet, false, false, b.handleAgyOverview))
	mux.HandleFunc("/api/v1/actions/agy/adopt", b.endpoint(http.MethodPost, false, true, b.handleAgyAdopt))
	mux.HandleFunc("/api/v1/actions/agy/login", b.endpoint(http.MethodPost, false, true, b.handleAgyLogin))

	mux.HandleFunc("/api/v1/update/check", b.endpoint(http.MethodGet, false, false, b.handleUpdateCheck))
	mux.HandleFunc("/api/v1/actions/update/install", b.endpoint(http.MethodPost, false, true, b.handleUpdateInstall))
	mux.HandleFunc("/api/v1/alias", b.endpoint(http.MethodGet, false, false, b.handleAliasGet))
	mux.HandleFunc("/api/v1/actions/alias/install", b.endpoint(http.MethodPost, false, true, b.handleAliasInstall))
	mux.HandleFunc("/api/v1/actions/alias/uninstall", b.endpoint(http.MethodPost, false, true, b.handleAliasUninstall))
	mux.HandleFunc("/api/v1/completion", b.endpoint(http.MethodGet, false, false, b.handleCompletion))
	mux.HandleFunc("/api/v1/accounts/export", b.endpoint(http.MethodGet, false, false, b.handleAccountsExport))
	mux.HandleFunc("/api/v1/actions/accounts/import-json", b.endpoint(http.MethodPost, false, true, b.handleAccountsImportJSON))
	mux.HandleFunc("/api/v1/actions/providers/add", b.endpoint(http.MethodPost, false, true, b.handleProviderAdd))
	mux.HandleFunc("/api/v1/actions/accounts/add-from-opencode", b.endpoint(http.MethodPost, false, true, b.handleAddFromOpenCode))
}

// --- POST /api/v1/actions/accounts/add-from-opencode ------------------------

type guiAddFromOpenCodeRequest struct {
	ProviderID    string `json:"provider_id"`
	Account       string `json:"account"`
	OpenCodeEntry string `json:"opencode_entry"`
}

func (b *guiBackend) handleAddFromOpenCode(w http.ResponseWriter, r *http.Request, cfg *config.Config, cfgPath string) {
	var req guiAddFromOpenCodeRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	providerID := strings.TrimSpace(req.ProviderID)
	accountName := strings.TrimSpace(req.Account)
	entry := strings.TrimSpace(req.OpenCodeEntry)
	if providerID == "" || entry == "" {
		writeGUIError(w, guiBadRequest())
		return
	}
	if !validAccountName(accountName) {
		writeGUIError(w, newGUIError(http.StatusBadRequest, i18n.T("gui.api.account_name_invalid"), "account_name_invalid"))
		return
	}
	if _, ok := cfg.Providers[providerID]; ok {
		writeGUIError(w, newGUIError(http.StatusBadRequest, i18n.T("error.account.opencode_auth_custom_only"), "not_supported"))
		return
	}
	custom, ok := cfg.Custom[providerID]
	if !ok {
		writeGUIError(w, newGUIError(http.StatusNotFound, i18n.T("gui.api.provider_not_found"), "provider_not_found"))
		return
	}
	if _, exists := custom.Accounts[accountName]; exists {
		writeGUIError(w, newGUIError(http.StatusBadRequest, i18n.T("gui.api.account_exists"), "account_exists"))
		return
	}
	key, err := opencodeAuthKey(entry)
	if err != nil {
		writeGUIError(w, newGUIError(http.StatusBadRequest, err.Error(), "opencode_key_failed"))
		return
	}
	q, ok := provider.LookupKeyQuery(custom.QueryType)
	if !ok {
		writeGUIError(w, guiProviderNotSupported())
		return
	}
	if _, err := q(key, custom.BaseURL); err != nil {
		writeGUIError(w, newGUIError(http.StatusBadRequest, guiRedactSecret(err.Error(), key), "validation_failed"))
		return
	}
	if custom.Accounts == nil {
		custom.Accounts = map[string]config.Account{}
	}
	custom.Accounts[accountName] = config.Account{
		Source:       config.SourceLocal,
		KeyID:        auth.ExtractKeyID(key),
		OpencodeAuth: entry,
		CreatedAt:    timeNow(),
		LastVerified: timeNow(),
	}
	custom.Enabled = true
	if custom.DefaultAccount == "" {
		custom.DefaultAccount = accountName
	}
	cfg.Custom[providerID] = custom
	if err := config.SaveConfig(cfg, cfgPath); err != nil {
		writeGUIError(w, guiSaveError(err))
		return
	}
	writeJSON(w, http.StatusOK, guiAddAccountResponse{
		OK:              true,
		ProviderID:      providerID,
		ProviderDisplay: display.SanitizeControl(providerDisplayName(cfg, providerID)),
		Account:         accountName,
		AccountDisplay:  display.SanitizeControl(display.MaskAccount(accountName)),
	})
}
