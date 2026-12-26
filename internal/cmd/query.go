package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode"

	"errors"

	"github.com/emmmdty/token-usage/internal/agy"
	"github.com/emmmdty/token-usage/internal/auth"
	"github.com/emmmdty/token-usage/internal/codex"
	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/display"
	"github.com/emmmdty/token-usage/internal/i18n"
	"github.com/emmmdty/token-usage/internal/localtools"
	"github.com/emmmdty/token-usage/internal/provider"
	"github.com/mattn/go-runewidth"
)

// queryTarget is one concrete (provider, account) pair resolved to a
// queryable unit. It carries display metadata plus a closure that performs
// the actual quota fetch.
type queryTarget struct {
	ProviderID   string
	Account      string
	Display      string // qualified display name, e.g. "Kimi · Token Plan"
	ShortDisplay string // table name, e.g. "Kimi" or "MiniMax (China)"
	ProviderCode string // fallback column code for very long custom names
	AccountLabel string // plain account name for the account column
	Plan         string // volcengine: coding | agent
	Mode         providerMode
	Name         string // row name: short display, plus " · account" when ambiguous
	Active       bool   // true when this account is currently active in the owning tool
	Default      bool   // true when this account is the provider's configured default
	query        func() (*provider.Usage, error)
	resetQuery   func() (*provider.CodexResetCredits, error)
}

// displayName maps a provider id + plan to its human-readable name.
func displayName(providerID, plan string, custom *config.CustomProvider) string {
	if custom != nil {
		if t, ok := findTemplate(custom.QueryType, custom.BaseURL); ok && !customNameIsCustom(custom.DisplayName) {
			return t.DisplayName()
		}
		if custom.DisplayName != "" {
			return custom.DisplayName
		}
		if name := defaultCustomDisplayName(custom.QueryType); name != "" {
			return name
		}
		return providerID
	}
	return presetDisplayName(providerID, plan)
}

func presetDisplayName(providerID, plan string) string {
	switch providerID {
	case "opencode":
		return i18n.T("provider.preset.opencode")
	case "claude":
		return i18n.T("provider.preset.claude")
	case "codex":
		return i18n.T("provider.preset.codex")
	case "antigravity":
		return i18n.T("provider.preset.antigravity")
	case "volcengine":
		if plan == provider.PlanAgent {
			return i18n.T("provider.preset.volcengine_agent")
		}
		return i18n.T("provider.preset.volcengine_coding")
	case "bailian":
		return i18n.T("provider.preset.bailian_coding")
	}
	return providerID
}

func presetShortName(providerID, plan string) string {
	if providerID == "antigravity" {
		return i18n.T("provider.preset.antigravity_short")
	}
	if providerID == "volcengine" {
		if plan == provider.PlanAgent {
			return i18n.T("provider.preset.volcengine_short_agent")
		}
		return i18n.T("provider.preset.volcengine_short_coding")
	}
	return presetDisplayName(providerID, plan)
}

// defaultCustomDisplayName maps known query implementations to a friendly
// label so existing custom providers (e.g. id "minimax") don't render as a
// lowercase id.
func defaultCustomDisplayName(queryType string) string {
	switch queryType {
	case "zai-glm":
		return "Z.ai GLM"
	case "kimi":
		return "Kimi"
	case "minimax", "minimax-balance":
		return "MiniMax"
	case "deepseek":
		return "DeepSeek"
	case "deepseek-dsh":
		return "DeepSeek (DSH account)"
	case "moonshot":
		return "Moonshot"
	case "siliconflow":
		return "SiliconFlow"
	case "openrouter":
		return "OpenRouter"
	}
	return ""
}

// resolveStoredKey fetches a manual credential under "provider/account".
func resolveStoredKey(providerID, account string) (string, error) {
	return auth.GetAPIKey("token-usage", providerID+"/"+account)
}

