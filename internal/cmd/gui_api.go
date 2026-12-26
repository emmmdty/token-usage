package cmd

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/emmmdty/token-usage/internal/auth"
	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/display"
	"github.com/emmmdty/token-usage/internal/i18n"
	"github.com/emmmdty/token-usage/internal/localtools"
	"github.com/emmmdty/token-usage/internal/provider"
	"github.com/emmmdty/token-usage/internal/usagehistory"
	"github.com/emmmdty/token-usage/internal/version"
)

const guiMaxBodyBytes = 64 << 10

// guiBackend holds the process-wide state shared by GUI API requests: a
// mutex serialising quota queries (the provider force-refresh flag is global),
// a write mutex for config/credential mutations, and a mutex keeping
// auth-global configuration consistent across requests.
type guiBackend struct {
	baseCtx    context.Context
	desktopApp bool

	quotaMu sync.Mutex
	writeMu sync.Mutex
	authMu  sync.Mutex

	jobsMu sync.Mutex
	jobs   map[string]*guiJob
	jobSeq uint64
}

func guiRedactSecret(msg, secret string) string {
	if secret == "" {
		return msg
	}
	return strings.ReplaceAll(msg, secret, "[redacted]")
}

type guiAPIError struct {
	Status  int
	Message string
	Code    string
}

func (e *guiAPIError) Error() string { return e.Message }

func newGUIError(status int, message, code string) *guiAPIError {
	return &guiAPIError{Status: status, Message: message, Code: code}
}

func writeGUIError(w http.ResponseWriter, err *guiAPIError) {
	if err == nil {
		err = newGUIError(http.StatusInternalServerError, i18n.T("gui.api.bad_request"), "error")
	}
	msg := display.SanitizeControl(err.Message)
	if msg == "" {
		msg = i18n.T("gui.api.bad_request")
	}
	writeAPIError(w, err.Status, msg, err.Code)
}

