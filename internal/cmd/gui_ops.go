package cmd

import (
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/emmmdty/token-usage/internal/auth"
	"github.com/emmmdty/token-usage/internal/codex"
	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/display"
	"github.com/emmmdty/token-usage/internal/i18n"
	"github.com/emmmdty/token-usage/internal/provider"
)

func guiSaveError(err error) *guiAPIError {
	return newGUIError(http.StatusInternalServerError, i18n.T("error.config.file_write", err), "config_save_failed")
}

func guiBadRequest() *guiAPIError {
	return newGUIError(http.StatusBadRequest, i18n.T("gui.api.bad_request"), "bad_request")
}

func guiProviderNotSupported() *guiAPIError {
	return newGUIError(http.StatusBadRequest, i18n.T("gui.api.not_supported"), "not_supported")
}

func guiProviderExists(cfg *config.Config, id string) bool {
	if id == "" {
		return false
	}
	if _, ok := cfg.Providers[id]; ok {
		return true
	}
	if _, ok := cfg.Custom[id]; ok {
		return true
	}
	return id == "codex" || id == "antigravity"
}

// guiFindAccount resolves a config or managed account by provider and raw,
// masked, or identity text. It returns localized API errors for missing or
// ambiguous targets.
func guiFindAccount(cfg *config.Config, providerID, account string) (accountRef, *guiAPIError) {
	providerID = strings.TrimSpace(providerID)
	account = strings.TrimSpace(account)
	if account == "" {
		return accountRef{}, guiBadRequest()
	}
	if providerID != "" && !guiProviderExists(cfg, providerID) {
		return accountRef{}, newGUIError(http.StatusNotFound, i18n.T("gui.api.provider_not_found"), "provider_not_found")
	}
	refs := unifiedAccountRefs(cfg, providerID)
	var matches []accountRef
	for _, ref := range refs {
		if matchAccount(ref.Account, account) ||
			(ref.DisplayName != "" && matchAccount(ref.DisplayName, account)) ||
			(ref.Identity != "" && strings.EqualFold(ref.Identity, account)) {
			matches = append(matches, ref)
		}
	}
	switch len(matches) {
	case 0:
		return accountRef{}, newGUIError(http.StatusNotFound, i18n.T("gui.api.account_not_found"), "account_not_found")
	case 1:
		return matches[0], nil
	default:
		shown := make([]string, len(matches))
		for i, m := range matches {
			shown[i] = m.ProviderID + "/" + display.MaskAccount(m.Account)
		}
		sort.Strings(shown)
		msg := i18n.T("error.account.ambiguous", display.MaskAccount(account), strings.Join(shown, ", "))
		return accountRef{}, newGUIError(http.StatusBadRequest, msg, "account_ambiguous")
	}
}

func guiBuiltinKeyQuery(queryType string) bool {
	for _, qt := range provider.BuiltinKeyQueries {
		if qt == queryType {
			return true
		}
	}
	return false
}

// --- POST /api/v1/actions/accounts/add-key ---------------------------------

type guiAddKeyRequest struct {
	ProviderID  string `json:"provider_id"`
	TemplateID  string `json:"template_id"`
	QueryType   string `json:"query_type"`
	BaseURL     string `json:"base_url"`
	DisplayName string `json:"display_name"`
	Account     string `json:"account"`
	APIKey      string `json:"api_key"`
}

type guiAddAccountResponse struct {
	OK              bool   `json:"ok"`
	ProviderID      string `json:"provider_id"`
	ProviderDisplay string `json:"provider_display"`
	Account         string `json:"account"`
	AccountDisplay  string `json:"account_display"`
}