// resolveLocalKey builds a query closure for "local" source accounts, where
// credentials live in each tool's own config files.
func resolveLocalKey(cfg *config.Config, providerID, account string) (func() (*provider.Usage, error), error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("%s", i18n.T("error.query.home", err))
	}
	preset, ok := cfg.Providers[providerID]
	if !ok {
		return nil, fmt.Errorf("%s", i18n.T("error.query.provider_no_local", providerID))
	}
	acc := preset.Accounts[account]

	// Antigravity has no credential file to read: its quota is served by
	// the official CLI, which owns the OAuth login.
	if providerID == "antigravity" {
		if !antigravityAvailable() {
			return nil, fmt.Errorf("%s", i18n.T("provider.antigravity.cli_required"))
		}
		p := provider.NewAntigravityProvider()
		return func() (*provider.Usage, error) { return p.GetUsage() }, nil
	}

	// Bailian Coding Plan quota is the official `bl` CLI's own login state.
	if providerID == "bailian" {
		if !bailianAvailable() {
			return nil, errors.New(i18n.T("provider.bailian.cli_required"))
		}
		p := provider.NewBailianProvider()
		return func() (*provider.Usage, error) { return p.GetUsage() }, nil
	}

	// New local-tool accounts resolve their pointer on every query, so a
	// rotated key or a switched login is picked up without a restart.
	if acc.LocalTool != "" {
		secret, kind, err := localtools.Resolve(acc)
		if err != nil {
			return nil, err
		}
		switch providerID {
		case "opencode":
			p := provider.NewOpenCodeProviderWithEndpoint(secret, preset.Endpoint)
			return func() (*provider.Usage, error) { return p.GetUsage() }, nil
		case "claude":
			if kind != localtools.KindOAuth {
				return nil, errors.New(i18n.T("error.query.local_not_oauth", providerID))
			}
			p := provider.NewClaudeProviderWithToken(secret, preset.Endpoint)
			return func() (*provider.Usage, error) { return p.GetUsage() }, nil
		case "codex":
			if kind != localtools.KindOAuth {
				return nil, errors.New(i18n.T("error.query.local_not_oauth", providerID))
			}
			p := provider.NewCodexProviderWithToken(secret, preset.Endpoint)
			return func() (*provider.Usage, error) { return p.GetUsage() }, nil
		}
		return nil, fmt.Errorf("%s", i18n.T("error.query.provider_no_local", providerID))
	}

	// Volcano Engine is an explicit Coding Plan now: query the official
	// arkcli login, never a local opencode.json key.
	if providerID == "volcengine" {
		plan := acc.Plan
		if plan == "" {
			plan = provider.PlanCoding
		}
		if !arkcliAvailable() {
			return nil, errors.New(i18n.T("provider.volcengine.arkcli_required"))
		}
		p := provider.NewVolcengineProvider("", plan, acc.Profile, acc.ArkcliHome)
		return func() (*provider.Usage, error) { return p.GetUsage() }, nil
	}

	credPath := preset.CredentialPath(providerID, home)
	if credPath == "" {
		return nil, fmt.Errorf("%s", i18n.T("error.query.no_cred_path", providerID))
	}
	// Claude Code on macOS keeps the login in the Keychain; the token reader
	// covers both the credentials file and the Keychain fallback.
	if providerID == "claude" {
		if token := localtools.ReadClaudeToken(credPath); token != "" {
			p := provider.NewClaudeProviderWithToken(token, preset.Endpoint)
			return func() (*provider.Usage, error) { return p.GetUsage() }, nil
		}
		return nil, fmt.Errorf("%s", i18n.T("error.query.local_not_found", credPath))
	}
	if _, err := os.Stat(credPath); err != nil {
		return nil, fmt.Errorf("%s", i18n.T("error.query.local_not_found", credPath))
	}

	switch providerID {
	case "codex":
		p := provider.NewCodexProviderWithEndpoint(credPath, preset.Endpoint)
		return func() (*provider.Usage, error) { return p.GetUsage() }, nil
	case "opencode":
		authID := acc.OpencodeAuth
		if authID == "" {
			authID = "opencode-go"
		}
		key, err := opencodeAuthKey(authID)
		if err != nil {
			return nil, err
		}
		p := provider.NewOpenCodeProviderWithEndpoint(key, preset.Endpoint)
		return func() (*provider.Usage, error) { return p.GetUsage() }, nil
	}
	return nil, fmt.Errorf("%s", i18n.T("error.query.provider_no_local", providerID))
}

// resolveCustomKey returns the query closure for a custom provider account.
func resolveCustomKey(custom config.CustomProvider, providerID, account string) (func() (*provider.Usage, error), error) {
	acc := custom.Accounts[account]
	var (
		key  string
		kind localtools.Kind
		err  error
	)
	if acc.Source == config.SourceLocal {
		if acc.LocalTool != "" {
			key, kind, err = localtools.Resolve(acc)
		} else if acc.OpencodeAuth != "" {
			key, err = opencodeAuthKey(acc.OpencodeAuth)
			kind = localtools.KindAPIKey
		} else {
			return nil, errors.New(i18n.T("error.query.custom_local_no_auth", providerID, account))
		}
	} else {
		key, err = resolveStoredKey(providerID, account)
		kind = localtools.KindAPIKey
	}
	if err != nil {
		return nil, fmt.Errorf("%s", i18n.T("error.query.credential_not_found", err))
	}
	if acc.Source == config.SourceLocal || acc.LocalTool != "" {
		if q, ok := customLocalQuery(custom, key, kind); ok {
			return q, nil
		}
	}
	q, ok := provider.LookupKeyQuery(custom.QueryType)
	if !ok {
		return nil, fmt.Errorf("%s", i18n.T("error.query.unknown_type", custom.QueryType))
	}
	return func() (*provider.Usage, error) { return q(key, custom.BaseURL) }, nil
}