func writeAPIError(w http.ResponseWriter, status int, message, code string) {
	writeJSON(w, status, struct {
		Error string `json:"error"`
		Code  string `json:"code,omitempty"`
	}{
		Error: display.SanitizeControl(message),
		Code:  code,
	})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func decodeJSONBody(w http.ResponseWriter, r *http.Request, dst any) bool {
	data, err := io.ReadAll(io.LimitReader(r.Body, guiMaxBodyBytes+1))
	if err != nil || len(data) > guiMaxBodyBytes {
		writeAPIError(w, http.StatusBadRequest, i18n.T("gui.api.bad_request"), "bad_request")
		return false
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return true
	}
	if err := json.Unmarshal(data, dst); err != nil {
		writeAPIError(w, http.StatusBadRequest, i18n.T("gui.api.bad_request"), "bad_request")
		return false
	}
	return true
}

// configureAuthAndLocked applies the config's master-password mode and
// reports whether the vault currently needs unlocking. The lock serialises
// auth-global updates with unlock/doctor requests.
func (b *guiBackend) configureAuthAndLocked(cfg *config.Config) bool {
	b.authMu.Lock()
	defer b.authMu.Unlock()
	configureAuthFromConfig(cfg)
	return auth.IsMasterPasswordLocked()
}

// endpoint wraps a route with method checking, config loading, auth setup,
// optional write serialisation, and the master-password gate.
func (b *guiBackend) endpoint(method string, whitelisted, write bool, fn func(http.ResponseWriter, *http.Request, *config.Config, string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != method {
			w.Header().Set("Allow", method)
			writeAPIError(w, http.StatusMethodNotAllowed, i18n.T("gui.api.bad_request"), "method_not_allowed")
			return
		}
		if write {
			b.writeMu.Lock()
			defer b.writeMu.Unlock()
		}
		cfgPath, err := getConfigPath()
		if err != nil {
			writeAPIError(w, http.StatusInternalServerError, i18n.T("gui.api.config_load_failed"), "config_load_failed")
			return
		}
		cfg, err := config.LoadConfig(cfgPath)
		if err != nil {
			writeAPIError(w, http.StatusInternalServerError, i18n.T("gui.api.config_load_failed"), "config_load_failed")
			return
		}
		locked := b.configureAuthAndLocked(cfg)
		if !whitelisted && locked {
			writeAPIError(w, http.StatusLocked, i18n.T("gui.api.master_password_locked"), "master_password_locked")
			return
		}
		fn(w, r, cfg, cfgPath)
	}
}

func (b *guiBackend) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/meta", b.endpoint(http.MethodGet, true, false, b.handleMeta))
	mux.HandleFunc("/api/v1/session/unlock", b.endpoint(http.MethodPost, true, false, b.handleUnlock))
	mux.HandleFunc("/api/v1/quota", b.endpoint(http.MethodGet, false, false, b.handleQuota))
	mux.HandleFunc("/api/v1/quota/cached", b.endpoint(http.MethodGet, false, false, b.handleQuotaCached))
	mux.HandleFunc("/api/v1/quota/stream", b.endpoint(http.MethodGet, false, false, b.handleQuotaStream))
	mux.HandleFunc("/api/v1/actions/preferences/accounts", b.endpoint(http.MethodPost, false, true, b.handleAccountPreferences))
	mux.HandleFunc("/api/v1/autostart", b.endpoint(http.MethodGet, true, false, b.handleAutostartStatus))
	mux.HandleFunc("/api/v1/actions/autostart", b.endpoint(http.MethodPost, false, true, b.handleAutostartSet))
	mux.HandleFunc("/api/v1/accounts", b.endpoint(http.MethodGet, false, false, b.handleAccounts))
	mux.HandleFunc("/api/v1/catalog", b.endpoint(http.MethodGet, true, false, b.handleCatalog))
	mux.HandleFunc("/api/v1/actions/import/scan", b.endpoint(http.MethodPost, false, false, b.handleImportScan))
	mux.HandleFunc("/api/v1/actions/import/apply", b.endpoint(http.MethodPost, false, true, b.handleImportApply))
	mux.HandleFunc("/api/v1/actions/accounts/add-key", b.endpoint(http.MethodPost, false, true, b.handleAddKey))
	mux.HandleFunc("/api/v1/actions/accounts/add-cli", b.endpoint(http.MethodPost, false, true, b.handleAddCLI))
	mux.HandleFunc("/api/v1/actions/accounts/rename", b.endpoint(http.MethodPost, false, true, b.handleRename))
	mux.HandleFunc("/api/v1/actions/accounts/default", b.endpoint(http.MethodPost, false, true, b.handleSetDefault))
	mux.HandleFunc("/api/v1/actions/accounts/remove", b.endpoint(http.MethodPost, false, true, b.handleRemoveAccount))
	mux.HandleFunc("/api/v1/actions/accounts/switch", b.endpoint(http.MethodPost, false, true, b.handleSwitch))
	mux.HandleFunc("/api/v1/actions/providers/enable", b.endpoint(http.MethodPost, false, true, b.handleProviderEnable))
	mux.HandleFunc("/api/v1/actions/providers/remove", b.endpoint(http.MethodPost, false, true, b.handleProviderRemove))
	mux.HandleFunc("/api/v1/actions/settings/language", b.endpoint(http.MethodPost, true, true, b.handleLanguage))
	mux.HandleFunc("/api/v1/actions/settings/thresholds", b.endpoint(http.MethodPost, false, true, b.handleThresholds))
	mux.HandleFunc("/api/v1/bindings", b.endpoint(http.MethodGet, false, false, b.handleBindingsList))
	mux.HandleFunc("/api/v1/actions/bindings/set", b.endpoint(http.MethodPost, false, true, b.handleBindingsSet))
	mux.HandleFunc("/api/v1/actions/bindings/remove", b.endpoint(http.MethodPost, false, true, b.handleBindingsRemove))
	mux.HandleFunc("/api/v1/actions/bindings/apply", b.endpoint(http.MethodPost, false, true, b.handleBindingsApply))
	mux.HandleFunc("/api/v1/doctor", b.handleDoctor)
	b.registerExtraRoutes(mux)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		writeAPIError(w, http.StatusNotFound, i18n.T("gui.api.bad_request"), "not_found")
	})
	return mux
}

// --- GET /api/v1/meta -------------------------------------------------------

type guiThresholds struct {
	Warning int `json:"warning"`
	Danger  int `json:"danger"`
}

type guiMetaResponse struct {
	Version                string            `json:"version"`
	Language               string            `json:"language"`
	Languages              []string          `json:"languages"`
	Platform               string            `json:"platform"`
	IsWSL                  bool              `json:"is_wsl"`
	DesktopApp             bool              `json:"desktop_app"`
	ConfigPath             string            `json:"config_path"`
	ConfigExists           bool              `json:"config_exists"`
	KeyringAvailable       bool              `json:"keyring_available"`
	MasterPasswordRequired bool              `json:"master_password_required"`
	Locked                 bool              `json:"locked"`
	FirstScanDone          bool              `json:"first_scan_done"`
	AccountCount           int               `json:"account_count"`
	Thresholds             guiThresholds     `json:"thresholds"`
	PinnedAccounts         []string          `json:"pinned_accounts"`
	HiddenAccounts         []string          `json:"hidden_accounts"`
	Messages               map[string]string `json:"messages"`
}

