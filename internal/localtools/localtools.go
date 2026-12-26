// Package localtools discovers credentials owned by local AI coding agents
// and resolves them again at query time. It never writes another tool's
// files and never persists secret values; the config stores a tool + ref
// pointer, and every query re-reads the source.
package localtools

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/fsutil"
)

const maxLocalToolFileBytes = 4 << 20

// readLocalToolFile reads a local-tool config/credential file while enforcing
// the discovery symlink-skipping invariant and a bounded size limit.
func readLocalToolFile(path string) ([]byte, error) {
	return fsutil.ReadRegularNoFollow(path, maxLocalToolFileBytes)
}

func isRegularDirNoFollow(path string) bool {
	info, err := os.Lstat(path)
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeSymlink == 0 && info.IsDir()
}

func isRegularFileNoFollow(path string) bool {
	info, err := os.Lstat(path)
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeSymlink == 0 && info.Mode().IsRegular()
}

// Kind is the shape of a discovered credential.
type Kind string

const (
	KindAPIKey   Kind = "api_key"
	KindOAuth    Kind = "oauth"
	KindPlatform Kind = "platform_token"
)

// Target describes the provider/account a candidate belongs to.
type Target struct {
	// Preset is true when the target is a built-in provider id
	// ("opencode", "claude", "antigravity", ...); false for a custom
	// provider defined by QueryType/BaseURL.
	Preset     bool
	ProviderID string
	QueryType  string
	BaseURL    string
	Plan       string
	Region     string
}

// Candidate is one importable local account.
type Candidate struct {
	Tool        string // stable id: opencode, dsh, mcode, zcode, kimi-code
	ToolLabel   string // human label: OpenCode, DSH, MiniMax Code, ...
	Target      Target
	SourcePath  string
	LocalRef    string // tool-specific pointer persisted in Account.LocalRef
	LocalHome   string // HOME used to resolve the source (cross-platform)
	AccountHint string // readable identity/label; empty means fall back to tool
	Secret      string // in-memory only, never persisted
	Kind        Kind
	Active      bool
	Supported   bool
	Reason      string // why an unsupported candidate cannot be used
}

// ScanOptions controls first-run / `tu import` discovery.
type ScanOptions struct {
	// IncludeWindows adds Windows user profiles when running under WSL.
	IncludeWindows bool
}

// Scan discovers candidates from every supported local coding agent.
// Detectors are deliberately independent: one broken tool never hides the
// others.
func Scan(opts ScanOptions) ([]Candidate, []string) {
	return ScanTools(nil, opts)
}

// ScanTools runs only the named detectors (all when tools is empty). A
// provider-level bootstrap uses this to avoid touching unrelated tools.
func ScanTools(tools []string, opts ScanOptions) ([]Candidate, []string) {
	homes := Homes(opts)
	var (
		out  []Candidate
		diag []string
	)
	detectors := map[string]func([]string) ([]Candidate, []string){
		"opencode":    scanOpenCode,
		"dsh":         scanDSH,
		"mcode":       scanMiniMax,
		"zcode":       scanZCode,
		"kimi-code":   scanKimiCode,
		"antigravity": scanAntigravity,
		"claude":      scanClaude,
		"codex":       scanCodex,
	}
	order := []string{"opencode", "dsh", "mcode", "zcode", "kimi-code", "antigravity", "claude", "codex"}
	if len(tools) > 0 {
		order = tools
	}
	type result struct {
		cands []Candidate
		notes []string
	}
	ch := make(chan result, len(order))
	started := 0
	for _, name := range order {
		detect, ok := detectors[name]
		if !ok {
			continue
		}
		started++
		go func(detect func([]string) ([]Candidate, []string)) {
			cands, notes := detect(homes)
			ch <- result{cands: cands, notes: notes}
		}(detect)
	}
	for i := 0; i < started; i++ {
		r := <-ch
		out = append(out, r.cands...)
		diag = append(diag, r.notes...)
	}
	out = dedupe(out)
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.ToolLabel != b.ToolLabel {
			return strings.ToLower(a.ToolLabel) < strings.ToLower(b.ToolLabel)
		}
		if a.Target.ProviderID != b.Target.ProviderID {
			return a.Target.ProviderID < b.Target.ProviderID
		}
		return strings.ToLower(a.AccountHint) < strings.ToLower(b.AccountHint)
	})
	return out, diag
}