// customLocalQuery handles credential kinds that need a dedicated reader
// instead of the generic API-key query registry.
func customLocalQuery(custom config.CustomProvider, secret string, kind localtools.Kind) (func() (*provider.Usage, error), bool) {
	switch custom.QueryType {
	case "minimax":
		if kind == localtools.KindOAuth {
			p := provider.NewMiniMaxOAuthProvider(secret, custom.BaseURL)
			return func() (*provider.Usage, error) { return p.GetUsage() }, true
		}
	case "kimi":
		if kind == localtools.KindOAuth {
			p := provider.NewKimiOAuthProvider(secret, custom.BaseURL)
			return func() (*provider.Usage, error) { return p.GetUsage() }, true
		}
	case "deepseek-dsh":
		if kind == localtools.KindPlatform {
			p := provider.NewDSHDeepSeekProvider(secret)
			return func() (*provider.Usage, error) { return p.GetUsage() }, true
		}
	}
	return nil, false
}

// buildTargets resolves the full (provider, account) matrix into query
// targets, applying optional provider/account filters. Targets for disabled
// providers or missing credentials are skipped (reported via returned notes).
func buildTargets(cfg *config.Config, providerFilter, accountFilter string) ([]queryTarget, []string, error) {
	var targets []queryTarget
	var notes []string

	// Managed Codex snapshots are explicit state stored outside config.yaml;
	// include them in the quota view when the codex provider is enabled. When
	// a managed snapshot matches the active auth identity, keep the managed
	// target (reading the live active file) and suppress redundant config
	// local placeholders so the real account name is shown instead of "local".
	type managedCodexEntry struct {
		acct     codex.StoredAccount
		name     string
		path     string
		isActive bool
	}
	var codexManager *codex.Manager
	var activeCodexDoc *codex.AuthDoc
	var managedCodex []managedCodexEntry
	var activeManagedCodex bool
	var activeManagedCodexIncluded bool
	var codexNotes []string
	var codexLocalActive map[string]bool

	type managedAgyEntry struct {
		acct     agy.StoredAccount
		name     string
		seedRaw  []byte
		isActive bool
	}
	var agyManager *agy.Manager
	var activeAgyDoc *agy.AuthDoc
	var managedAgy []managedAgyEntry
	var activeManagedAgy bool
	var activeManagedAgyIncluded bool
	var agyNotes []string

	var mgrWG sync.WaitGroup
	if cx, ok := cfg.Providers["codex"]; ok && cx.Enabled && (providerFilter == "" || providerFilter == "codex") {
		mgrWG.Add(1)
		go func() {
			defer mgrWG.Done()
			if mgr, err := codex.NewManager(cfg); err == nil {
				codexManager = mgr
				if _, doc, err := codex.ReadAuthFile(mgr.ActivePath); err == nil {
					activeCodexDoc = doc
				}
				codexLocalActive = codexActiveLocalAccounts(cfg, mgr.ActivePath)
				stored, storeNotes, listErr := mgr.Store.ListAccounts()
				for _, n := range storeNotes {
					codexNotes = append(codexNotes, "codex/store: "+n)
				}
				if listErr != nil {
					codexNotes = append(codexNotes, fmt.Sprintf("codex/store: %v", listErr))
				} else {
					taken := map[string]bool{}
					for _, sa := range stored {
						if sa.Name != "" {
							taken[strings.ToLower(sa.Name)] = true
						}
					}
					for _, sa := range stored {
						path := sa.Path
						isActive := activeCodexDoc != nil && sa.Doc.IdentityKey() == activeCodexDoc.IdentityKey()
						liveName := sa.Name
						if isActive {
							path = mgr.ActivePath
							activeManagedCodex = true
							otherTaken := make(map[string]bool, len(taken))
							for k := range taken {
								if k != strings.ToLower(sa.Name) {
									otherTaken[k] = true
								}
							}
							if updated := codex.LiveAccountName(sa.Name, sa.Doc, activeCodexDoc, otherTaken); updated != "" {
								liveName = updated
							}
						}
						if accountFilter != "" && !matchAccount(liveName, accountFilter) && !matchAccount(sa.Name, accountFilter) {
							continue
						}
						if isActive {
							activeManagedCodexIncluded = true
						}
						managedCodex = append(managedCodex, managedCodexEntry{acct: sa, name: liveName, path: path, isActive: isActive})
					}
				}
			}
		}()
	}

	// Managed agy snapshots behave like managed Codex accounts: they live
	// outside config.yaml and are included automatically while the
	// antigravity provider is enabled. When a managed snapshot matches the
	// active login, keep the managed account name and suppress redundant
	// config local placeholders.
	if ag, ok := cfg.Providers["antigravity"]; ok && ag.Enabled && (providerFilter == "" || providerFilter == "antigravity") {
		mgrWG.Add(1)
		go func() {
			defer mgrWG.Done()
			if mgr, err := agy.NewManager(cfg); err == nil {
				agyManager = mgr
				activeRaw, activeDoc, _, activeErr := mgr.ReadActive()
				if activeErr == nil {
					activeAgyDoc = activeDoc
				} else if !errors.Is(activeErr, os.ErrNotExist) {
					agyNotes = append(agyNotes, "agy/store: "+activeErr.Error())
				}
				stored, storeNotes, listErr := mgr.Store.ListAccounts()
				for _, n := range storeNotes {
					agyNotes = append(agyNotes, "agy/store: "+n)
				}
				if listErr != nil {
					agyNotes = append(agyNotes, fmt.Sprintf("agy/store: %v", listErr))
				} else {
					taken := map[string]bool{}
					for _, sa := range stored {
						if sa.Name != "" {
							taken[strings.ToLower(sa.Name)] = true
						}
					}
					for _, sa := range stored {
						entry := managedAgyEntry{acct: sa, name: sa.Name}
						if activeDoc != nil && sa.Doc.IdentityKey() == activeDoc.IdentityKey() {
							activeManagedAgy = true
							entry.isActive = true
							entry.seedRaw = activeRaw
							otherTaken := make(map[string]bool, len(taken))
							for k := range taken {
								if k != strings.ToLower(sa.Name) {
									otherTaken[k] = true
								}
							}
							if updated := agy.LiveAccountName(sa.Name, sa.Doc, activeDoc, otherTaken); updated != "" {
								entry.name = updated
							}
						}
						if accountFilter != "" && !matchAccount(entry.name, accountFilter) && !matchAccount(sa.Name, accountFilter) {
							continue
						}
						if entry.isActive {
							activeManagedAgyIncluded = true
						}
						managedAgy = append(managedAgy, entry)
					}
				}
			} else {
				agyNotes = append(agyNotes, fmt.Sprintf("agy/store: %v", err))
			}
		}()
	}

	mgrWG.Wait()
	notes = append(notes, codexNotes...)
	notes = append(notes, agyNotes...)

	agyLocalActive := agyActiveLocalAccounts(cfg)
	liveConfigAccountName := func(pa config.ProviderAccount) string {
		if !strings.EqualFold(pa.Account, "local") {
			return pa.Account
		}
		switch {
		case pa.ProviderID == "codex" && codexLocalActive[pa.Account] && activeCodexDoc != nil:
			if live := activeCodexDoc.DefaultAccountName(); live != "" {
				return live
			}
		case pa.ProviderID == "antigravity" && agyLocalActive[pa.Account] && activeAgyDoc != nil:
			if live := activeAgyDoc.DefaultAccountName(); live != "" {
				return live
			}
		}
		return pa.Account
	}
	isSuppressedActiveLocal := func(pa config.ProviderAccount) bool {
		if pa.ProviderID == "codex" && codexLocalActive[pa.Account] && activeManagedCodex && (accountFilter == "" || activeManagedCodexIncluded) {
			return true
		}
		if pa.ProviderID == "antigravity" && agyLocalActive[pa.Account] && activeManagedAgy && (accountFilter == "" || activeManagedAgyIncluded) {
			return true
		}
		return false
	}

	// Collect matching config accounts and resolve their credentials in
	// parallel (opencode auth export, keyring reads, local file probes) so
	// slow local sources do not serialize startup before network calls begin.
	type configCandidate struct {
		pa          config.ProviderAccount
		accountName string
		custom      *config.CustomProvider
		fullName    string
		short       string
	}
	allAccounts := cfg.AllAccounts()
	accountCount := map[string]int{}
	for _, pa := range allAccounts {
		if isSuppressedActiveLocal(pa) {
			continue
		}
		accountCount[pa.ProviderID]++
	}
	if len(managedCodex) > 0 {
		accountCount["codex"] += len(managedCodex)
	}
	if len(managedAgy) > 0 {
		accountCount["antigravity"] += len(managedAgy)
	}

	candidates := make([]configCandidate, 0, len(allAccounts))
	for _, pa := range allAccounts {
		if providerFilter != "" && pa.ProviderID != providerFilter {
			continue
		}
		if isSuppressedActiveLocal(pa) {
			continue
		}
		accountName := liveConfigAccountName(pa)
		if accountFilter != "" && !matchAccount(accountName, accountFilter) && !matchAccount(pa.Account, accountFilter) {
			continue
		}
		enabled := false
		var custom *config.CustomProvider
		if c, ok := cfg.Custom[pa.ProviderID]; ok {
			cCopy := c
			custom = &cCopy
			enabled = c.Enabled
		} else if p, ok := cfg.Providers[pa.ProviderID]; ok {
			enabled = p.Enabled
		}
		if !enabled {
			continue
		}
		fullName := displayName(pa.ProviderID, pa.Data.Plan, custom)
		short := presetShortName(pa.ProviderID, pa.Data.Plan)
		if custom != nil {
			// Custom providers may inherit a catalog name/region.
			fullName = providerDisplayName(cfg, pa.ProviderID)
			short = providerShortName(cfg, pa.ProviderID)
		}
		candidates = append(candidates, configCandidate{
			pa:          pa,
			accountName: accountName,
			custom:      custom,
			fullName:    fullName,
			short:       short,
		})
	}

	type resolvedConfigTarget struct {
		query      func() (*provider.Usage, error)
		resetQuery func() (*provider.CodexResetCredits, error)
		note       string
	}
	resolved := make([]resolvedConfigTarget, len(candidates))
	if len(candidates) > 0 {
		resolveSem := make(chan struct{}, 8)
		var resWG sync.WaitGroup
		for i, cand := range candidates {
			resWG.Add(1)
			go func(idx int, c configCandidate) {
				defer resWG.Done()
				resolveSem <- struct{}{}
				defer func() { <-resolveSem }()

				pa := c.pa
				custom := c.custom
				var (
					q   func() (*provider.Usage, error)
					err error
				)
				switch {
				case custom != nil:
					q, err = resolveCustomKey(*custom, pa.ProviderID, pa.Account)
				case pa.Data.Source == config.SourceArkcli:
					if pa.ProviderID != "volcengine" {
						err = fmt.Errorf("%s", i18n.T("error.query.arkcli_source_only"))
					} else if !arkcliAvailable() {
						err = errors.New(i18n.T("provider.volcengine.arkcli_required"))
					} else {
						// Credential-free: arkcli's login state (selected via
						// the account's profile) is the credential.
						acc := cfg.Providers["volcengine"].Accounts[pa.Account]
						plan, profile := volcenginePlanProfile(cfg, pa.Account)
						p := provider.NewVolcengineProvider("", plan, profile, acc.ArkcliHome)
						q = func() (*provider.Usage, error) { return p.GetUsage() }
					}
				case pa.Data.Source == config.SourceLocal, pa.Data.Source == config.SourceCLI:
					// Both read a credential owned by an official tool; the
					// local resolver picks the reader by provider id.
					q, err = resolveLocalKey(cfg, pa.ProviderID, pa.Account)
				default:
					var key string
					key, err = resolveStoredKey(pa.ProviderID, pa.Account)
					if err == nil {
						if pa.ProviderID == "volcengine" {
							acc := cfg.Providers["volcengine"].Accounts[pa.Account]
							plan, profile := volcenginePlanProfile(cfg, pa.Account)
							p := provider.NewVolcengineProvider(key, plan, profile, acc.ArkcliHome)
							q = func() (*provider.Usage, error) { return p.GetUsage() }
						} else if kq, ok := provider.LookupKeyQuery(pa.ProviderID); ok {
							endpoint := ""
							if p, ok := cfg.Providers[pa.ProviderID]; ok {
								endpoint = p.Endpoint
							}
							q = func() (*provider.Usage, error) { return kq(key, endpoint) }
						} else {
							err = fmt.Errorf("%s", i18n.T("error.query.no_query_impl", pa.ProviderID))
						}
					}
				}
				if err != nil {
					resolved[idx].note = fmt.Sprintf("%s/%s: %v", pa.ProviderID, display.MaskAccount(c.accountName), err)
					return
				}
				resolved[idx].query = q
				if pa.ProviderID == "codex" {
					if rq, rqErr := codexResetQueryForAccount(cfg, pa.Account); rqErr == nil {
						resolved[idx].resetQuery = rq
					}
				}
			}(i, cand)
		}
		resWG.Wait()
	}

	for i, cand := range candidates {
		res := resolved[i]
		if res.note != "" {
			notes = append(notes, res.note)
			continue
		}
		pa := cand.pa
		accountName := cand.accountName
		name := cand.short
		if accountCount[pa.ProviderID] > 1 {
			name = cand.short + " · " + display.MaskAccount(accountName)
		}
		isDef := pa.Account == defaultAccountFor(cfg, pa.ProviderID)
		isActive := false
		switch {
		case pa.ProviderID == "codex" && codexLocalActive[pa.Account]:
			isActive = true
		case pa.ProviderID == "antigravity" && agyLocalActive[pa.Account]:
			isActive = true
		case pa.Data.Source == config.SourceLocal && pa.Data.LocalTool == "opencode":
			isActive = localtools.IsActive(pa.Data)
		}
		targets = append(targets, queryTarget{
			ProviderID:   pa.ProviderID,
			Account:      accountName,
			Display:      cand.fullName,
			ShortDisplay: cand.short,
			AccountLabel: display.MaskAccount(accountName),
			Plan:         pa.Data.Plan,
			Mode:         providerModeOf(cfg, pa.ProviderID),
			Name:         name,
			Active:       isActive,
			Default:      isDef,
			query:        res.query,
			resetQuery:   res.resetQuery,
		})
	}

	if codexManager != nil {
		fullName := displayName("codex", "", nil)
		short := presetShortName("codex", "")
		endpoint := ""
		if p, ok := cfg.Providers["codex"]; ok {
			endpoint = p.Endpoint
		}
		for _, entry := range managedCodex {
			sa := entry.acct
			accountName := entry.name
			if accountName == "" {
				accountName = sa.Name
			}
			name := short
			if accountCount["codex"] > 1 {
				name = short + " · " + display.MaskAccount(accountName)
			}
			path := entry.path
			query := func() (*provider.Usage, error) {
				p := provider.NewCodexProviderWithEndpoint(path, endpoint)
				return p.GetUsage()
			}
			resetQuery := func() (*provider.CodexResetCredits, error) {
				p := provider.NewCodexProviderWithEndpoint(path, endpoint)
				return p.GetResetCredits()
			}
			plan := sa.Doc.Plan
			if entry.isActive && activeCodexDoc != nil && activeCodexDoc.Plan != "" {
				plan = activeCodexDoc.Plan
			}
			targets = append(targets, queryTarget{
				ProviderID:   "codex",
				Account:      accountName,
				Display:      fullName,
				ShortDisplay: short,
				AccountLabel: display.MaskAccount(accountName),
				Plan:         plan,
				Mode:         providerModeOf(cfg, "codex"),
				Name:         name,
				Active:       entry.isActive,
				query:        query,
				resetQuery:   resetQuery,
			})
		}
	}
	if agyManager != nil && len(managedAgy) > 0 {
		fullName := displayName("antigravity", "", nil)
		short := presetShortName("antigravity", "")
		for _, entry := range managedAgy {
			sa := entry.acct
			accountName := entry.name
			if accountName == "" {
				accountName = sa.Name
			}
			name := short
			if accountCount["antigravity"] > 1 {
				name = short + " · " + display.MaskAccount(accountName)
			}
			var query func() (*provider.Usage, error)
			if entry.isActive && runtime.GOOS == "windows" {
				query = func() (*provider.Usage, error) {
					return provider.NewAntigravityProvider().GetUsage()
				}
			} else {
				prof, err := agyManager.ProfileForAccount(sa)
				if err != nil {
					notes = append(notes, fmt.Sprintf("agy/%s: %v", display.MaskAccount(accountName), err))
					continue
				}
				if len(entry.seedRaw) > 0 {
					prof.SeedRaw = entry.seedRaw
				}
				profile := prof
				query = func() (*provider.Usage, error) {
					p := provider.NewAntigravityProviderWithProfile(profile)
					return p.GetUsage()
				}
			}
			targets = append(targets, queryTarget{
				ProviderID:   "antigravity",
				Account:      accountName,
				Display:      fullName,
				ShortDisplay: short,
				AccountLabel: display.MaskAccount(accountName),
				Mode:         providerModeOf(cfg, "antigravity"),
				Name:         name,
				Active:       entry.isActive,
				query:        query,
			})
		}
	}
	assignProviderCodes(targets)
	return targets, notes, nil
}

