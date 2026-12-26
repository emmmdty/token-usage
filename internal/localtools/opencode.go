package localtools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/envutil"
	"github.com/emmmdty/token-usage/internal/provider"
)

type openCodeCredential struct {
	ID            string
	IntegrationID string
	Label         string
	Active        bool
	Type          string // key | oauth
	Secret        string
	BaseURL       string // opencode.json provider.<id>.options.baseURL
}

func scanOpenCode(homes []string) ([]Candidate, []string) {
	var (
		out  []Candidate
		diag []string
	)
	bin, _ := exec.LookPath("opencode")
	for _, home := range homes {
		for _, dir := range openCodeDataDirs(home) {
			authPath := filepath.Join(dir, "auth.json")
			configs := openCodeConfigFiles(home)
			db := filepath.Join(dir, "opencode.db")

			seenInHome := map[string]bool{}

			// OpenCode 2 stores credentials in opencode.db. The official
			// CLI is the supported read path; it also exposes multiple
			// accounts, user-renamed labels and the active flag.
			var dbEntries []openCodeCredential
			dbAvailable := false
			if bin != "" {
				if isRegularFileNoFollow(db) {
					entries, err := exportOpenCode(bin, home)
					if err != nil {
						diag = append(diag, fmt.Sprintf("%s: %v", filepath.Join(home, "OpenCode"), err))
					} else {
						dbEntries = entries
						dbAvailable = true
					}
				}
			}

			// Legacy auth.json (OpenCode 1.x). When the v2 export is
			// available, it wins for every integration it knows; old
			// auth.json copies are often stale duplicates.
			authEntries, _ := readOpenCodeAuth(authPath)
			out = append(out, openCodeCredentialCandidates(home, authPath, db, authEntries, dbEntries, dbAvailable, seenInHome)...)

			// Custom provider keys in opencode.json/opencode.jsonc.
			for _, cfgPath := range configs {
				entries, err := readOpenCodeConfig(cfgPath)
				if err != nil {
					continue
				}
				for _, e := range entries {
					ref := "config:" + e.ID
					if seenInHome[ref] {
						continue
					}
					if c, ok := openCodeCandidate(home, cfgPath, ref, e); ok {
						out = append(out, c)
						seenInHome[ref] = true
					}
				}
			}
		}
	}
	return out, diag
}

// openCodeCredentialCandidates merges v2 database exports with legacy
// auth.json entries. When v2 export succeeded, legacy entries for the same
// integration are discarded so stale auth.json keys cannot shadow the DB.
func openCodeCredentialCandidates(home, authPath, dbPath string, authEntries, dbEntries []openCodeCredential, dbAvailable bool, seen map[string]bool) []Candidate {
	var out []Candidate
	dbIntegrations := make(map[string]bool, len(dbEntries))
	for _, e := range dbEntries {
		dbIntegrations[e.IntegrationID] = true
	}
	for _, e := range dbEntries {
		ref := "cred:" + e.IntegrationID + ":" + e.ID
		if seen[ref] {
			continue
		}
		if c, ok := openCodeCandidate(home, dbPath, ref, e); ok {
			out = append(out, c)
			seen[ref] = true
		}
	}
	for _, e := range authEntries {
		if dbAvailable && dbIntegrations[e.IntegrationID] {
			continue
		}
		ref := "auth:" + e.ID
		if seen[ref] {
			continue
		}
		if c, ok := openCodeCandidate(home, authPath, ref, e); ok {
			out = append(out, c)
			seen[ref] = true
		}
	}
	return out
}

func openCodeDataDirs(home string) []string {
	var dirs []string
	if xdg := os.Getenv("XDG_DATA_HOME"); xdg != "" && sameHome(home) {
		dirs = append(dirs, filepath.Join(xdg, "opencode"))
	}
	dirs = append(dirs, filepath.Join(home, ".local", "share", "opencode"))
	return dedupeStrings(dirs)
}

func openCodeConfigFiles(home string) []string {
	var files []string
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" && sameHome(home) {
		files = append(files, filepath.Join(xdg, "opencode", "opencode.json"), filepath.Join(xdg, "opencode", "opencode.jsonc"))
	}
	base := filepath.Join(home, ".config", "opencode")
	files = append(files, filepath.Join(base, "opencode.json"), filepath.Join(base, "opencode.jsonc"))
	if env := os.Getenv("OPENCODE_CONFIG"); env != "" && sameHome(home) {
		files = append(files, env)
	}
	return dedupeStrings(files)
}