func (b *guiBackend) handleMeta(w http.ResponseWriter, r *http.Request, cfg *config.Config, cfgPath string) {
	cfgExists := false
	if _, err := os.Stat(cfgPath); err == nil {
		cfgExists = true
	}
	warning := cfg.ColorThresholds.Warning
	if warning == 0 {
		warning = 50
	}
	danger := cfg.ColorThresholds.Danger
	if danger == 0 {
		danger = 80
	}
	lang := i18n.GetLanguage()
	msgs := i18n.Messages(lang, "gui.")
	if msgs == nil {
		msgs = map[string]string{}
	}
	writeJSON(w, http.StatusOK, guiMetaResponse{
		Version:                version.Version,
		Language:               lang,
		Languages:              []string{"en", "zh"},
		Platform:               runtime.GOOS,
		IsWSL:                  localtools.IsWSL(),
		DesktopApp:             b.desktopApp,
		ConfigPath:             display.SanitizeControl(cfgPath),
		ConfigExists:           cfgExists,
		KeyringAvailable:       auth.IsKeyringAvailable(),
		MasterPasswordRequired: cfg.UseMasterPassword != nil && *cfg.UseMasterPassword,
		Locked:                 b.configureAuthAndLocked(cfg),
		FirstScanDone:          cfg.FirstScanDone,
		AccountCount:           len(unifiedAccountRefs(cfg, "")),
		Thresholds:             guiThresholds{Warning: warning, Danger: danger},
		PinnedAccounts:         cloneStringSliceNonNil(cfg.PinnedAccounts),
		HiddenAccounts:         cloneStringSliceNonNil(cfg.HiddenAccounts),
		Messages:               msgs,
	})
}

// --- POST /api/v1/session/unlock -------------------------------------------

type guiUnlockRequest struct {
	Password string `json:"password"`
}

func (b *guiBackend) handleUnlock(w http.ResponseWriter, r *http.Request, cfg *config.Config, cfgPath string) {
	var req guiUnlockRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	if req.Password == "" {
		writeAPIError(w, http.StatusBadRequest, i18n.T("gui.api.master_password_empty"), "master_password_empty")
		return
	}
	b.authMu.Lock()
	err := auth.SubmitMasterPassword(req.Password)
	b.authMu.Unlock()
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, i18n.T("gui.api.master_password_invalid"), "master_password_invalid")
		return
	}
	writeJSON(w, http.StatusOK, struct {
		OK     bool `json:"ok"`
		Locked bool `json:"locked"`
	}{OK: true, Locked: false})
}

// --- GET /api/v1/quota ------------------------------------------------------

type guiQuotaResponse struct {
	Version        string                          `json:"version"`
	Cached         bool                            `json:"cached,omitempty"`
	FetchedAt      string                          `json:"fetched_at,omitempty"`
	Accounts       []accountResult                 `json:"accounts"`
	Runways        map[string]*usagehistory.Runway `json:"runways,omitempty"`
	PinnedAccounts []string                        `json:"pinned_accounts,omitempty"`
	HiddenAccounts []string                        `json:"hidden_accounts,omitempty"`
}

func sanitizeGUIQuotaResult(r accountResult) accountResult {
	out := r
	out.Provider = display.SanitizeControl(r.Provider)
	out.ProviderCode = display.SanitizeControl(r.ProviderCode)
	out.ProviderDisplay = display.SanitizeControl(r.ProviderDisplay)
	out.ProviderShort = display.SanitizeControl(r.ProviderShort)
	out.Mode = display.SanitizeControl(r.Mode)
	out.Account = display.SanitizeControl(r.Account)
	out.AccountDisplay = display.SanitizeControl(r.AccountDisplay)
	out.Name = display.SanitizeControl(r.Name)
	out.PlanType = display.SanitizeControl(r.PlanType)
	out.Error = display.SanitizeControl(r.Error)
	if r.Usage != nil {
		u := *r.Usage
		u.Note = display.SanitizeControl(u.Note)
		u.Account = display.SanitizeControl(display.MaskAccount(u.Account))
		out.Usage = &u
	}
	return out
}

