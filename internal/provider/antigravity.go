package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"errors"
	agyacct "github.com/emmmdty/token-usage/internal/agy"
	"github.com/emmmdty/token-usage/internal/display"
	"github.com/emmmdty/token-usage/internal/envutil"
	"github.com/emmmdty/token-usage/internal/i18n"
)

const (
	antigravityCacheTTL       = 15 * time.Minute
	antigravityRequestTimeout = 30 * time.Second
)

var (
	antigravityRequestGap  = 1500 * time.Millisecond
	antigravityRequestMu   sync.Mutex
	antigravityLastRequest time.Time
	antigravityNow         = time.Now
	antigravitySleep       = time.Sleep
)

// AntigravityProvider reads quota from the official Antigravity CLI.
//
// Antigravity (Google's agentic coding tool) exposes its quota through
// `agy usage --json`, not through a public HTTP API. Google's terms forbid
// third-party tools from reusing the OAuth token against the internal
// Cloud Code endpoints, so this provider deliberately shells out to the
// unmodified official CLI — the same approach used for Volcano's arkcli.
type AntigravityProvider struct {
	agy     string // resolved path, "" = not installed
	profile *agyacct.Profile
}

// NewAntigravityProvider resolves the `agy` binary from PATH.
func NewAntigravityProvider() *AntigravityProvider {
	return &AntigravityProvider{agy: lookPathAgy()}
}

// NewAntigravityProviderWithBinary builds a provider around an explicit
// binary path (tests, or a user-installed CLI outside PATH).
func NewAntigravityProviderWithBinary(bin string) *AntigravityProvider {
	return &AntigravityProvider{agy: bin}
}

// NewAntigravityProviderWithProfile queries a managed account inside its
// persistent isolated HOME instead of the active login.
func NewAntigravityProviderWithProfile(profile *agyacct.Profile) *AntigravityProvider {
	return &AntigravityProvider{agy: lookPathAgy(), profile: profile}
}

func lookPathAgy() string {
	if path := agyacct.ResolveBinary(); path != "" {
		return path
	}
	return ""
}

// AntigravityAvailable reports whether the official Antigravity CLI was
// found on PATH.
func AntigravityAvailable() bool {
	return lookPathAgy() != ""
}

// AntigravityTokenPath returns the on-disk OAuth token written by the
// Antigravity CLI. It prefers the active unified token and falls back to the
// legacy mirror.
func AntigravityTokenPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	dir := filepath.Join(home, ".gemini", "antigravity-cli")
	unified := filepath.Join(dir, "antigravity-oauth-token-unified")
	if _, err := os.Stat(unified); err == nil {
		return unified
	}
	legacy := filepath.Join(dir, "antigravity-oauth-token")
	if _, err := os.Stat(legacy); err == nil {
		return legacy
	}
	return unified
}

func (p *AntigravityProvider) Name() string {
	return "antigravity"
}

func (p *AntigravityProvider) IsAvailable() bool {
	return p.agy != ""
}

// agyUsage mirrors the JSON emitted by `agy usage --json`.
type agyUsage struct {
	Status  string `json:"status"`
	Command struct {
		Name string `json:"name"`
		Data struct {
			Groups []agyGroup `json:"groups"`
		} `json:"data"`
	} `json:"command"`
}

type agyGroup struct {
	Name    string      `json:"name"`
	Buckets []agyBucket `json:"buckets"`
}

type agyBucket struct {
	ID                string   `json:"id"`
	Name              string   `json:"name"`
	Window            string   `json:"window"`
	RemainingFraction *float64 `json:"remaining_fraction"`
	ResetTime         string   `json:"reset_time"`
}

func (p *AntigravityProvider) GetUsage() (*Usage, error) {
	if p.agy == "" {
		return nil, errors.New(i18n.T("provider.antigravity.cli_required"))
	}

	key := "antigravity:" + p.agy
	if p.profile != nil {
		key = "antigravity:profile:" + p.profile.AccountID
	} else if id := agyacct.CurrentActiveIdentity(); id != "" {
		key += ":" + id
	}

	return cachedQuery(key, antigravityCacheTTL, func() (*Usage, error) {
		if p.profile != nil {
			lock, err := p.profile.LockQuery()
			if err != nil {
				return nil, err
			}
			if lock != nil {
				defer func() { _ = lock.Release() }()
			}
			if err := p.profile.Prepare(); err != nil {
				return nil, err
			}
			usage, err := p.runUsageCLI()
			if err != nil {
				return nil, err
			}
			if err := p.profile.SyncBack(); err != nil {
				return nil, err
			}
			return usage, nil
		}
		return p.runUsageCLI()
	})
}