// codexResetQueryForAccount builds the read-only reset-credit detail closure
// for one configured Codex account. It mirrors the credential resolution in
// resolveLocalKey/buildTargets so the detail endpoint uses the same account
// identity and endpoint as the quota response.
func codexResetQueryForAccount(cfg *config.Config, account string) (func() (*provider.CodexResetCredits, error), error) {
	preset, ok := cfg.Providers["codex"]
	if !ok {
		return nil, errors.New(i18n.T("error.query.provider_no_local", "codex"))
	}
	acc, ok := preset.Accounts[account]
	if !ok {
		return nil, fmt.Errorf("%s", i18n.T("gui.api.account_not_found"))
	}
	endpoint := preset.Endpoint
	if acc.LocalTool != "" {
		secret, kind, err := localtools.Resolve(acc)
		if err != nil {
			return nil, err
		}
		if kind != localtools.KindOAuth {
			return nil, errors.New(i18n.T("error.query.local_not_oauth", "codex"))
		}
		return func() (*provider.CodexResetCredits, error) {
			return provider.NewCodexProviderWithToken(secret, endpoint).GetResetCredits()
		}, nil
	}
	if acc.Source == config.SourceLocal || acc.Source == config.SourceCLI {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, fmt.Errorf("%s", i18n.T("error.query.home", err))
		}
		credPath := preset.CredentialPath("codex", home)
		if credPath == "" {
			return nil, fmt.Errorf("%s", i18n.T("error.query.no_cred_path", "codex"))
		}
		if _, err := os.Stat(credPath); err != nil {
			return nil, fmt.Errorf("%s", i18n.T("error.query.local_not_found", credPath))
		}
		return func() (*provider.CodexResetCredits, error) {
			return provider.NewCodexProviderWithEndpoint(credPath, endpoint).GetResetCredits()
		}, nil
	}
	key, err := resolveStoredKey("codex", account)
	if err != nil {
		return nil, err
	}
	return func() (*provider.CodexResetCredits, error) {
		return provider.NewCodexProviderWithToken(key, endpoint).GetResetCredits()
	}, nil
}