func (b *guiBackend) handleQuota(w http.ResponseWriter, r *http.Request, cfg *config.Config, cfgPath string) {
	refresh := r.URL.Query().Get("refresh") == "1"

	b.quotaMu.Lock()
	defer b.quotaMu.Unlock()
	provider.SetForceRefresh(refresh)
	defer provider.SetForceRefresh(false)

	results, err := fetchAndRender(cfg, "", "", true)
	if err != nil {
		msg := display.SanitizeControl(err.Error())
		if msg == "" {
			msg = i18n.T("gui.api.bad_request")
		}
		writeAPIError(w, http.StatusInternalServerError, msg, "quota_fetch_failed")
		return
	}
	accounts := make([]accountResult, 0, len(results))
	for _, res := range results {
		accounts = append(accounts, sanitizeGUIQuotaResult(res))
	}
	writeJSON(w, http.StatusOK, guiQuotaResponse{
		Version:        "2",
		FetchedAt:      time.Now().UTC().Format(time.RFC3339),
		Accounts:       accounts,
		Runways:        computeRunwaysForAccounts(accounts, time.Now().UTC()),
		PinnedAccounts: cloneStringSliceNonNil(cfg.PinnedAccounts),
		HiddenAccounts: cloneStringSliceNonNil(cfg.HiddenAccounts),
	})
}

// --- GET /api/v1/accounts ---------------------------------------------------

type guiAccount struct {
	Provider          string `json:"provider"`
	Account           string `json:"account"`
	AccountDisplay    string `json:"account_display"`
	Identity          string `json:"identity"`
	Source            string `json:"source"`
	SourceLabel       string `json:"source_label"`
	Status            string `json:"status"`
	StatusLabel       string `json:"status_label"`
	LastVerified      string `json:"last_verified"`
	LastVerifiedLabel string `json:"last_verified_label"`
	KeyID             string `json:"key_id"`
	Default           bool   `json:"default"`
	Active            bool   `json:"active"`
	Managed           bool   `json:"managed"`
	ManagedProvider   string `json:"managed_provider"`
	Plan              string `json:"plan"`
}

type guiAccountProvider struct {
	ID         string       `json:"id"`
	Display    string       `json:"display"`
	Short      string       `json:"short"`
	Mode       string       `json:"mode"`
	Enabled    bool         `json:"enabled"`
	Custom     bool         `json:"custom"`
	AcceptsKey bool         `json:"accepts_key"`
	CLILogin   bool         `json:"cli_login"`
	Accounts   []guiAccount `json:"accounts"`
}

type guiAccountsResponse struct {
	Providers     []guiAccountProvider `json:"providers"`
	TotalAccounts int                  `json:"total_accounts"`
}

func guiProviderAcceptsKey(cfg *config.Config, id string) bool {
	if c, ok := cfg.Custom[id]; ok {
		_, ok := provider.LookupKeyQuery(c.QueryType)
		return ok
	}
	switch id {
	case "opencode", "claude", "codex":
		return true
	}
	return false
}

func guiProviderIsCLILogin(id string) bool {
	switch id {
	case "antigravity", "volcengine", "bailian":
		return true
	}
	return false
}