func sameHome(home string) bool {
	current, err := os.UserHomeDir()
	if err != nil || current == "" || home == "" {
		return false
	}
	if runtime.GOOS == "windows" {
		return strings.EqualFold(filepath.Clean(current), filepath.Clean(home))
	}
	return filepath.Clean(current) == filepath.Clean(home)
}

func readOpenCodeAuth(path string) ([]openCodeCredential, error) {
	data, err := readLocalToolFile(path)
	if err != nil {
		return nil, err
	}
	var raw map[string]struct {
		Type    string `json:"type"`
		Key     string `json:"key"`
		Access  string `json:"access"`
		Refresh string `json:"refresh"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	out := make([]openCodeCredential, 0, len(raw))
	for id, entry := range raw {
		secret := entry.Key
		kind := string(KindAPIKey)
		if entry.Type == "oauth" {
			secret = entry.Access
			kind = string(KindOAuth)
		}
		if secret == "" {
			continue
		}
		out = append(out, openCodeCredential{
			ID:            id,
			IntegrationID: id,
			Label:         id,
			Secret:        secret,
			Type:          kind,
			Active:        true,
		})
	}
	return out, nil
}

type openCodeCacheEntry struct {
	entries   []openCodeCredential
	fetchedAt time.Time
	dbModTime time.Time
	dbSize    int64
}

const openCodeExportCacheTTL = 10 * time.Second

var (
	openCodeExportMu    sync.Mutex
	openCodeExportCache = map[string]openCodeCacheEntry{}
)

func openCodeDBStamp(home string) (time.Time, int64) {
	for _, dir := range openCodeDataDirs(home) {
		db := filepath.Join(dir, "opencode.db")
		if info, err := os.Lstat(db); err == nil && info.Mode()&os.ModeSymlink == 0 && info.Mode().IsRegular() {
			return info.ModTime(), info.Size()
		}
	}
	return time.Time{}, 0
}

// exportOpenCodeCached shares one `opencode auth export` briefly across
// accounts queried together while expiring quickly (and on opencode.db
// modification) so long-lived GUI/tray processes pick up key rotations and
// account switches without restart.
func exportOpenCodeCached(bin, home string) ([]openCodeCredential, error) {
	key := bin + "|" + home
	modTime, size := openCodeDBStamp(home)
	now := time.Now()
	openCodeExportMu.Lock()
	if entry, ok := openCodeExportCache[key]; ok &&
		now.Sub(entry.fetchedAt) < openCodeExportCacheTTL &&
		entry.dbModTime.Equal(modTime) && entry.dbSize == size {
		openCodeExportMu.Unlock()
		return entry.entries, nil
	}
	openCodeExportMu.Unlock()

	entries, err := exportOpenCode(bin, home)
	if err != nil {
		return nil, err
	}
	modTime, size = openCodeDBStamp(home)
	openCodeExportMu.Lock()
	openCodeExportCache[key] = openCodeCacheEntry{
		entries:   entries,
		fetchedAt: time.Now(),
		dbModTime: modTime,
		dbSize:    size,
	}
	openCodeExportMu.Unlock()
	return entries, nil
}

func exportOpenCode(bin, home string) ([]openCodeCredential, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "auth", "export")
	cmd.Env = homeEnv(home)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("%s", truncate(msg, 160))
	}
	var raw []struct {
		ID            string `json:"id"`
		IntegrationID string `json:"integrationID"`
		Label         string `json:"label"`
		Active        bool   `json:"active"`
		Value         struct {
			Type   string `json:"type"`
			Key    string `json:"key"`
			Access string `json:"access"`
		} `json:"value"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &raw); err != nil {
		return nil, fmt.Errorf("unexpected auth export output: %w", err)
	}
	out := make([]openCodeCredential, 0, len(raw))
	for _, e := range raw {
		secret := e.Value.Key
		kind := string(KindAPIKey)
		if e.Value.Type == "oauth" {
			secret = e.Value.Access
			kind = string(KindOAuth)
		}
		if secret == "" {
			continue
		}
		out = append(out, openCodeCredential{
			ID:            e.ID,
			IntegrationID: e.IntegrationID,
			Label:         e.Label,
			Active:        e.Active,
			Type:          kind,
			Secret:        secret,
		})
	}
	return out, nil
}