// agyActiveLocalAccounts returns config antigravity account names whose
// query reads the current active agy login.
func agyActiveLocalAccounts(cfg *config.Config) map[string]bool {
	out := map[string]bool{}
	p, ok := cfg.Providers["antigravity"]
	if !ok {
		return out
	}
	for name, acc := range p.Accounts {
		if acc.Source == config.SourceLocal || acc.Source == config.SourceCLI {
			out[name] = true
		}
	}
	return out
}

// codexActiveLocalAccounts returns config local Codex account names whose
// query reads the active auth file (legacy local accounts with no
// LocalTool/LocalHome override).
func codexActiveLocalAccounts(cfg *config.Config, activePath string) map[string]bool {
	out := map[string]bool{}
	p, ok := cfg.Providers["codex"]
	if !ok {
		return out
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return out
	}
	activeAbs, _ := filepath.Abs(codex.ExpandPath(activePath))
	sameAsActive := func(path string) bool {
		if path == "" {
			return false
		}
		abs, _ := filepath.Abs(codex.ExpandPath(path))
		return abs == activeAbs
	}
	legacyPath := p.CredentialPath("codex", home)
	for name, acc := range p.Accounts {
		if acc.Source != config.SourceLocal {
			continue
		}
		switch acc.LocalTool {
		case "":
			if sameAsActive(legacyPath) {
				out[name] = true
			}
		case "codex":
			accHome := acc.LocalHome
			if accHome == "" {
				accHome = home
			}
			if sameAsActive(config.CodexAuthPath(accHome)) {
				out[name] = true
			}
		}
	}
	return out
}