func (b *guiBackend) handleAccounts(w http.ResponseWriter, r *http.Request, cfg *config.Config, cfgPath string) {
	allIDs := configuredProviderIDs(cfg)
	seenID := make(map[string]bool, len(allIDs))
	for _, id := range allIDs {
		seenID[id] = true
	}
	// Include managed-snapshot providers even if omitted from a hand-edited
	// config so GET /accounts stays aligned with GET /meta account_count.
	for _, managedID := range []string{"codex", "antigravity"} {
		if !seenID[managedID] && len(managedAccountRefs(cfg, managedID)) > 0 {
			allIDs = append(allIDs, managedID)
			seenID[managedID] = true
		}
	}

	ids := make([]string, 0, len(allIDs))
	for _, group := range groupProviderIDs(cfg, allIDs) {
		ids = append(ids, group.IDs...)
	}
	providers := make([]guiAccountProvider, 0, len(ids))
	total := 0
	for _, id := range ids {
		var (
			enabled    bool
			custom     bool
			cfgAccount map[string]config.Account
		)
		if p, ok := cfg.Providers[id]; ok {
			enabled = p.Enabled
			cfgAccount = p.Accounts
		} else if c, ok := cfg.Custom[id]; ok {
			enabled = c.Enabled
			custom = true
			cfgAccount = c.Accounts
		}
		refs := unifiedAccountRefs(cfg, id)
		accounts := make([]guiAccount, 0, len(refs))
		for _, ref := range refs {
			var acc config.Account
			if !ref.Managed {
				acc = cfgAccount[ref.Account]
			}
			sourceCode := config.SourceManual
			if acc.Source != "" {
				sourceCode = acc.Source
			}
			statusCode := "unverified"
			lastVerified := ""
			lastVerifiedLabel := i18n.T("output.account.list.never")
			plan := acc.Plan
			if ref.Managed {
				sourceCode = "managed"
				statusCode = "managed"
				plan = ref.Plan
			} else if !acc.LastVerified.IsZero() {
				lastVerified = acc.LastVerified.UTC().Format(time.RFC3339)
				lastVerifiedLabel = formatRelativeTime(acc.LastVerified)
				if time.Since(acc.LastVerified) < 24*time.Hour {
					statusCode = "ok"
				} else {
					statusCode = "stale"
				}
			}
			isActive := ref.Active
			if !isActive && !ref.Managed && acc.Source == config.SourceLocal && acc.LocalTool == "opencode" {
				isActive = localtools.IsActive(acc)
			}
			accounts = append(accounts, guiAccount{
				Provider:          display.SanitizeControl(id),
				Account:           display.SanitizeControl(ref.Account),
				AccountDisplay:    display.SanitizeControl(display.MaskAccount(ref.Account)),
				Identity:          display.SanitizeControl(ref.Identity),
				Source:            sourceCode,
				SourceLabel:       display.SanitizeControl(ref.Source),
				Status:            statusCode,
				StatusLabel:       display.SanitizeControl(ref.Status),
				LastVerified:      lastVerified,
				LastVerifiedLabel: display.SanitizeControl(lastVerifiedLabel),
				KeyID:             display.SanitizeControl(acc.KeyID),
				Default:           ref.Default,
				Active:            isActive,
				Managed:           ref.Managed,
				ManagedProvider:   display.SanitizeControl(ref.ManagedProvider),
				Plan:              display.SanitizeControl(plan),
			})
		}
		total += len(accounts)
		providers = append(providers, guiAccountProvider{
			ID:         display.SanitizeControl(id),
			Display:    display.SanitizeControl(providerDisplayName(cfg, id)),
			Short:      display.SanitizeControl(providerShortName(cfg, id)),
			Mode:       string(providerModeOf(cfg, id)),
			Enabled:    enabled,
			Custom:     custom,
			AcceptsKey: guiProviderAcceptsKey(cfg, id),
			CLILogin:   guiProviderIsCLILogin(id),
			Accounts:   accounts,
		})
	}
	writeJSON(w, http.StatusOK, guiAccountsResponse{Providers: providers, TotalAccounts: total})
}

// --- GET /api/v1/catalog ----------------------------------------------------

type guiCatalogExisting struct {
	ID      string `json:"id"`
	Display string `json:"display"`
	Mode    string `json:"mode"`
	KeyHint string `json:"key_hint"`
	Custom  bool   `json:"custom"`
}

type guiCatalogTemplate struct {
	TemplateID  string `json:"template_id"`
	Display     string `json:"display"`
	Vendor      string `json:"vendor"`
	Mode        string `json:"mode"`
	Region      string `json:"region"`
	QueryType   string `json:"query_type"`
	BaseURL     string `json:"base_url"`
	SuggestedID string `json:"suggested_id"`
	KeyHint     string `json:"key_hint"`
}

type guiCatalogCustom struct {
	QueryType string `json:"query_type"`
}

type guiCatalogCLI struct {
	ID        string   `json:"id"`
	Display   string   `json:"display"`
	Mode      string   `json:"mode"`
	Available bool     `json:"available"`
	Plans     []string `json:"plans"`
}

type guiCatalogResponse struct {
	Existing  []guiCatalogExisting `json:"existing"`
	Templates []guiCatalogTemplate `json:"templates"`
	Custom    guiCatalogCustom     `json:"custom"`
	CLI       []guiCatalogCLI      `json:"cli"`
}