func readOpenCodeConfig(path string) ([]openCodeCredential, error) {
	data, err := readLocalToolFile(path)
	if err != nil {
		return nil, err
	}
	data = stripJSONComments(data)
	var doc struct {
		Provider map[string]struct {
			Name    string `json:"name"`
			NPM     string `json:"npm"`
			Options struct {
				APIKey  string `json:"apiKey"`
				BaseURL string `json:"baseURL"`
			} `json:"options"`
		} `json:"provider"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	out := make([]openCodeCredential, 0, len(doc.Provider))
	for id, p := range doc.Provider {
		if p.Options.APIKey == "" {
			continue
		}
		out = append(out, openCodeCredential{
			ID:            id,
			IntegrationID: id,
			Label:         firstNonEmpty(p.Name, id),
			Active:        true,
			Type:          string(KindAPIKey),
			Secret:        p.Options.APIKey,
			BaseURL:       p.Options.BaseURL,
		})
	}
	return out, nil
}

func openCodeCandidate(home, sourcePath, ref string, e openCodeCredential) (Candidate, bool) {
	target, ok, reason := mapOpenCode(e.IntegrationID, e.Label, e.Secret, e.Type, e.BaseURL)
	if !ok {
		if reason == "" {
			return Candidate{}, false
		}
		// Keep unsupported OAuth/logins visible so users understand why a
		// discovered account was not imported.
		return Candidate{
			Tool:        "opencode",
			ToolLabel:   "OpenCode",
			Target:      Target{ProviderID: e.IntegrationID},
			SourcePath:  sourcePath,
			LocalRef:    ref,
			LocalHome:   home,
			AccountHint: openCodeHint(e),
			Secret:      e.Secret,
			Kind:        Kind(e.Type),
			Active:      e.Active,
			Supported:   false,
			Reason:      reason,
		}, true
	}
	kind := Kind(e.Type)
	if kind == "" {
		kind = KindAPIKey
	}
	c := Candidate{
		Tool:        "opencode",
		ToolLabel:   "OpenCode",
		Target:      target,
		SourcePath:  sourcePath,
		LocalRef:    ref,
		LocalHome:   home,
		AccountHint: openCodeHint(e),
		Secret:      e.Secret,
		Kind:        kind,
		Active:      e.Active,
		Supported:   true,
	}
	return c, true
}

func openCodeHint(e openCodeCredential) string {
	// OpenCode labels are user-editable. Keep custom names (including
	// renamed OpenCode Go keys) as account hints, but ignore generic default
	// labels such as "API key", the integration id, or numbered provider
	// titles like "OpenCode Go 3".
	label := strings.TrimSpace(e.Label)
	if label == "" {
		return ""
	}
	if strings.Contains(label, "@") {
		return label
	}
	if openCodeGenericLabel(e.IntegrationID, label) {
		return ""
	}
	return label
}

func openCodeGenericLabel(integrationID, label string) bool {
	lower := strings.ToLower(strings.TrimSpace(label))
	if lower == "" {
		return true
	}
	switch lower {
	case "api key", "api-key", "api_key", "apikey":
		return true
	}
	if lower == strings.ToLower(strings.TrimSpace(integrationID)) {
		return true
	}
	if rest, ok := strings.CutPrefix(lower, "api key "); ok && allDigits(strings.TrimSpace(rest)) {
		return true
	}
	title := strings.ToLower(strings.TrimSpace(openCodeIntegrationTitle(integrationID)))
	if title == "" {
		return false
	}
	if lower == title {
		return true
	}
	if rest, ok := strings.CutPrefix(lower, title+" "); ok {
		return allDigits(strings.TrimSpace(rest))
	}
	return false
}

func openCodeIntegrationTitle(integrationID string) string {
	switch strings.ToLower(strings.TrimSpace(integrationID)) {
	case "opencode-go", "opencode", "opencode-zen":
		return "OpenCode Go"
	case "minimax-cn-coding-plan":
		return "MiniMax Token Plan (minimax.cn)"
	case "minimax-cn":
		return "MiniMax (minimax.cn)"
	case "minimax":
		return "MiniMax"
	case "moonshotai-cn":
		return "Moonshot AI (China)"
	case "moonshotai":
		return "Moonshot AI"
	case "deepseek":
		return "DeepSeek"
	}
	return ""
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// mapOpenCode maps an OpenCode integration id/label to the provider that
// can query its quota. It deliberately knows the subscription ids that
// matter for this project; unknown keys with a base URL become
// openai-compatible custom providers.
func mapOpenCode(id, label, secret, kind, baseURL string) (Target, bool, string) {
	key := strings.ToLower(strings.TrimSpace(id))
	name := strings.ToLower(strings.TrimSpace(label))
	joined := key + " " + name
	isOAuth := strings.EqualFold(kind, string(KindOAuth))

	switch {
	case key == "opencode-go" || key == "opencode" || key == "opencode-zen":
		return Target{Preset: true, ProviderID: "opencode"}, true, ""
	case key == "anthropic" && isOAuth:
		return Target{Preset: true, ProviderID: "claude"}, true, ""
	case key == "openai" && isOAuth:
		return Target{}, false, "OpenAI OAuth is not supported by the Codex quota reader; keep using the Codex CLI login"
	case strings.Contains(joined, "deepseek"):
		return customTarget("deepseek", "deepseek", provider.EndpointDeepSeek, "payg", ""), true, ""
	case strings.Contains(joined, "kimi") || strings.Contains(joined, "moonshot"):
		if strings.Contains(joined, "coding") || strings.Contains(joined, "for-coding") || strings.Contains(joined, "kimi-code") {
			return customTarget("kimi", "kimi", provider.EndpointKimi, "token-plan", ""), true, ""
		}
		if strings.Contains(joined, "global") || strings.Contains(joined, "moonshotai") && !strings.Contains(joined, "cn") {
			return customTarget("moonshot-global", "moonshot", provider.EndpointMoonshotGlobal, "payg", "global"), true, ""
		}
		return customTarget("moonshot-cn", "moonshot", provider.EndpointMoonshotChina, "payg", "china"), true, ""
	case strings.Contains(joined, "minimax"):
		cn := strings.Contains(joined, "cn") || strings.Contains(joined, "minimaxi") || strings.Contains(joined, "china")
		base := provider.EndpointMiniMaxGlobal
		region := "global"
		if cn {
			base = provider.EndpointMiniMaxChina
			region = "china"
		}
		if strings.Contains(joined, "coding") || strings.Contains(joined, "token plan") || strings.HasPrefix(secret, "sk-cp-") {
			id := "minimax-global"
			if cn {
				id = "minimax-cn"
			}
			return customTarget(id, "minimax", base, "token-plan", region), true, ""
		}
		id := "minimax-api"
		return customTarget(id, "minimax-balance", provider.EndpointMiniMaxBalance, "payg", "china"), true, ""
	case strings.Contains(joined, "zai") || strings.Contains(joined, "zhipu") || strings.Contains(joined, "bigmodel") || strings.Contains(joined, "glm"):
		if strings.Contains(joined, "global") || strings.Contains(joined, "z.ai") {
			return customTarget("glm-global", "zai-glm", provider.EndpointZaiGlobal, "token-plan", "global"), true, ""
		}
		return customTarget("glm-cn", "zai-glm", provider.EndpointZaiChina, "token-plan", "china"), true, ""
	case strings.Contains(joined, "openrouter"):
		return customTarget("openrouter", "openrouter", provider.EndpointOpenRouter, "payg", ""), true, ""
	case strings.Contains(joined, "siliconflow"):
		return customTarget("siliconflow-cn", "siliconflow", provider.EndpointSiliconFlowChina, "payg", "china"), true, ""
	}
	// Unknown OpenCode integrations stay usable when they point at an
	// explicit compatible endpoint; without a base URL there is no generic
	// quota URL to query.
	if strings.TrimSpace(baseURL) != "" && strings.TrimSpace(id) != "" {
		return customTarget(strings.TrimSpace(id), "openai-compatible", strings.TrimSuffix(strings.TrimSpace(baseURL), "/"), "payg", ""), true, ""
	}
	return Target{}, false, ""
}

func customTarget(id, queryType, baseURL, plan, region string) Target {
	return Target{
		ProviderID: id,
		QueryType:  queryType,
		BaseURL:    baseURL,
		Plan:       plan,
		Region:     region,
	}
}

func resolveOpenCode(acc config.Account) (string, Kind, error) {
	home := acc.LocalHome
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	ref := acc.LocalRef
	switch {
	case strings.HasPrefix(ref, "auth:"):
		id := strings.TrimPrefix(ref, "auth:")
		for _, dir := range openCodeDataDirs(home) {
			entries, err := readOpenCodeAuth(filepath.Join(dir, "auth.json"))
			if err != nil {
				continue
			}
			for _, e := range entries {
				if e.ID == id {
					return e.Secret, Kind(e.Type), nil
				}
			}
		}
		return "", "", fmt.Errorf("OpenCode auth entry %q no longer exists", id)
	case strings.HasPrefix(ref, "cred:"):
		rest := strings.TrimPrefix(ref, "cred:")
		parts := strings.SplitN(rest, ":", 2)
		if len(parts) != 2 {
			return "", "", fmt.Errorf("invalid OpenCode credential reference %q", ref)
		}
		bin, err := exec.LookPath("opencode")
		if err != nil {
			return "", "", fmt.Errorf("opencode CLI is required to read credential %q", ref)
		}
		entries, err := exportOpenCodeCached(bin, home)
		if err != nil {
			return "", "", err
		}
		for _, e := range entries {
			if e.IntegrationID == parts[0] && e.ID == parts[1] {
				return e.Secret, Kind(e.Type), nil
			}
		}
		return "", "", fmt.Errorf("OpenCode credential %q no longer exists", ref)
	case strings.HasPrefix(ref, "config:"):
		id := strings.TrimPrefix(ref, "config:")
		for _, path := range openCodeConfigFiles(home) {
			entries, err := readOpenCodeConfig(path)
			if err != nil {
				continue
			}
			for _, e := range entries {
				if e.ID == id {
					return e.Secret, KindAPIKey, nil
				}
			}
		}
		return "", "", fmt.Errorf("OpenCode provider %q no longer has an API key", id)
	}
	return "", "", fmt.Errorf("unknown OpenCode reference %q", ref)
}

func isOpenCodeActive(acc config.Account) bool {
	home := acc.LocalHome
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	ref := acc.LocalRef
	switch {
	case strings.HasPrefix(ref, "cred:"):
		rest := strings.TrimPrefix(ref, "cred:")
		parts := strings.SplitN(rest, ":", 2)
		if len(parts) != 2 {
			return false
		}
		bin, err := exec.LookPath("opencode")
		if err != nil {
			return false
		}
		entries, err := exportOpenCodeCached(bin, home)
		if err != nil {
			return false
		}
		for _, e := range entries {
			if e.IntegrationID == parts[0] && e.ID == parts[1] {
				return e.Active
			}
		}
		return false
	case strings.HasPrefix(ref, "auth:"), strings.HasPrefix(ref, "config:"):
		return true
	}
	return false
}

func stripJSONComments(data []byte) []byte {
	var out bytes.Buffer
	inString := false
	escaped := false
	for i := 0; i < len(data); i++ {
		c := data[i]
		if inString {
			out.WriteByte(c)
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				inString = false
			}
			continue
		}
		if c == '"' {
			inString = true
			out.WriteByte(c)
			continue
		}
		if c == '/' && i+1 < len(data) {
			if data[i+1] == '/' {
				for i < len(data) && data[i] != '\n' {
					i++
				}
				if i < len(data) {
					out.WriteByte('\n')
				}
				continue
			}
			if data[i+1] == '*' {
				i += 2
				for i+1 < len(data) && !(data[i] == '*' && data[i+1] == '/') {
					i++
				}
				i++
				continue
			}
		}
		out.WriteByte(c)
	}
	return out.Bytes()
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	if n <= 0 {
		return "..."
	}
	cut := n
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "..."
}

func dedupeStrings(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, value := range in {
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}

func homeEnv(home string) []string {
	overrides := map[string]string{}
	if home != "" {
		overrides["HOME"] = home
		overrides["USERPROFILE"] = home
		if !sameHome(home) {
			overrides["XDG_DATA_HOME"] = filepath.Join(home, ".local", "share")
			overrides["XDG_CONFIG_HOME"] = filepath.Join(home, ".config")
		}
	}
	return envutil.SanitizedEnv(overrides)
}
