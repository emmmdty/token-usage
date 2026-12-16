package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"errors"
	"github.com/emmmdty/token-usage/internal/envutil"
	"github.com/emmmdty/token-usage/internal/i18n"
)

// AntigravityProvider reads quota from the official Antigravity CLI.
//
// Antigravity (Google's agentic coding tool) exposes its quota through
// `agy usage --json`, not through a public HTTP API. Google's terms forbid
// third-party tools from reusing the OAuth token against the internal
// Cloud Code endpoints, so this provider deliberately shells out to the
// unmodified official CLI — the same approach used for Volcano's arkcli.
type AntigravityProvider struct {
	agy string // resolved path, "" = not installed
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

func lookPathAgy() string {
	if path, err := exec.LookPath("agy"); err == nil {
		return path
	}
	return ""
}

// AntigravityAvailable reports whether the official Antigravity CLI was
// found on PATH.
func AntigravityAvailable() bool {
	return lookPathAgy() != ""
}

// AntigravityTokenPath returns the legacy on-disk OAuth token written by
// some Antigravity CLI versions. It is only used for display (the account
// email); queries always go through the CLI.
func AntigravityTokenPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".gemini", "antigravity-cli", "antigravity-oauth-token")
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

	return cachedQuery("antigravity:"+p.agy, 5*time.Minute, func() (*Usage, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		cmd := exec.CommandContext(ctx, p.agy, "usage", "--json")
		cmd.Env = envutil.SanitizedEnv(nil)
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

		return parseAgyUsage(stdout.Bytes())
	})
}

// parseAgyUsage maps `agy usage --json` output onto the shared Usage shape.
// Separate from GetUsage so the parser can be tested without spawning the
// CLI (and on every platform).
func parseAgyUsage(data []byte) (*Usage, error) {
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

	usage := &Usage{
		Provider: "antigravity",
		PlanType: "Antigravity",
		Rolling:  QuotaWindow{Status: StatusUnknown},
		Weekly:   QuotaWindow{Status: StatusUnknown},
		Monthly:  QuotaWindow{Status: StatusNone},
		Account:  antigravityAccountEmail(),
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
			parts = append(parts, fmt.Sprintf(i18n.T("provider.antigravity.note_rolling"), antigravityRemaining(rolling.Percent)))
		}
		if weekly.Status == "ok" || weekly.Status == StatusExhausted {
			parts = append(parts, fmt.Sprintf(i18n.T("provider.antigravity.note_weekly"), antigravityRemaining(weekly.Percent)))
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

func antigravityRemaining(used int) int {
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
	used := int((1-remaining)*100 + 0.5)
	w := QuotaWindow{Status: "ok", Percent: clampPercent(used)}

	if bucket.ResetTime != "" {
		if t, err := time.Parse(time.RFC3339, bucket.ResetTime); err == nil {
			// The CLI reports the Unix epoch for a window that has not
			// started yet; render that as "no reset time" instead of 1970.
			if t.Year() > 2000 {
				w.ResetAt = t
			}
		}
	}
	if w.Percent >= 100 {
		w.Status = StatusExhausted
	}
	return w
}

// antigravityAccountEmail reads the signed-in account email from the CLI's
// token file for display only. Missing files, keyring-only installs and
// malformed JSON simply leave the account label blank.
func antigravityAccountEmail() string {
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