// antigravityProfileEnv builds the isolated environment for per-account
// agy queries. On native Windows the official CLI would otherwise read the
// global Credential Manager; marking the child as an SSH session makes it use
// only the file-backed tokens prepared under the isolated profile home.
func antigravityProfileEnv(profile *agyacct.Profile) map[string]string {
	overrides := map[string]string{
		"HOME":            profile.Home,
		"USERPROFILE":     profile.Home,
		"XDG_CONFIG_HOME": filepath.Join(profile.Home, ".config"),
		"XDG_CACHE_HOME":  filepath.Join(profile.Home, ".cache"),
		"XDG_DATA_HOME":   filepath.Join(profile.Home, ".local", "share"),
	}
	if runtime.GOOS == "windows" {
		overrides["SSH_CONNECTION"] = "127.0.0.1 1 127.0.0.1 22"
		overrides["SSH_CLIENT"] = "127.0.0.1 1 22"
		overrides["SSH_TTY"] = "token-usage-agy-profile"
		overrides["APPDATA"] = filepath.Join(profile.Home, "AppData", "Roaming")
		overrides["LOCALAPPDATA"] = filepath.Join(profile.Home, "AppData", "Local")
	}
	return overrides
}

func (p *AntigravityProvider) runUsageCLI() (*Usage, error) {
	antigravityRequestMu.Lock()
	defer antigravityRequestMu.Unlock()
	if antigravityRequestGap > 0 && !antigravityLastRequest.IsZero() {
		if remaining := antigravityRequestGap - antigravityNow().Sub(antigravityLastRequest); remaining > 0 {
			antigravitySleep(remaining)
		}
	}
	antigravityLastRequest = antigravityNow()

	ctx, cancel := context.WithTimeout(context.Background(), antigravityRequestTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, p.agy, "usage", "--json")
	overrides := map[string]string{}
	if p.profile != nil {
		overrides = antigravityProfileEnv(p.profile)
	}
	cmd.Env = envutil.SanitizedEnv(overrides)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = strings.TrimSpace(stdout.String())
		}
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("%s", i18n.T("provider.antigravity.cli_error", truncateMsg(msg, 200)))
	}
	account := ""
	if p.profile != nil {
		account = p.profile.Email
	}
	return parseAgyUsageAccount(stdout.Bytes(), account)
}

// parseAgyUsage maps `agy usage --json` output onto the shared Usage shape.
// Separate from GetUsage so the parser can be tested without spawning the
// CLI (and on every platform).
func parseAgyUsage(data []byte) (*Usage, error) {
	return parseAgyUsageAccount(data, "")
}

func parseAgyUsageAccount(data []byte, account string) (*Usage, error) {
	var out agyUsage
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("%s", i18n.T("provider.antigravity.unexpected_output", err))
	}
	if out.Status != "" && !strings.EqualFold(out.Status, "SUCCESS") {
		return nil, fmt.Errorf("%s", i18n.T("provider.antigravity.not_success", out.Status))
	}

	gemini, shared := pickAntigravityGroups(out.Command.Data.Groups)
	if gemini == nil {
		return nil, errors.New(i18n.T("provider.antigravity.no_groups"))
	}

	if account == "" {
		account = antigravityAccountEmail()
	}
	usage := &Usage{
		Provider: "antigravity",
		PlanType: "Antigravity",
		Rolling:  QuotaWindow{Status: StatusUnknown},
		Weekly:   QuotaWindow{Status: StatusUnknown},
		Monthly:  QuotaWindow{Status: StatusNone},
		Account:  account,
		RawData:  out.Command.Data.Groups,
	}

	usage.Rolling, usage.Weekly = antigravityGroupWindows(gemini)
	if usage.Rolling.Status == StatusUnknown && usage.Weekly.Status == StatusUnknown {
		return nil, errors.New(i18n.T("provider.antigravity.no_windows"))
	}

	if shared != nil {
		rolling, weekly := antigravityGroupWindows(shared)
		var parts []string
		if rolling.Status == "ok" || rolling.Status == StatusExhausted {
			parts = append(parts, fmt.Sprintf(i18n.T("provider.antigravity.note_rolling"), display.Percent(antigravityRemaining(rolling.Percent))))
		}
		if weekly.Status == "ok" || weekly.Status == StatusExhausted {
			parts = append(parts, fmt.Sprintf(i18n.T("provider.antigravity.note_weekly"), display.Percent(antigravityRemaining(weekly.Percent))))
		}
		if len(parts) > 0 {
			usage.Note = fmt.Sprintf(i18n.T("provider.antigravity.note_shared"), shared.Name, strings.Join(parts, " · "))
		}
	}

	return usage, nil
}