func (b *guiBackend) handleCatalog(w http.ResponseWriter, r *http.Request, cfg *config.Config, cfgPath string) {
	existing := make([]guiCatalogExisting, 0)
	for _, group := range groupProviderIDs(cfg, configuredProviderIDs(cfg)) {
		for _, id := range group.IDs {
			if !guiProviderAcceptsKey(cfg, id) {
				continue
			}
			_, isCustom := cfg.Custom[id]
			existing = append(existing, guiCatalogExisting{
				ID:      display.SanitizeControl(id),
				Display: display.SanitizeControl(providerDisplayName(cfg, id)),
				Mode:    string(providerModeOf(cfg, id)),
				KeyHint: display.SanitizeControl(providerKeyHint(cfg, id)),
				Custom:  isCustom,
			})
		}
	}

	templates := make([]guiCatalogTemplate, 0)
	for _, t := range availableTemplatesForAdd(cfg) {
		keyHint := ""
		if t.KeyHintKey != "" {
			keyHint = i18n.T(t.KeyHintKey)
		}
		templates = append(templates, guiCatalogTemplate{
			TemplateID:  display.SanitizeControl(t.ID),
			Display:     display.SanitizeControl(t.DisplayName()),
			Vendor:      display.SanitizeControl(t.Vendor),
			Mode:        string(t.Mode),
			Region:      string(t.Region),
			QueryType:   display.SanitizeControl(t.QueryType),
			BaseURL:     display.SanitizeControl(t.BaseURL),
			SuggestedID: display.SanitizeControl(t.ID),
			KeyHint:     display.SanitizeControl(keyHint),
		})
	}

	cli := []guiCatalogCLI{
		{
			ID:        "antigravity",
			Display:   display.SanitizeControl(providerDisplayName(cfg, "antigravity")),
			Mode:      string(providerModeTokenPlan),
			Available: antigravityAvailable(),
			Plans:     []string{},
		},
		{
			ID:        "volcengine",
			Display:   display.SanitizeControl(providerDisplayName(cfg, "volcengine")),
			Mode:      string(providerModeCodingPlan),
			Available: arkcliAvailable(),
			Plans:     []string{provider.PlanCoding, provider.PlanAgent},
		},
		{
			ID:        "bailian",
			Display:   display.SanitizeControl(providerDisplayName(cfg, "bailian")),
			Mode:      string(providerModeCodingPlan),
			Available: bailianAvailable(),
			Plans:     []string{},
		},
	}

	writeJSON(w, http.StatusOK, guiCatalogResponse{
		Existing:  existing,
		Templates: templates,
		Custom:    guiCatalogCustom{QueryType: "openai-compatible"},
		CLI:       cli,
	})
}

// --- POST /api/v1/actions/import/scan & apply ------------------------------

type guiImportScanRequest struct {
	IncludeWindows *bool `json:"include_windows"`
}

type guiImportCandidate struct {
	ID              string `json:"id"`
	Tool            string `json:"tool"`
	ToolLabel       string `json:"tool_label"`
	Provider        string `json:"provider"`
	ProviderDisplay string `json:"provider_display"`
	Mode            string `json:"mode"`
	Account         string `json:"account"`
	AccountDisplay  string `json:"account_display"`
	Source          string `json:"source"`
	Kind            string `json:"kind"`
	KindLabel       string `json:"kind_label"`
	Active          bool   `json:"active"`
	Supported       bool   `json:"supported"`
	Reason          string `json:"reason"`
	SourcePath      string `json:"source_path"`
}

type guiImportScanResponse struct {
	IsWSL          bool                 `json:"is_wsl"`
	IncludeWindows bool                 `json:"include_windows"`
	Candidates     []guiImportCandidate `json:"candidates"`
	Notes          []string             `json:"notes"`
}

func guiEffectiveIncludeWindows(requested *bool, cfg *config.Config) bool {
	if requested != nil {
		return *requested
	}
	if cfg != nil && cfg.ScanWindows != nil {
		return *cfg.ScanWindows
	}
	return false
}

func guiImportCandidateID(c localtools.Candidate) string {
	active := "false"
	if c.Active {
		active = "true"
	}
	payload := strings.Join([]string{
		c.Tool,
		c.LocalRef,
		c.LocalHome,
		c.Target.ProviderID,
		c.Target.QueryType,
		c.Target.BaseURL,
		c.Target.Plan,
		c.AccountHint,
		active,
	}, "|")
	sum := sha256.Sum256([]byte(payload))
	return hex.EncodeToString(sum[:])
}

func guiImportProviderDisplay(cfg *config.Config, c localtools.Candidate) string {
	if c.Target.Preset {
		return presetDisplayName(c.Target.ProviderID, c.Target.Plan)
	}
	if _, ok := cfg.Custom[c.Target.ProviderID]; ok && c.Target.ProviderID != "" {
		return providerDisplayName(cfg, c.Target.ProviderID)
	}
	if existing, ok := findEquivalentProvider(cfg, providerTemplate{
		QueryType: c.Target.QueryType,
		BaseURL:   c.Target.BaseURL,
	}); ok {
		return providerDisplayName(cfg, existing)
	}
	if tmpl, ok := findTemplate(c.Target.QueryType, c.Target.BaseURL); ok {
		return tmpl.DisplayName()
	}
	if name := defaultCustomDisplayName(c.Target.QueryType); name != "" {
		return name
	}
	if c.Target.ProviderID != "" {
		return c.Target.ProviderID
	}
	return c.Target.QueryType
}

