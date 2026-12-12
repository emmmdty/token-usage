package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
	"unicode"

	"errors"

	"github.com/emmmdty/token-usage/internal/auth"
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
	query        func() (*provider.Usage, error)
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

// resolveStoredKey fetches a manual credential under "provider/account",
// falling back to the legacy flat key name and re-keying on success.
func resolveStoredKey(providerID, account string) (string, error) {
	composite := providerID + "/" + account
	key, err := auth.GetAPIKey("token-usage", composite)
	if err == nil {
		return key, nil
	}
	// Legacy migration: v2 stored keys under the bare account name.
	legacy, legacyErr := auth.GetAPIKey("token-usage", account)
	if legacyErr == nil {
		if storeErr := auth.StoreAPIKey("token-usage", composite, legacy); storeErr == nil {
			_ = auth.DeleteAPIKey("token-usage", account)
		}
		return legacy, nil
	}
	return "", err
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
		if !provider.AntigravityAvailable() {
			return nil, fmt.Errorf("%s", i18n.T("provider.antigravity.cli_required"))
		}
		p := provider.NewAntigravityProvider()
		return func() (*provider.Usage, error) { return p.GetUsage() }, nil
	}

	// Bailian Coding Plan quota is the official `bl` CLI's own login state.
	if providerID == "bailian" {
		if !provider.BailianAvailable() {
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
	if _, err := os.Stat(credPath); err != nil {
		return nil, fmt.Errorf("%s", i18n.T("error.query.local_not_found", credPath))
	}

	switch providerID {
	case "claude":
		p := provider.NewClaudeProviderWithEndpoint(credPath, preset.Endpoint)
		return func() (*provider.Usage, error) { return p.GetUsage() }, nil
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

// volcengineOpencodeEntry is one Volcano provider entry in opencode.json.
type volcengineOpencodeEntry struct {
	ID  string // opencode.json provider.<id>
	Key string // provider.<id>.options.apiKey
}

// volcengineOpencodeEntries parses every Volcano provider entry that
// carries an API key. opencode.json may hold several accounts at once
// (e.g. one per phone number); order follows the JSON document.
func volcengineOpencodeEntries(path string) ([]volcengineOpencodeEntry, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("%s", i18n.T("error.query.opencode_json_read", path, err))
	}
	var doc struct {
		Provider map[string]struct {
			Options struct {
				APIKey string `json:"apiKey"`
			} `json:"options"`
		} `json:"provider"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("%s", i18n.T("error.query.opencode_json_parse", path, err))
	}
	var entries []volcengineOpencodeEntry
	for id, p := range doc.Provider {
		if p.Options.APIKey != "" {
			entries = append(entries, volcengineOpencodeEntry{ID: id, Key: p.Options.APIKey})
		}
	}
	// Map order is random in Go; sort by id so detection is deterministic.
	sort.Slice(entries, func(i, j int) bool { return entries[i].ID < entries[j].ID })
	return entries, nil
}

// volcengineKeyForEntry returns the API key of one opencode.json provider
// entry, falling back to the legacy candidates ("volcengine-coding-plan",
// "coding-plan", first key) when no explicit binding is set.
func volcengineKeyForEntry(path, ref string) (string, error) {
	entries, err := volcengineOpencodeEntries(path)
	if err != nil {
		return "", err
	}
	if ref != "" {
		for _, e := range entries {
			if e.ID == ref {
				return e.Key, nil
			}
		}
		return "", fmt.Errorf("%s", i18n.T("error.query.volcengine_entry_not_found", ref, path))
	}
	for _, candidate := range []string{"volcengine-coding-plan", "coding-plan"} {
		for _, e := range entries {
			if e.ID == candidate {
				return e.Key, nil
			}
		}
	}
	if len(entries) > 0 {
		return entries[0].Key, nil
	}
	return "", fmt.Errorf("%s", i18n.T("error.query.no_api_key", path))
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

	// Count accounts per provider so single-account providers can omit the
	// account suffix in display names.
	accountCount := map[string]int{}
	for _, pa := range cfg.AllAccounts() {
		accountCount[pa.ProviderID]++
	}

	for _, pa := range cfg.AllAccounts() {
		if providerFilter != "" && pa.ProviderID != providerFilter {
			continue
		}
		if accountFilter != "" && !matchAccount(pa.Account, accountFilter) {
			continue
		}

		enabled := false
		var custom *config.CustomProvider
		if c, ok := cfg.Custom[pa.ProviderID]; ok {
			custom = &c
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
		name := short
		if accountCount[pa.ProviderID] > 1 {
			name = short + " · " + display.MaskAccount(pa.Account)
		}

		mkQuery := func() (func() (*provider.Usage, error), error) {
			switch {
			case custom != nil:
				return resolveCustomKey(*custom, pa.ProviderID, pa.Account)
			case pa.Data.Source == config.SourceArkcli:
				if pa.ProviderID != "volcengine" {
					return nil, fmt.Errorf("%s", i18n.T("error.query.arkcli_source_only"))
				}
				if !arkcliAvailable() {
					return nil, errors.New(i18n.T("provider.volcengine.arkcli_required"))
				}
				// Credential-free: arkcli's login state (selected via the
				// account's profile) is the credential.
				acc := cfg.Providers["volcengine"].Accounts[pa.Account]
				plan, profile := volcenginePlanProfile(cfg, pa.Account)
				p := provider.NewVolcengineProvider("", plan, profile, acc.ArkcliHome)
				return func() (*provider.Usage, error) { return p.GetUsage() }, nil
			case pa.Data.Source == config.SourceLocal:
				return resolveLocalKey(cfg, pa.ProviderID, pa.Account)
			default:
				key, err := resolveStoredKey(pa.ProviderID, pa.Account)
				if err != nil {
					return nil, err
				}
				if pa.ProviderID == "volcengine" {
					acc := cfg.Providers["volcengine"].Accounts[pa.Account]
					plan, profile := volcenginePlanProfile(cfg, pa.Account)
					p := provider.NewVolcengineProvider(key, plan, profile, acc.ArkcliHome)
					return func() (*provider.Usage, error) { return p.GetUsage() }, nil
				}
				if q, ok := provider.LookupKeyQuery(pa.ProviderID); ok {
					endpoint := ""
					if p, ok := cfg.Providers[pa.ProviderID]; ok {
						endpoint = p.Endpoint
					}
					return func() (*provider.Usage, error) { return q(key, endpoint) }, nil
				}
				return nil, fmt.Errorf("%s", i18n.T("error.query.no_query_impl", pa.ProviderID))
			}
		}

		query, err := mkQuery()
		if err != nil {
			notes = append(notes, fmt.Sprintf("%s/%s: %v", pa.ProviderID, display.MaskAccount(pa.Account), err))
			continue
		}

		targets = append(targets, queryTarget{
			ProviderID:   pa.ProviderID,
			Account:      pa.Account,
			Display:      fullName,
			ShortDisplay: short,
			AccountLabel: display.MaskAccount(pa.Account),
			Plan:         pa.Data.Plan,
			Mode:         providerModeOf(cfg, pa.ProviderID),
			Name:         name,
			query:        query,
		})
	}
	assignProviderCodes(targets)
	return targets, notes, nil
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

// arkcliAvailable is a variable so target-building tests can simulate an
// installed Volcano CLI without shelling out.
var arkcliAvailable = provider.ArkcliAvailable

func runQueryTargets(cfg *config.Config, targets []queryTarget) []queryResult {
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
	var wg sync.WaitGroup
	for i := range targets {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int) {
			defer wg.Done()
			defer func() { <-sem }()
			usage, err := targets[i].query()
			msgs <- resultMsg{i, queryResult{Target: targets[i], Usage: usage, Err: err}}
		}(i)
	}

	deadline := time.After(queryOverallTimeout)
	for done := 0; done < len(targets); {
		select {
		case msg := <-msgs:
			results[msg.idx] = msg.res
			completed[msg.idx] = true
			done++
		case <-deadline:
			for i := range results {
				if !completed[i] {
					results[i] = queryResult{
						Target: targets[i],
						Err:    fmt.Errorf("%s", i18n.T("error.query.timeout", queryOverallTimeout)),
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
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "share", "opencode", "auth.json")
}

type opencodeAuthEntry struct {
	Type string `json:"type"`
	Key  string `json:"key"`
}

// opencodeAuthKey reads one API key from opencode's own auth.json. Local
// accounts use this instead of copying subscription keys into token-usage.
func opencodeAuthKey(id string) (string, error) {
	path := opencodeAuthPath()
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("%s", i18n.T("error.query.opencode_auth_read", path, err))
	}
	var providers map[string]opencodeAuthEntry
	if err := json.Unmarshal(data, &providers); err != nil {
		return "", fmt.Errorf("%s", i18n.T("error.query.opencode_auth_parse", path, err))
	}
	entry, ok := providers[id]
	if !ok || entry.Key == "" {
		return "", fmt.Errorf("%s", i18n.T("error.query.opencode_auth_missing", id, path))
	}
	return entry.Key, nil
}

func timeNow() time.Time { return time.Now() }

// validateProviderKey does a live check of a key before persisting it.
func validateProviderKey(providerType, plan, apiKey, endpoint string) error {
	switch providerType {
	case "volcengine":
		p := provider.NewVolcengineProvider(apiKey, plan, "", "")
		_, err := p.GetUsage()
		return err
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