func (b *guiBackend) handleAddKey(w http.ResponseWriter, r *http.Request, cfg *config.Config, cfgPath string) {
	var req guiAddKeyRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	providerID := strings.TrimSpace(req.ProviderID)
	templateID := strings.TrimSpace(req.TemplateID)
	queryType := strings.TrimSpace(req.QueryType)
	baseURL := strings.TrimSuffix(strings.TrimSpace(req.BaseURL), "/")
	displayName := strings.TrimSpace(req.DisplayName)
	accountName := strings.TrimSpace(req.Account)
	apiKey := strings.TrimSpace(req.APIKey)

	if apiKey == "" {
		writeGUIError(w, newGUIError(http.StatusBadRequest, i18n.T("gui.api.key_empty"), "key_empty"))
		return
	}
	if !validAccountName(accountName) {
		writeGUIError(w, newGUIError(http.StatusBadRequest, i18n.T("gui.api.account_name_invalid"), "account_name_invalid"))
		return
	}

	var (
		isPreset               bool
		existingCustom         bool
		newCustom              bool
		resolvedID             string
		queryTypeForValidation string
		baseURLForValidation   string
		presetEndpoint         string
		newCustomQueryType     string
		newCustomBaseURL       string
		newCustomDisplayName   string
	)

	switch {
	case templateID != "":
		tmpl, ok := findTemplateByID(templateID)
		if !ok {
			writeGUIError(w, guiBadRequest())
			return
		}
		tmpl.BaseURL = strings.TrimSuffix(tmpl.BaseURL, "/")
		resolvedID = providerID
		if resolvedID != "" {
			if !validProviderID(resolvedID) {
				writeGUIError(w, newGUIError(http.StatusBadRequest, i18n.T("gui.api.provider_id_invalid"), "provider_id_invalid"))
				return
			}
			if _, ok := cfg.Providers[resolvedID]; ok || isPresetProviderID(resolvedID) {
				msg := i18n.T("error.provider.name_conflicts", resolvedID)
				writeGUIError(w, newGUIError(http.StatusBadRequest, msg, "name_conflicts"))
				return
			}
			if eq, ok := findEquivalentProvider(cfg, tmpl); ok {
				if eq != resolvedID {
					msg := i18n.T("error.provider.equivalent_exists", eq, eq)
					writeGUIError(w, newGUIError(http.StatusBadRequest, msg, "equivalent_exists"))
					return
				}
			} else if _, ok := cfg.Custom[resolvedID]; ok {
				msg := i18n.T("error.provider.custom_exists", resolvedID)
				writeGUIError(w, newGUIError(http.StatusBadRequest, msg, "custom_exists"))
				return
			}
		} else {
			if eq, ok := findEquivalentProvider(cfg, tmpl); ok {
				resolvedID = eq
			} else if _, ok := cfg.Custom[tmpl.ID]; ok {
				msg := i18n.T("error.provider.custom_exists", tmpl.ID)
				writeGUIError(w, newGUIError(http.StatusBadRequest, msg, "custom_exists"))
				return
			} else if _, ok := cfg.Providers[tmpl.ID]; ok || isPresetProviderID(tmpl.ID) {
				msg := i18n.T("error.provider.name_conflicts", tmpl.ID)
				writeGUIError(w, newGUIError(http.StatusBadRequest, msg, "name_conflicts"))
				return
			} else {
				resolvedID = tmpl.ID
			}
		}
		if c, ok := cfg.Custom[resolvedID]; ok {
			existingCustom = true
			queryTypeForValidation = c.QueryType
			baseURLForValidation = c.BaseURL
		} else {
			newCustom = true
			queryTypeForValidation = tmpl.QueryType
			baseURLForValidation = tmpl.BaseURL
			newCustomQueryType = tmpl.QueryType
			newCustomBaseURL = tmpl.BaseURL
			newCustomDisplayName = displayName
		}

	case providerID == "":
		writeGUIError(w, newGUIError(http.StatusBadRequest, i18n.T("gui.api.provider_id_invalid"), "provider_id_invalid"))
		return

	case !validProviderID(providerID):
		writeGUIError(w, newGUIError(http.StatusBadRequest, i18n.T("gui.api.provider_id_invalid"), "provider_id_invalid"))
		return

	default:
		if p, ok := cfg.Providers[providerID]; ok {
			if providerID != "opencode" && providerID != "claude" && providerID != "codex" {
				writeGUIError(w, guiProviderNotSupported())
				return
			}
			isPreset = true
			resolvedID = providerID
			presetEndpoint = p.Endpoint
		} else if c, ok := cfg.Custom[providerID]; ok {
			if _, ok := provider.LookupKeyQuery(c.QueryType); !ok {
				writeGUIError(w, guiProviderNotSupported())
				return
			}
			existingCustom = true
			resolvedID = providerID
			queryTypeForValidation = c.QueryType
			baseURLForValidation = c.BaseURL
		} else {
			if isPresetProviderID(providerID) {
				msg := i18n.T("error.provider.name_conflicts", providerID)
				writeGUIError(w, newGUIError(http.StatusBadRequest, msg, "name_conflicts"))
				return
			}
			if queryType == "" {
				writeGUIError(w, guiBadRequest())
				return
			}
			if !guiBuiltinKeyQuery(queryType) {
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
			resolvedID = providerID
			newCustom = true
			newCustomQueryType = queryType
			newCustomBaseURL = baseURL
			newCustomDisplayName = displayName
			queryTypeForValidation = queryType
			baseURLForValidation = baseURL
		}
	}

	if isPreset {
		if _, exists := cfg.Providers[resolvedID].Accounts[accountName]; exists {
			writeGUIError(w, newGUIError(http.StatusBadRequest, i18n.T("gui.api.account_exists"), "account_exists"))
			return
		}
	} else if existingCustom {
		if _, exists := cfg.Custom[resolvedID].Accounts[accountName]; exists {
			writeGUIError(w, newGUIError(http.StatusBadRequest, i18n.T("gui.api.account_exists"), "account_exists"))
			return
		}
	}

	// Validate the key live before persisting anything.
	var validationErr error
	switch {
	case isPreset:
		validationErr = validateProviderKey(resolvedID, apiKey, presetEndpoint)
	case existingCustom:
		q, ok := provider.LookupKeyQuery(queryTypeForValidation)
		if !ok {
			writeGUIError(w, guiProviderNotSupported())
			return
		}
		_, validationErr = q(apiKey, baseURLForValidation)
	case newCustom:
		q, ok := provider.LookupKeyQuery(newCustomQueryType)
		if !ok {
			writeGUIError(w, guiProviderNotSupported())
			return
		}
		_, validationErr = q(apiKey, newCustomBaseURL)
	}
	if validationErr != nil {
		writeGUIError(w, newGUIError(http.StatusBadRequest, guiRedactSecret(validationErr.Error(), apiKey), "validation_failed"))
		return
	}

	ref := resolvedID + "/" + accountName
	if err := auth.StoreAPIKey("token-usage", ref, apiKey); err != nil {
		writeGUIError(w, newGUIError(http.StatusInternalServerError, guiRedactSecret(i18n.T("error.account.key_store_failed", err), apiKey), "key_store_failed"))
		return
	}
	acc := config.Account{
		Source:       config.SourceManual,
		KeyID:        auth.ExtractKeyID(apiKey),
		CreatedAt:    timeNow(),
		LastVerified: timeNow(),
	}
	switch {
	case isPreset:
		p := cfg.Providers[resolvedID]
		if p.Accounts == nil {
			p.Accounts = map[string]config.Account{}
		}
		p.Accounts[accountName] = acc
		p.Enabled = true
		if p.DefaultAccount == "" && !nativeLoginPreset(resolvedID) {
			p.DefaultAccount = accountName
		}
		cfg.Providers[resolvedID] = p
	case existingCustom:
		c := cfg.Custom[resolvedID]
		if c.Accounts == nil {
			c.Accounts = map[string]config.Account{}
		}
		c.Accounts[accountName] = acc
		c.Enabled = true
		if c.DefaultAccount == "" {
			c.DefaultAccount = accountName
		}
		cfg.Custom[resolvedID] = c
	default:
		cfg.Custom[resolvedID] = config.CustomProvider{
			QueryType:      newCustomQueryType,
			BaseURL:        newCustomBaseURL,
			DisplayName:    newCustomDisplayName,
			Enabled:        true,
			DefaultAccount: accountName,
			Accounts:       map[string]config.Account{accountName: acc},
		}
	}
	if err := config.SaveConfig(cfg, cfgPath); err != nil {
		_ = auth.DeleteAPIKey("token-usage", ref)
		writeGUIError(w, guiSaveError(err))
		return
	}
	writeJSON(w, http.StatusOK, guiAddAccountResponse{
		OK:              true,
		ProviderID:      resolvedID,
		ProviderDisplay: display.SanitizeControl(providerDisplayName(cfg, resolvedID)),
		Account:         accountName,
		AccountDisplay:  display.SanitizeControl(display.MaskAccount(accountName)),
	})
}

// --- POST /api/v1/actions/accounts/add-cli ---------------------------------

type guiAddCLIRequest struct {
	ProviderID string `json:"provider_id"`
	Plan       string `json:"plan"`
}

func normalizedPlan(plan string) string {
	if plan == "" {
		return provider.PlanCoding
	}
	return plan
}

func (b *guiBackend) handleAddCLI(w http.ResponseWriter, r *http.Request, cfg *config.Config, cfgPath string) {
	var req guiAddCLIRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	providerID := strings.TrimSpace(req.ProviderID)
	plan := strings.TrimSpace(req.Plan)

	var cliName, source, storedPlan string
	switch providerID {
	case "antigravity":
		cliName = "agy"
		source = config.SourceLocal
	case "volcengine":
		cliName = "arkcli"
		source = config.SourceArkcli
		plan = normalizedPlan(plan)
		if plan != provider.PlanCoding && plan != provider.PlanAgent {
			writeGUIError(w, guiBadRequest())
			return
		}
		storedPlan = plan
	case "bailian":
		cliName = "bl"
		source = config.SourceCLI
	default:
		writeGUIError(w, guiProviderNotSupported())
		return
	}

	available := false
	switch providerID {
	case "antigravity":
		available = antigravityAvailable()
	case "volcengine":
		available = arkcliAvailable()
	case "bailian":
		available = bailianAvailable()
	}
	if !available {
		writeGUIError(w, newGUIError(http.StatusBadRequest, i18n.T("gui.api.cli_unavailable", cliName), "cli_unavailable"))
		return
	}

	// The official-CLI providers consult the process-wide force-refresh
	// flag used by quota requests; serialise this live probe with them.
	b.quotaMu.Lock()
	var queryErr error
	switch providerID {
	case "antigravity":
		_, queryErr = provider.NewAntigravityProvider().GetUsage()
	case "volcengine":
		_, queryErr = provider.NewVolcengineProvider("", plan, "", "").GetUsage()
	case "bailian":
		_, queryErr = provider.NewBailianProvider().GetUsage()
	}
	b.quotaMu.Unlock()
	if queryErr != nil {
		writeGUIError(w, newGUIError(http.StatusBadRequest, queryErr.Error(), "validation_failed"))
		return
	}

	p := cfg.Providers[providerID]
	if p.Accounts == nil {
		p.Accounts = map[string]config.Account{}
	}
	matchName := ""
	for _, name := range sortedAccountNames(p.Accounts) {
		acc := p.Accounts[name]
		matched := false
		switch providerID {
		case "antigravity":
			matched = acc.Source == config.SourceLocal
		case "volcengine":
			matched = acc.Source == config.SourceArkcli && normalizedPlan(acc.Plan) == plan
		case "bailian":
			matched = acc.Source == config.SourceCLI || acc.Source == config.SourceLocal
		}
		if matched {
			matchName = name
			break
		}
	}
	if matchName != "" {
		acc := p.Accounts[matchName]
		if providerID == "bailian" {
			acc.Source = config.SourceCLI
		}
		acc.LastVerified = timeNow()
		p.Accounts[matchName] = acc
	} else {
		base := "local"
		if providerID == "antigravity" {
			if mgr, err := newAgyManager(cfg); err == nil {
				if _, doc, _, readErr := mgr.ReadActive(); readErr == nil && doc != nil {
					if derived := doc.DefaultAccountName(); derived != "" {
						base = derived
					}
				}
			}
		}
		name := base
		if _, exists := p.Accounts[name]; exists {
			for i := 2; ; i++ {
				candidate := fmt.Sprintf("%s-%d", base, i)
				if _, exists := p.Accounts[candidate]; !exists {
					name = candidate
					break
				}
			}
		}
		p.Accounts[name] = config.Account{
			Source:       source,
			Plan:         storedPlan,
			CreatedAt:    timeNow(),
			LastVerified: timeNow(),
		}
		matchName = name
	}
	p.Enabled = true
	if providerID == "volcengine" || providerID == "bailian" {
		if p.DefaultAccount == "" {
			p.DefaultAccount = matchName
		}
	}
	cfg.Providers[providerID] = p
	if err := config.SaveConfig(cfg, cfgPath); err != nil {
		writeGUIError(w, guiSaveError(err))
		return
	}
	writeJSON(w, http.StatusOK, guiAddAccountResponse{
		OK:              true,
		ProviderID:      providerID,
		ProviderDisplay: display.SanitizeControl(providerDisplayName(cfg, providerID)),
		Account:         matchName,
		AccountDisplay:  display.SanitizeControl(display.MaskAccount(matchName)),
	})
}

// --- POST /api/v1/actions/accounts/rename ----------------------------------

type guiRenameRequest struct {
	Provider string `json:"provider"`
	Account  string `json:"account"`
	NewName  string `json:"new_name"`
}

func (b *guiBackend) handleRename(w http.ResponseWriter, r *http.Request, cfg *config.Config, cfgPath string) {
	var req guiRenameRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	newName := strings.TrimSpace(req.NewName)
	if !validAccountName(newName) {
		writeGUIError(w, newGUIError(http.StatusBadRequest, i18n.T("gui.api.account_name_invalid"), "account_name_invalid"))
		return
	}
	ref, apiErr := guiFindAccount(cfg, req.Provider, req.Account)
	if apiErr != nil {
		writeGUIError(w, apiErr)
		return
	}
	if ref.Managed {
		if err := renameManagedAccount(cfg, ref, newName); err != nil {
			writeGUIError(w, newGUIError(http.StatusBadRequest, err.Error(), "rename_failed"))
			return
		}
		writeJSON(w, http.StatusOK, struct {
			OK bool `json:"ok"`
		}{OK: true})
		return
	}

	providerID, accountName := ref.ProviderID, ref.Account
	accounts, _, err := cfg.FindProvider(providerID)
	if err != nil {
		writeGUIError(w, newGUIError(http.StatusNotFound, i18n.T("gui.api.provider_not_found"), "provider_not_found"))
		return
	}
	if _, exists := accounts[newName]; exists {
		writeGUIError(w, newGUIError(http.StatusBadRequest, i18n.T("gui.api.account_exists"), "account_exists"))
		return
	}
	oldAcc := accounts[accountName]
	// Empty source means a legacy manual key (the pre-source default).
	manual := oldAcc.Source == "" || oldAcc.Source == config.SourceManual
	newRef := providerID + "/" + newName
	if manual {
		key, err := resolveStoredKey(providerID, accountName)
		if err != nil {
			writeGUIError(w, newGUIError(http.StatusInternalServerError, i18n.T("error.account.rename_read_key", err), "rename_read_key"))
			return
		}
		if err := auth.StoreAPIKey("token-usage", newRef, key); err != nil {
			writeGUIError(w, newGUIError(http.StatusInternalServerError, i18n.T("error.account.rename_store_key", err), "rename_store_key"))
			return
		}
	}
	cleanupNewKey := func() {
		if manual {
			_ = auth.DeleteAPIKey("token-usage", newRef)
		}
	}
	if err := renameAccount(cfg, providerID, accountName, newName); err != nil {
		cleanupNewKey()
		writeGUIError(w, newGUIError(http.StatusBadRequest, err.Error(), "rename_failed"))
		return
	}
	if err := config.SaveConfig(cfg, cfgPath); err != nil {
		cleanupNewKey()
		writeGUIError(w, guiSaveError(err))
		return
	}
	if manual {
		if err := auth.DeleteAPIKey("token-usage", providerID+"/"+accountName); err != nil {
			// Roll back the config rename so the account still matches the
			// old key that could not be deleted.
			if rbErr := renameAccount(cfg, providerID, newName, accountName); rbErr != nil {
				cleanupNewKey()
				msg := i18n.T("error.rollback_failed", i18n.T("error.account.rename_delete_old_key", err), rbErr)
				writeGUIError(w, newGUIError(http.StatusInternalServerError, msg, "rollback_failed"))
				return
			}
			if saveErr := config.SaveConfig(cfg, cfgPath); saveErr != nil {
				cleanupNewKey()
				msg := i18n.T("error.rollback_failed", i18n.T("error.account.rename_delete_old_key", err), saveErr)
				writeGUIError(w, newGUIError(http.StatusInternalServerError, msg, "rollback_failed"))
				return
			}
			cleanupNewKey()
			msg := i18n.T("error.account.rename_delete_old_key", err)
			writeGUIError(w, newGUIError(http.StatusInternalServerError, msg, "rename_delete_old_key"))
			return
		}
	}
	writeJSON(w, http.StatusOK, struct {
		OK bool `json:"ok"`
	}{OK: true})
}

// --- POST /api/v1/actions/accounts/default ---------------------------------

type guiAccountTargetRequest struct {
	Provider string `json:"provider"`
	Account  string `json:"account"`
}

func (b *guiBackend) handleSetDefault(w http.ResponseWriter, r *http.Request, cfg *config.Config, cfgPath string) {
	var req guiAccountTargetRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	ref, apiErr := guiFindAccount(cfg, req.Provider, req.Account)
	if apiErr != nil {
		writeGUIError(w, apiErr)
		return
	}
	if ref.Managed {
		writeGUIError(w, guiProviderNotSupported())
		return
	}
	if p, ok := cfg.Providers[ref.ProviderID]; ok {
		if _, exists := p.Accounts[ref.Account]; !exists {
			writeGUIError(w, newGUIError(http.StatusNotFound, i18n.T("gui.api.account_not_found"), "account_not_found"))
			return
		}
		p.DefaultAccount = ref.Account
		cfg.Providers[ref.ProviderID] = p
	} else if c, ok := cfg.Custom[ref.ProviderID]; ok {
		if _, exists := c.Accounts[ref.Account]; !exists {
			writeGUIError(w, newGUIError(http.StatusNotFound, i18n.T("gui.api.account_not_found"), "account_not_found"))
			return
		}
		c.DefaultAccount = ref.Account
		cfg.Custom[ref.ProviderID] = c
	} else {
		writeGUIError(w, newGUIError(http.StatusNotFound, i18n.T("gui.api.provider_not_found"), "provider_not_found"))
		return
	}
	if err := config.SaveConfig(cfg, cfgPath); err != nil {
		writeGUIError(w, guiSaveError(err))
		return
	}
	writeJSON(w, http.StatusOK, struct {
		OK bool `json:"ok"`
	}{OK: true})
}

// --- POST /api/v1/actions/accounts/remove ----------------------------------

type guiRemoveAccountRequest struct {
	Provider string `json:"provider"`
	Account  string `json:"account"`
	Confirm  bool   `json:"confirm"`
}

func (b *guiBackend) handleRemoveAccount(w http.ResponseWriter, r *http.Request, cfg *config.Config, cfgPath string) {
	var req guiRemoveAccountRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	if !req.Confirm {
		writeGUIError(w, newGUIError(http.StatusBadRequest, i18n.T("gui.api.confirm_required"), "confirm_required"))
		return
	}
	ref, apiErr := guiFindAccount(cfg, req.Provider, req.Account)
	if apiErr != nil {
		writeGUIError(w, apiErr)
		return
	}
	if ref.Managed {
		if err := removeManagedAccount(cfg, ref); err != nil {
			writeGUIError(w, newGUIError(http.StatusInternalServerError, err.Error(), "remove_failed"))
			return
		}
		writeJSON(w, http.StatusOK, struct {
			OK              bool `json:"ok"`
			ProviderRemoved bool `json:"provider_removed"`
		}{OK: true, ProviderRemoved: false})
		return
	}

	providerID, accountName := ref.ProviderID, ref.Account
	oldPreset, hadPreset := cfg.Providers[providerID]
	if hadPreset {
		oldPreset = clonePresetProvider(oldPreset)
	}
	oldCustom, hadCustom := cfg.Custom[providerID]
	if hadCustom {
		oldCustom = cloneCustomProvider(oldCustom)
	}
	var accountData config.Account
	if hadPreset {
		accountData = oldPreset.Accounts[accountName]
	} else if hadCustom {
		accountData = oldCustom.Accounts[accountName]
	}
	manual := accountData.Source == "" || accountData.Source == config.SourceManual
	providerRemoved := removeAccount(cfg, providerID, accountName)
	if err := config.SaveConfig(cfg, cfgPath); err != nil {
		writeGUIError(w, guiSaveError(err))
		return
	}
	if manual {
		if err := auth.DeleteAPIKey("token-usage", providerID+"/"+accountName); err != nil {
			restore := func() error {
				if hadPreset {
					cfg.Providers[providerID] = oldPreset
				} else {
					delete(cfg.Providers, providerID)
				}
				if hadCustom {
					cfg.Custom[providerID] = oldCustom
				} else {
					delete(cfg.Custom, providerID)
				}
				return config.SaveConfig(cfg, cfgPath)
			}
			if rollbackErr := restore(); rollbackErr != nil {
				msg := i18n.T("error.rollback_failed", i18n.T("error.account.key_delete_failed", err), rollbackErr)
				writeGUIError(w, newGUIError(http.StatusInternalServerError, msg, "rollback_failed"))
				return
			}
			writeGUIError(w, newGUIError(http.StatusInternalServerError, i18n.T("error.account.key_delete_failed", err), "key_delete_failed"))
			return
		}
	}
	writeJSON(w, http.StatusOK, struct {
		OK              bool `json:"ok"`
		ProviderRemoved bool `json:"provider_removed"`
	}{OK: true, ProviderRemoved: providerRemoved})
}

// --- POST /api/v1/actions/accounts/switch ----------------------------------

type guiSwitchResponse struct {
	OK            bool   `json:"ok"`
	Account       string `json:"account"`
	Identity      string `json:"identity"`
	Switched      bool   `json:"switched"`
	AlreadyActive bool   `json:"already_active"`
	SavedActive   bool   `json:"saved_active"`
	Warning       string `json:"warning"`
}

type guiSwitchRequest struct {
	Provider      string `json:"provider"`
	Account       string `json:"account"`
	StopProcesses bool   `json:"stop_processes"`
	Confirm       bool   `json:"confirm"`
}

func writeSwitchProcessesConflict(w http.ResponseWriter, procErr *codex.ProcessesRunningError) {
	procs := make([]codex.RunningProcess, 0, len(procErr.Processes))
	for _, p := range procErr.Processes {
		procs = append(procs, codex.RunningProcess{
			PID:     p.PID,
			Command: display.SanitizeControl(p.Command),
		})
	}
	writeJSON(w, http.StatusConflict, struct {
		Error     string                 `json:"error"`
		Code      string                 `json:"code"`
		Processes []codex.RunningProcess `json:"processes"`
	}{
		Error:     display.SanitizeControl(procErr.Error()),
		Code:      "processes_running",
		Processes: procs,
	})
}

func (b *guiBackend) handleSwitch(w http.ResponseWriter, r *http.Request, cfg *config.Config, cfgPath string) {
	var req guiSwitchRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	providerID := strings.TrimSpace(req.Provider)
	account := strings.TrimSpace(req.Account)
	if account == "" {
		writeGUIError(w, guiBadRequest())
		return
	}
	if req.StopProcesses && !req.Confirm {
		writeAPIError(w, http.StatusBadRequest, i18n.T("gui.api.confirm_required"), "confirm_required")
		return
	}

	switch providerID {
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
		res, err := mgr.Switch(r.Context(), account)
		if err != nil {
			var procErr *codex.ProcessesRunningError
			if errors.As(err, &procErr) {
				writeSwitchProcessesConflict(w, procErr)
				return
			}
			writeGUIError(w, newGUIError(http.StatusBadRequest, err.Error(), "switch_failed"))
			return
		}
		var warnings []string
		if res.Warning != "" {
			warnings = append(warnings, res.Warning)
		}
		if res.DaemonRestartError != "" {
			warnings = append(warnings, i18n.T("output.codex.switch.daemon_restart_failed", res.DaemonRestartError))
		}
		name := res.AccountName
		if name == "" {
			name = account
		}
		writeJSON(w, http.StatusOK, guiSwitchResponse{
			OK:            true,
			Account:       display.SanitizeControl(name),
			Identity:      display.SanitizeControl(display.MaskAccount(res.Identity)),
			Switched:      res.Switched,
			AlreadyActive: res.AlreadyActive,
			SavedActive:   res.SavedActive,
			Warning:       display.SanitizeControl(strings.Join(warnings, "; ")),
		})
	case "antigravity":
		mgr, err := newAgyManager(cfg)
		if err != nil {
			writeGUIError(w, newGUIError(http.StatusBadRequest, err.Error(), "switch_failed"))
			return
		}
		res, err := mgr.Switch(r.Context(), account)
		if err != nil {
			writeGUIError(w, newGUIError(http.StatusBadRequest, err.Error(), "switch_failed"))
			return
		}
		var warnings []string
		if res.Warning != "" {
			warnings = append(warnings, res.Warning)
		}
		if res.ServerRestartError != "" {
			warnings = append(warnings, i18n.T("output.agy.switch.server_restart_failed", res.ServerRestartError))
		}
		name := res.AccountName
		if name == "" {
			name = account
		}
		writeJSON(w, http.StatusOK, guiSwitchResponse{
			OK:            true,
			Account:       display.SanitizeControl(name),
			Identity:      display.SanitizeControl(display.MaskAccount(res.Identity)),
			Switched:      res.Switched,
			AlreadyActive: res.AlreadyActive,
			SavedActive:   res.SavedActive,
			Warning:       display.SanitizeControl(strings.Join(warnings, "; ")),
		})
	default:
		writeGUIError(w, guiProviderNotSupported())
	}
}

// --- POST /api/v1/actions/providers/enable ---------------------------------

type guiProviderEnableRequest struct {
	Provider string `json:"provider"`
	Enabled  *bool  `json:"enabled"`
}

func (b *guiBackend) handleProviderEnable(w http.ResponseWriter, r *http.Request, cfg *config.Config, cfgPath string) {
	var req guiProviderEnableRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	id := strings.TrimSpace(req.Provider)
	if id == "" || req.Enabled == nil {
		writeGUIError(w, guiBadRequest())
		return
	}
	enabled := *req.Enabled
	if p, ok := cfg.Providers[id]; ok {
		p.Enabled = enabled
		cfg.Providers[id] = p
	} else if c, ok := cfg.Custom[id]; ok {
		c.Enabled = enabled
		cfg.Custom[id] = c
	} else {
		writeGUIError(w, newGUIError(http.StatusNotFound, i18n.T("gui.api.provider_not_found"), "provider_not_found"))
		return
	}
	if err := config.SaveConfig(cfg, cfgPath); err != nil {
		writeGUIError(w, guiSaveError(err))
		return
	}
	writeJSON(w, http.StatusOK, struct {
		OK bool `json:"ok"`
	}{OK: true})
}

// --- POST /api/v1/actions/providers/remove ---------------------------------

type guiProviderRemoveRequest struct {
	Provider string `json:"provider"`
	Confirm  bool   `json:"confirm"`
}

type guiProviderRemoveResponse struct {
	OK              bool `json:"ok"`
	ProviderRemoved bool `json:"provider_removed"`
	Disabled        bool `json:"disabled"`
}

func (b *guiBackend) handleProviderRemove(w http.ResponseWriter, r *http.Request, cfg *config.Config, cfgPath string) {
	var req guiProviderRemoveRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	if !req.Confirm {
		writeGUIError(w, newGUIError(http.StatusBadRequest, i18n.T("gui.api.confirm_required"), "confirm_required"))
		return
	}
	id := strings.TrimSpace(req.Provider)
	if id == "" {
		writeGUIError(w, guiBadRequest())
		return
	}

	if c, ok := cfg.Custom[id]; ok {
		accountNames := sortedAccountNames(c.Accounts)
		type storedKey struct {
			account string
			key     string
		}
		var keys []storedKey
		for _, accName := range accountNames {
			acc := c.Accounts[accName]
			if acc.Source != "" && acc.Source != config.SourceManual {
				continue
			}
			key, err := auth.GetAPIKey("token-usage", id+"/"+accName)
			if err != nil {
				if errors.Is(err, auth.ErrKeyNotFound) {
					continue
				}
				msg := i18n.T("error.provider.remove_key_cleanup", err)
				writeGUIError(w, newGUIError(http.StatusInternalServerError, msg, "remove_key_cleanup"))
				return
			}
			keys = append(keys, storedKey{account: accName, key: key})
		}
		before := cloneCustomProvider(c)
		delete(cfg.Custom, id)
		if err := config.SaveConfig(cfg, cfgPath); err != nil {
			writeGUIError(w, guiSaveError(err))
			return
		}
		var cleanupErr error
		for _, item := range keys {
			if err := auth.DeleteAPIKey("token-usage", id+"/"+item.account); err != nil && cleanupErr == nil {
				cleanupErr = err
			}
		}
		if cleanupErr != nil {
			cfg.Custom[id] = before
			rollbackErr := config.SaveConfig(cfg, cfgPath)
			for _, item := range keys {
				_ = auth.StoreAPIKey("token-usage", id+"/"+item.account, item.key)
			}
			if rollbackErr != nil {
				msg := i18n.T("error.rollback_failed", i18n.T("error.provider.remove_key_cleanup", cleanupErr), rollbackErr)
				writeGUIError(w, newGUIError(http.StatusInternalServerError, msg, "rollback_failed"))
				return
			}
			msg := i18n.T("error.provider.remove_key_cleanup", cleanupErr)
			writeGUIError(w, newGUIError(http.StatusInternalServerError, msg, "remove_key_cleanup"))
			return
		}
		writeJSON(w, http.StatusOK, guiProviderRemoveResponse{OK: true, ProviderRemoved: true, Disabled: false})
		return
	}
	if _, ok := cfg.Providers[id]; ok {
		ensureProviderEnabled(cfg, id, false)
		if err := config.SaveConfig(cfg, cfgPath); err != nil {
			writeGUIError(w, guiSaveError(err))
			return
		}
		writeJSON(w, http.StatusOK, guiProviderRemoveResponse{OK: true, ProviderRemoved: false, Disabled: true})
		return
	}
	writeGUIError(w, newGUIError(http.StatusNotFound, i18n.T("gui.api.provider_not_found"), "provider_not_found"))
}