func guiImportProviderMode(cfg *config.Config, c localtools.Candidate) string {
	if c.Target.Preset {
		return string(providerModeOf(cfg, c.Target.ProviderID))
	}
	if _, ok := cfg.Custom[c.Target.ProviderID]; ok && c.Target.ProviderID != "" {
		return string(providerModeOf(cfg, c.Target.ProviderID))
	}
	if existing, ok := findEquivalentProvider(cfg, providerTemplate{
		QueryType: c.Target.QueryType,
		BaseURL:   c.Target.BaseURL,
	}); ok {
		return string(providerModeOf(cfg, existing))
	}
	if tmpl, ok := findTemplate(c.Target.QueryType, c.Target.BaseURL); ok {
		return string(tmpl.Mode)
	}
	return string(queryTypeMode(c.Target.QueryType))
}

func guiImportCandidateView(cfg *config.Config, c localtools.Candidate) guiImportCandidate {
	name := display.SanitizeControl(display.MaskAccount(c.AccountName()))
	return guiImportCandidate{
		ID:              guiImportCandidateID(c),
		Tool:            display.SanitizeControl(c.Tool),
		ToolLabel:       display.SanitizeControl(c.ToolLabel),
		Provider:        display.SanitizeControl(c.Target.ProviderID),
		ProviderDisplay: display.SanitizeControl(guiImportProviderDisplay(cfg, c)),
		Mode:            display.SanitizeControl(guiImportProviderMode(cfg, c)),
		Account:         name,
		AccountDisplay:  name,
		Source:          display.SanitizeControl(c.ToolLabel),
		Kind:            display.SanitizeControl(string(c.Kind)),
		KindLabel:       display.SanitizeControl(importKindLabel(string(c.Kind))),
		Active:          c.Active,
		Supported:       c.Supported,
		Reason:          display.SanitizeControl(c.Reason),
		SourcePath:      display.SanitizeControl(c.SourcePath),
	}
}

func (b *guiBackend) handleImportScan(w http.ResponseWriter, r *http.Request, cfg *config.Config, cfgPath string) {
	var req guiImportScanRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	includeWindows := guiEffectiveIncludeWindows(req.IncludeWindows, cfg)
	cands, diag := localtools.Scan(localtools.ScanOptions{IncludeWindows: includeWindows})
	notes := make([]string, 0, len(diag))
	for _, note := range diag {
		notes = append(notes, display.SanitizeControl(note))
	}
	views := make([]guiImportCandidate, 0, len(cands))
	for _, c := range cands {
		views = append(views, guiImportCandidateView(cfg, c))
	}
	writeJSON(w, http.StatusOK, guiImportScanResponse{
		IsWSL:          localtools.IsWSL(),
		IncludeWindows: includeWindows,
		Candidates:     views,
		Notes:          notes,
	})
}

type guiImportApplyRequest struct {
	IncludeWindows *bool    `json:"include_windows"`
	IDs            []string `json:"ids"`
	MarkDone       *bool    `json:"mark_done"`
}

type guiImportResult struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Status  string `json:"status"`
	Message string `json:"message"`
}

type guiImportApplyResponse struct {
	Added     int               `json:"added"`
	Refreshed int               `json:"refreshed"`
	Skipped   int               `json:"skipped"`
	Failed    int               `json:"failed"`
	Done      bool              `json:"done"`
	Results   []guiImportResult `json:"results"`
}