// providerCode returns a short fallback code only for exceptionally long
// custom names. Normal vendor names (Kimi, MiniMax, SiliconFlow, ...) are
// shown in full; abbreviations confused users.
func providerCode(name string, taken map[string]int) string {
	if runewidth.StringWidth(name) <= 22 {
		return ""
	}
	code := abbreviateProviderName(name)
	taken[code]++
	if n := taken[code]; n > 1 {
		code = fmt.Sprintf("%s%d", code, n)
	}
	return code
}

// abbreviateProviderName derives an uppercase code (max 4 chars) from a
// display name: word initials when there are several words, otherwise the
// leading letters ("Z.ai GLM" -> "ZG", "deepseek" -> "DE").
func abbreviateProviderName(name string) string {
	var initials []rune
	startWord := true
	for _, r := range name {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			startWord = true
			continue
		}
		if startWord {
			initials = append(initials, unicode.ToUpper(r))
			startWord = false
		}
	}
	if len(initials) < 2 {
		letters := []rune{}
		for _, r := range name {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				letters = append(letters, unicode.ToUpper(r))
			}
		}
		initials = letters
	}
	if len(initials) > 4 {
		initials = initials[:4]
	}
	return string(initials)
}

// assignProviderCodes fills the ProviderCode of every target in place.
func assignProviderCodes(targets []queryTarget) {
	taken := map[string]int{}
	for i := range targets {
		targets[i].ProviderCode = providerCode(targets[i].ShortDisplay, taken)
	}
}