// Homes returns the user homes to inspect. Native home is always first;
// Windows profiles are appended only when explicitly requested under WSL.
func Homes(opts ScanOptions) []string {
	var homes []string
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		homes = append(homes, home)
	}
	if opts.IncludeWindows && IsWSL() {
		for _, home := range windowsHomes() {
			homes = appendUnique(homes, home)
		}
	}
	return homes
}

// IsWSL reports whether the process runs inside Windows Subsystem for Linux.
func IsWSL() bool {
	if runtime.GOOS != "linux" {
		return false
	}
	return os.Getenv("WSL_DISTRO_NAME") != "" || os.Getenv("WSL_INTEROP") != ""
}

func windowsHomes() []string {
	var homes []string
	// /mnt/c/Users is the normal location. Keep the glob narrow: scanning
	// every mounted drive on every run would be slow and surprising.
	entries, err := filepath.Glob("/mnt/c/Users/*")
	if err != nil {
		return nil
	}
	for _, home := range entries {
		base := strings.ToLower(filepath.Base(home))
		if base == "public" || base == "default" || base == "default user" || base == "all users" {
			continue
		}
		if isRegularDirNoFollow(home) {
			homes = append(homes, home)
		}
	}
	return homes
}

func appendUnique(list []string, value string) []string {
	for _, item := range list {
		if item == value {
			return list
		}
	}
	return append(list, value)
}

// dedupe removes the same secret discovered through multiple sources.
// When the same credential appears twice, the active copy wins.
func dedupe(in []Candidate) []Candidate {
	seen := map[string]int{}
	out := make([]Candidate, 0, len(in))
	for _, c := range in {
		if c.Secret == "" {
			continue
		}
		key := c.Target.ProviderID + "|" + c.Target.QueryType + "|" + c.Target.BaseURL + "|" + string(c.Kind) + "|" + secretHash(c.Secret)
		if idx, ok := seen[key]; ok {
			if c.Active && !out[idx].Active {
				out[idx] = c
			}
			continue
		}
		seen[key] = len(out)
		out = append(out, c)
	}
	return out
}

func secretHash(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return fmt.Sprintf("%x", sum[:8])
}

// Resolve reads the current credential for a source=local account. It is
// called on every query so rotations and account switches are visible
// without restarting the monitor.
func Resolve(acc config.Account) (string, Kind, error) {
	if acc.LocalTool == "" {
		return "", "", fmt.Errorf("account has no local tool")
	}
	switch acc.LocalTool {
	case "opencode":
		return resolveOpenCode(acc)
	case "dsh":
		return resolveDSH(acc)
	case "mcode":
		return resolveMiniMax(acc)
	case "zcode":
		return resolveZCode(acc)
	case "kimi-code":
		return resolveKimiCode(acc)
	case "claude", "codex":
		return resolveNative(acc)
	}
	return "", "", fmt.Errorf("unsupported local tool %q", acc.LocalTool)
}

// IsActive reports whether a local-tool account is currently marked active in
// its owning tool (for example OpenCode 2's active credential flag in
// opencode.db). It is read-only and reuses the in-process export cache.
func IsActive(acc config.Account) bool {
	if acc.Source != config.SourceLocal {
		return false
	}
	if acc.LocalTool == "opencode" {
		return isOpenCodeActive(acc)
	}
	return false
}

// AccountName returns the default account name for a candidate. Readable
// identities win; otherwise the source tool name is used, falling back to
// "local" when the source is the same tool as the provider.
func (c Candidate) AccountName() string {
	if c.AccountHint != "" {
		return c.AccountHint
	}
	if c.Target.Preset && strings.EqualFold(c.Tool, c.Target.ProviderID) {
		return "local"
	}
	return c.ToolLabel
}