func antigravityGroupWindows(group *agyGroup) (rolling, weekly QuotaWindow) {
	rolling = QuotaWindow{Status: StatusUnknown}
	weekly = QuotaWindow{Status: StatusUnknown}
	for _, bucket := range group.Buckets {
		window := antigravityWindow(bucket)
		switch antigravityWindowKind(bucket.Window) {
		case "rolling":
			rolling = window
		case "weekly":
			weekly = window
		}
	}
	return rolling, weekly
}

// pickAntigravityGroups returns the Gemini group (the subscription's main
// bucket) and the remaining shared group (Claude/GPT), if present. The
// Antigravity quota panel lists them as separate groups.
func pickAntigravityGroups(groups []agyGroup) (gemini, shared *agyGroup) {
	for i := range groups {
		group := &groups[i]
		if strings.Contains(strings.ToLower(group.Name), "gemini") || groupHasBucketPrefix(group, "gemini") {
			if gemini == nil {
				gemini = group
			}
			continue
		}
		if shared == nil {
			shared = group
		}
	}
	if gemini == nil && len(groups) > 0 {
		gemini = &groups[0]
		if shared == gemini {
			shared = nil
		}
	}
	return gemini, shared
}

func groupHasBucketPrefix(group *agyGroup, prefix string) bool {
	for _, bucket := range group.Buckets {
		if strings.HasPrefix(strings.ToLower(bucket.ID), prefix) {
			return true
		}
	}
	return false
}

func antigravityRemaining(used float64) float64 {
	if math.IsNaN(used) {
		return 0
	}
	if used < 0 {
		return 100
	}
	if used > 100 {
		return 0
	}
	return 100 - used
}

func antigravityWindowKind(window string) string {
	switch strings.ToLower(strings.TrimSpace(window)) {
	case "5h", "5-hour", "5h-window", "interval", "session":
		return "rolling"
	case "weekly", "7d", "week":
		return "weekly"
	default:
		return ""
	}
}

func antigravityWindow(bucket agyBucket) QuotaWindow {
	if bucket.RemainingFraction == nil {
		return QuotaWindow{Status: StatusUnknown}
	}
	remaining := *bucket.RemainingFraction
	if remaining < 0 {
		remaining = 0
	}
	if remaining > 1 {
		remaining = 1
	}
	w := QuotaWindow{Status: "ok", Percent: clampPercent((1 - remaining) * 100)}
	markFullExhausted(&w)

	if bucket.ResetTime != "" {
		if t, err := time.Parse(time.RFC3339, bucket.ResetTime); err == nil {
			// The CLI reports the Unix epoch for a window that has not
			// started yet; render that as "no reset time" instead of 1970.
			if t.Year() > 2000 {
				w.ResetAt = t
			}
		}
	}
	return w
}

// antigravityAccountEmail reads the signed-in account email for display only,
// checking Windows Credential Manager first on Windows and falling back to
// the CLI's on-disk token files. Missing files and malformed JSON leave the
// account label blank.
func antigravityAccountEmail() string {
	if email := agyacct.CurrentActiveEmail(); email != "" {
		return email
	}
	path := AntigravityTokenPath()
	if path == "" {
		return ""
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var token struct {
		IDTokenEmail string `json:"id_token_email"`
	}
	if json.Unmarshal(data, &token) != nil {
		return ""
	}
	return token.IDTokenEmail
}