// volcenginePlanProfile returns the plan and arkcli profile configured for a
// volcengine account, defaulting the plan to coding.
func volcenginePlanProfile(cfg *config.Config, account string) (plan, profile string) {
	plan = provider.PlanCoding
	if p, ok := cfg.Providers["volcengine"]; ok {
		if acc, ok := p.Accounts[account]; ok {
			if acc.Plan != "" {
				plan = acc.Plan
			}
			profile = acc.Profile
		}
	}
	return plan, profile
}

// runQueryTargets executes all targets concurrently and returns per-target
// results in stable (provider, account) order.
type queryResult struct {
	Target queryTarget
	Usage  *provider.Usage
	Err    error
}

// queryOverallTimeout bounds a whole quota run: one wedged provider must
// not hold the entire report hostage. Variable for test injection.
var queryOverallTimeout = 60 * time.Second

// CLI availability probes are variables so target-building tests can simulate
// installed or missing official CLIs without depending on the host PATH.
var (
	arkcliAvailable      = provider.ArkcliAvailable
	bailianAvailable     = provider.BailianAvailable
	antigravityAvailable = provider.AntigravityAvailable
)

func runQueryTargets(cfg *config.Config, targets []queryTarget) []queryResult {
	return runQueryTargetsStream(cfg, targets, nil)
}