func (b *guiBackend) handleImportApply(w http.ResponseWriter, r *http.Request, cfg *config.Config, cfgPath string) {
	var req guiImportApplyRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	includeWindows := guiEffectiveIncludeWindows(req.IncludeWindows, cfg)
	cands, _ := localtools.Scan(localtools.ScanOptions{IncludeWindows: includeWindows})
	byID := make(map[string]localtools.Candidate, len(cands))
	for _, c := range cands {
		byID[guiImportCandidateID(c)] = c
	}

	type selectedItem struct {
		id    string
		cand  localtools.Candidate
		found bool
	}
	items := make([]selectedItem, 0, len(req.IDs))
	seen := make(map[string]bool, len(req.IDs))
	for _, id := range req.IDs {
		if seen[id] {
			continue
		}
		seen[id] = true
		if c, ok := byID[id]; ok {
			items = append(items, selectedItem{id: id, cand: c, found: true})
		} else {
			items = append(items, selectedItem{id: id})
		}
	}

	validation := make([]error, len(items))
	// Validation may query official-CLI providers (which read the global
	// force-refresh flag), so serialise the batch with quota fetches.
	b.quotaMu.Lock()
	var wg sync.WaitGroup
	sem := make(chan struct{}, 6)
	for i := range items {
		it := items[i]
		if !it.found || !it.cand.Supported {
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(idx int, c localtools.Candidate) {
			defer wg.Done()
			defer func() { <-sem }()
			validation[idx] = validateCandidate(c)
		}(i, it.cand)
	}
	wg.Wait()
	b.quotaMu.Unlock()

	added, refreshed, skipped, failed := 0, 0, 0, 0
	results := make([]guiImportResult, 0, len(items))
	for i, it := range items {
		if !it.found {
			skipped++
			id := display.SanitizeControl(it.id)
			results = append(results, guiImportResult{
				ID:      id,
				Label:   id,
				Status:  "skipped",
				Message: i18n.T("gui.api.import_stale"),
			})
			continue
		}
		c := it.cand
		label := display.SanitizeControl(importLabel(c))
		if !c.Supported {
			skipped++
			msg := c.Reason
			if msg == "" {
				msg = i18n.T("gui.api.not_supported")
			}
			results = append(results, guiImportResult{
				ID:      display.SanitizeControl(it.id),
				Label:   label,
				Status:  "skipped",
				Message: display.SanitizeControl(msg),
			})
			continue
		}
		if err := validation[i]; err != nil {
			failed++
			results = append(results, guiImportResult{
				ID:      display.SanitizeControl(it.id),
				Label:   label,
				Status:  "failed",
				Message: display.SanitizeControl(guiRedactSecret(err.Error(), c.Secret)),
			})
			continue
		}
		wrote, err := importCandidate(cfg, c)
		if err != nil {
			failed++
			results = append(results, guiImportResult{
				ID:      display.SanitizeControl(it.id),
				Label:   label,
				Status:  "failed",
				Message: display.SanitizeControl(guiRedactSecret(err.Error(), c.Secret)),
			})
			continue
		}
		status := "refreshed"
		if wrote {
			status = "added"
			added++
		} else {
			refreshed++
		}
		results = append(results, guiImportResult{
			ID:     display.SanitizeControl(it.id),
			Label:  label,
			Status: status,
		})
	}

	markDone := req.MarkDone == nil || *req.MarkDone
	if markDone {
		cfg.FirstScanDone = true
		cfg.FirstScanPending = false
	}
	if markDone || added > 0 || refreshed > 0 {
		if err := config.SaveConfig(cfg, cfgPath); err != nil {
			writeGUIError(w, guiSaveError(err))
			return
		}
	}
	writeJSON(w, http.StatusOK, guiImportApplyResponse{
		Added:     added,
		Refreshed: refreshed,
		Skipped:   skipped,
		Failed:    failed,
		Done:      cfg.FirstScanDone,
		Results:   results,
	})
}

// --- POST /api/v1/actions/settings/language --------------------------------

type guiLanguageRequest struct {
	Language string `json:"language"`
}

func (b *guiBackend) handleLanguage(w http.ResponseWriter, r *http.Request, cfg *config.Config, cfgPath string) {
	var req guiLanguageRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	if req.Language != "en" && req.Language != "zh" {
		writeAPIError(w, http.StatusBadRequest, i18n.T("gui.api.bad_request"), "bad_request")
		return
	}
	cfg.Language = req.Language
	if err := config.SaveConfig(cfg, cfgPath); err != nil {
		writeGUIError(w, guiSaveError(err))
		return
	}
	i18n.SetLanguage(req.Language)
	writeJSON(w, http.StatusOK, struct {
		OK       bool   `json:"ok"`
		Language string `json:"language"`
	}{OK: true, Language: req.Language})
}

// --- GET /api/v1/doctor -----------------------------------------------------

type guiDoctorCheck struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail"`
}

type guiDoctorResponse struct {
	OK     bool             `json:"ok"`
	Failed int              `json:"failed"`
	Checks []guiDoctorCheck `json:"checks"`
}

func (b *guiBackend) handleDoctor(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeAPIError(w, http.StatusMethodNotAllowed, i18n.T("gui.api.bad_request"), "method_not_allowed")
		return
	}
	checks := collectDoctorChecks()

	out := make([]guiDoctorCheck, 0, len(checks))
	failed := 0
	for _, c := range checks {
		if c.status == "FAIL" {
			failed++
		}
		out = append(out, guiDoctorCheck{
			Name:   display.SanitizeControl(c.name),
			Status: display.SanitizeControl(c.status),
			Detail: display.SanitizeControl(c.detail),
		})
	}
	writeJSON(w, http.StatusOK, guiDoctorResponse{
		OK:     failed == 0,
		Failed: failed,
		Checks: out,
	})
}