// runQueryTargetsStream runs all targets concurrently and invokes onResult
// on the collector goroutine as each target finishes (or times out). The
// returned slice stays in the stable target order.
func runQueryTargetsStream(cfg *config.Config, targets []queryTarget, onResult func(idx int, res queryResult, done, total int)) []queryResult {
	if len(targets) == 0 {
		return nil
	}

	maxConcurrent := cfg.MaxConcurrentRequests
	if maxConcurrent <= 0 {
		maxConcurrent = 5
	}
	sem := make(chan struct{}, maxConcurrent)

	// Each worker reports through its own buffered slot so a goroutine that
	// finishes after the deadline never blocks or races with the results
	// slice (its late message is simply absorbed by the buffer).
	type resultMsg struct {
		idx int
		res queryResult
	}
	msgs := make(chan resultMsg, len(targets))

	results := make([]queryResult, len(targets))
	completed := make([]bool, len(targets))
	// Start the clock before launching anything: waiting for the semaphore
	// here would let a wedged first batch postpone the overall deadline.
	deadline := time.After(queryOverallTimeout)
	for i := range targets {
		go func(i int) {
			sem <- struct{}{}
			defer func() { <-sem }()
			usage, err := targets[i].query()
			msgs <- resultMsg{i, queryResult{Target: targets[i], Usage: usage, Err: err}}
		}(i)
	}

	total := len(targets)
	for done := 0; done < total; {
		select {
		case msg := <-msgs:
			results[msg.idx] = msg.res
			completed[msg.idx] = true
			done++
			if onResult != nil {
				onResult(msg.idx, msg.res, done, total)
			}
		case <-deadline:
			for i := range results {
				if !completed[i] {
					results[i] = queryResult{
						Target: targets[i],
						Err:    fmt.Errorf("%s", i18n.T("error.query.timeout", queryOverallTimeout)),
					}
					done++
					if onResult != nil {
						onResult(i, results[i], done, total)
					}
				}
			}
			return results
		}
	}
	return results
}

// defaultAccountFor returns the default account of a provider, if set.
func defaultAccountFor(cfg *config.Config, providerID string) string {
	if p, ok := cfg.Providers[providerID]; ok {
		return p.DefaultAccount
	}
	if c, ok := cfg.Custom[providerID]; ok {
		return c.DefaultAccount
	}
	return ""
}

// opencodeAuthPath is where opencode stores the active provider keys.
func opencodeAuthPath() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return config.OpenCodeAuthPath(home)
}

type opencodeAuthEntry struct {
	Type string `json:"type"`
	Key  string `json:"key"`
}

// opencodeAuthKey reads one API key from opencode's own auth.json. Local
// accounts use this instead of copying subscription keys into token-usage.
func opencodeAuthKey(id string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		if err == nil {
			err = errors.New("home directory is not set")
		}
		return "", fmt.Errorf("%s", i18n.T("error.query.home", err))
	}
	var lastErr error
	for _, path := range config.OpenCodeAuthPaths(home) {
		data, err := os.ReadFile(path)
		if err != nil {
			lastErr = fmt.Errorf("%s", i18n.T("error.query.opencode_auth_read", path, err))
			continue
		}
		var providers map[string]opencodeAuthEntry
		if err := json.Unmarshal(data, &providers); err != nil {
			lastErr = fmt.Errorf("%s", i18n.T("error.query.opencode_auth_parse", path, err))
			continue
		}
		entry, ok := providers[id]
		if ok && entry.Key != "" {
			return entry.Key, nil
		}
		lastErr = fmt.Errorf("%s", i18n.T("error.query.opencode_auth_missing", id, path))
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("%s", i18n.T("error.query.opencode_auth_missing", id, opencodeAuthPath()))
	}
	return "", lastErr
}

func timeNow() time.Time { return time.Now() }

// validateProviderKey does a live check of a key before persisting it.
func validateProviderKey(providerType, apiKey, endpoint string) error {
	switch providerType {
	case "opencode":
		q, _ := provider.LookupKeyQuery("opencode")
		_, err := q(apiKey, endpoint)
		return err
	case "claude":
		p := provider.NewClaudeProviderWithToken(apiKey, endpoint)
		_, err := p.GetUsage()
		return err
	case "codex":
		p := provider.NewCodexProviderWithToken(apiKey, endpoint)
		_, err := p.GetUsage()
		return err
	}
	return fmt.Errorf("%s", i18n.T("error.query.no_validation", providerType))
}

// formatRelativeTime renders a timestamp as a human-friendly relative time.
func formatRelativeTime(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return i18n.T("time.just_now")
	case d < time.Hour:
		mins := int(d.Minutes())
		if mins == 1 {
			return i18n.T("time.minute_ago")
		}
		return i18n.T("time.minutes_ago", mins)
	case d < 24*time.Hour:
		hours := int(d.Hours())
		if hours == 1 {
			return i18n.T("time.hour_ago")
		}
		return i18n.T("time.hours_ago", hours)
	case d < 30*24*time.Hour:
		days := int(d.Hours() / 24)
		if days == 1 {
			return i18n.T("time.day_ago")
		}
		return i18n.T("time.days_ago", days)
	default:
		return t.Format("2006-01-02")
	}
}
