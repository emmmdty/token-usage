package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os/exec"
	"strings"
	"time"
	"unicode/utf8"

	"errors"
	"github.com/emmmdty/token-usage/internal/envutil"
	"github.com/emmmdty/token-usage/internal/i18n"
)

// Volcengine coding/agent plan endpoints (base of the ark API).
const volcengineAPIBase = EndpointArk

// VolcengineProvider queries Volcano Engine subscription quota.
//
// Resolution order:
//  1. arkcli with an explicitly bound profile (Account.Profile) — full
//     windows for that exact login.
//  2. arkcli with an auto-matched profile: when the account's API key ends
//     with the same characters as a logged-in profile's masked key, that
//     profile provably belongs to the same account, so full windows are
//     safe. Without a match the key must NOT be queried through arkcli's
//     login (it could be a different account) and the probe is used.
//  3. API-key probe: a max_tokens=1 chat completion confirms the key works;
//     rate-limit headers are unreliable on Ark (often absent on 200), so
//     the usage is reported as unknown with a note pointing at arkcli.
type VolcengineProvider struct {
	apiKey     string
	plan       string // "coding" | "agent"
	profile    string // arkcli profile name, "" = auto-match or arkcli default
	arkcliHome string // alternate arkcli HOME (separate login), "" = real HOME
	arkcli     string // resolved path, "" = not installed
	probeBase  string // override for tests
}

func NewVolcengineProvider(apiKey, plan, profile, arkcliHome string) *VolcengineProvider {
	return &VolcengineProvider{
		apiKey:     apiKey,
		plan:       plan,
		profile:    profile,
		arkcliHome: arkcliHome,
		arkcli:     lookPathArkcli(),
	}
}

// lookPathArkcli resolves the arkcli binary once per construction.
func lookPathArkcli() string {
	if path, err := exec.LookPath("arkcli"); err == nil {
		return path
	}
	return ""
}

// ArkcliAvailable reports whether the official ark CLI was found on PATH.
func ArkcliAvailable() bool {
	return lookPathArkcli() != ""
}

// ArkcliProfile describes one login profile known to the ark CLI. Each
// Volcano account login lands in its own profile, so listing them is how
// multi-account setups are discovered.
type ArkcliProfile struct {
	Name          string `json:"name"`
	DisplayName   string `json:"display_name"`
	Type          string `json:"type"` // coding-plan | agent-plan | platform | ...
	PlanTier      string `json:"plan_tier"`
	Region        string `json:"region"`
	IsDefault     bool   `json:"is_default"`
	DefaultAPIKey string `json:"default_api_key"` // masked, e.g. "ark****fa7d"
}

// matchProfileForKey resolves the arkcli profile for an API key in the
// given arkcli HOME. Variable so tests can stub it (the real lookup shells
// out to arkcli).
var matchProfileForKey = MatchArkcliProfileForKey

// MatchArkcliProfileForKey returns the name of the arkcli profile whose
// default API key provably belongs to the given key: arkcli masks keys in
// its profile listing ("ark****fa7d"), so a profile matches when its
// visible suffix equals the key's tail. Returns "" when nothing matches
// (or the match is ambiguous and no profile is marked default).
func MatchArkcliProfileForKey(apiKey, home string) string {
	profiles, err := ArkcliProfiles(home)
	if err != nil {
		return ""
	}
	return matchProfile(profiles, apiKey)
}

func matchProfile(profiles []ArkcliProfile, apiKey string) string {
	var matches []ArkcliProfile
	for _, pr := range profiles {
		suffix := maskedKeySuffix(pr.DefaultAPIKey)
		if suffix == "" || !strings.HasSuffix(apiKey, suffix) {
			continue
		}
		if pr.IsDefault {
			return pr.Name
		}
		matches = append(matches, pr)
	}
	// A single suffix match is unambiguous; several non-default matches could
	// belong to different accounts, so refuse to guess.
	if len(matches) == 1 {
		return matches[0].Name
	}
	return ""
}

// maskedKeySuffix extracts the visible tail of a masked key ("ark****fa7d"
// -> "fa7d"). Returns "" for values without a mask or without a tail.
func maskedKeySuffix(masked string) string {
	idx := strings.LastIndex(masked, "*")
	if idx < 0 || idx == len(masked)-1 {
		return ""
	}
	return masked[idx+1:]
}

// ArkcliProfiles lists the ark CLI's login profiles via
// `arkcli profile list --format json`, resolved in the given HOME
// ("" = the real HOME).
func ArkcliProfiles(home string) ([]ArkcliProfile, error) {
	return arkcliProfiles(lookPathArkcli(), home)
}

func arkcliProfiles(bin, home string) ([]ArkcliProfile, error) {
	if bin == "" {
		return nil, errors.New(i18n.T("provider.volcengine.arkcli_required"))
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, bin, "profile", "list", "--format", "json")
	cmd.Env = arkcliEnv(home)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("%s", i18n.T("provider.volcengine.profile_list_failed", truncateMsg(msg, 200)))
	}

	var out struct {
		Profiles []ArkcliProfile `json:"profiles"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
		return nil, fmt.Errorf("%s", i18n.T("provider.volcengine.unexpected_output", err))
	}
	return out.Profiles, nil
}

// ArkcliHomeStatus describes the volc-sso login state of one arkcli HOME.
type ArkcliHomeStatus struct {
	LoggedIn   bool   `json:"logged_in"`
	SsoExpired bool   `json:"sso_expired"`
	AuthMethod string `json:"auth_method"` // sso | apikey | aksk
}

// ArkcliHomeLoginState resolves the login state of the given HOME and
// profile (either may be "") via `arkcli auth whoami --format json`. The
// profile matters when a HOME holds several logins (e.g. a dead volc-sso
// coding-plan profile alongside a permanent AK/SK platform profile): the
// check must reflect the login queries actually use. whoami degrades
// gracefully when the SSO session died — the API-key identity still
// answers, with SsoExpired set — which is exactly the state doctor needs
// to catch before quota queries degrade to n/a.
func ArkcliHomeLoginState(home, profile string) (ArkcliHomeStatus, error) {
	bin := lookPathArkcli()
	if bin == "" {
		return ArkcliHomeStatus{}, errors.New(i18n.T("provider.volcengine.arkcli_required"))
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	args := []string{}
	if profile != "" {
		args = append(args, "--profile", profile)
	}
	args = append(args, "auth", "whoami", "--format", "json")
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = arkcliEnv(home)
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	if err := cmd.Run(); err != nil {
		return ArkcliHomeStatus{}, err
	}
	var st ArkcliHomeStatus
	if err := json.Unmarshal(stdout.Bytes(), &st); err != nil {
		return ArkcliHomeStatus{}, err
	}
	return st, nil
}

func (p *VolcengineProvider) Name() string {
	return "volcengine"
}

func (p *VolcengineProvider) IsAvailable() bool {
	return p.arkcli != "" || p.apiKey != ""
}

func (p *VolcengineProvider) GetUsage() (*Usage, error) {
	var arkErr error
	if p.arkcli != "" {
		profile := p.profile
		if profile == "" && p.apiKey != "" {
			// Ride the arkcli login only when the account's key provably
			// belongs to it; otherwise the probe below reports
			// identity-correct data instead of another account's quota.
			profile = matchProfileForKey(p.apiKey, p.arkcliHome)
		}
		if profile != "" || p.apiKey == "" {
			usage, err := cachedQuery("volcengine:"+p.arkcli+":"+p.plan+":"+profile+":"+p.arkcliHome+":"+p.probeBase, 60*time.Second, func() (*Usage, error) {
				return p.usageViaArkcli(profile)
			})
			if err == nil {
				return usage, nil
			}
			arkErr = err
			// Fall through to the probe when a key is available; otherwise
			// surface the arkcli error (e.g. not logged in).
			if p.apiKey == "" {
				return nil, fmt.Errorf("%s", i18n.T("provider.volcengine.arkcli_error", err))
			}
		}
	}
	usage, err := p.usageViaProbe()
	if err == nil && arkErr != nil {
		// Make the silent fallback diagnosable instead of hiding it. An
		// expired volc-sso session gets a dedicated note: the raw arkcli
		// error is a pretty-printed JSON blob whose actionable tail (the
		// refresh-token rejection) is lost to truncation.
		if arkcliSsoExpiredErr(arkErr) {
			if p.arkcliHome != "" {
				usage.Note = i18n.T("provider.volcengine.note_sso_expired_home", p.arkcliHome)
			} else {
				usage.Note = i18n.T("provider.volcengine.note_sso_expired")
			}
		} else {
			usage.Note = fmt.Sprintf(i18n.T("provider.volcengine.note_arkcli_failed"), truncateMsg(arkErr.Error(), 100), usage.Note)
		}
	}
	return usage, err
}

type arkcliUsageError struct {
	msg        string
	ssoExpired bool
}

func (e *arkcliUsageError) Error() string { return e.msg }

func isArkcliSsoExpiredMessage(s string) bool {
	msg := strings.ToLower(s)
	return strings.Contains(msg, "sts 续期失败") ||
		strings.Contains(msg, "refresh_token is invalid") ||
		strings.Contains(msg, "requires volcengine ark sso sts")
}

// arkcliSsoExpiredErr reports whether an arkcli failure is the server
// rejecting the HOME's stored SSO refresh token ("STS 续期失败", "requires
// Volcengine Ark SSO STS"). Matching arkcli's own wording is stable: the
// CLI embeds its re-login hint verbatim in these errors.
func arkcliSsoExpiredErr(err error) bool {
	if err == nil {
		return false
	}
	var ae *arkcliUsageError
	if errors.As(err, &ae) && ae.ssoExpired {
		return true
	}
	return isArkcliSsoExpiredMessage(err.Error())
}

// arkcliEnv appends the update-suppression and caller-attribution variables
// to the inherited environment. Replacing os.Environ() entirely would break
// the arkcli wrapper (its node shebang needs PATH) and the CLI itself.
// With a non-empty home, HOME/USERPROFILE are replaced (not appended: the
// first occurrence would win) so arkcli resolves its login state from that
// account's own HOME — the trick behind multi-account support.
func arkcliEnv(home string) []string {
	overrides := map[string]string{
		"ARKCLI_NO_UPDATE_NOTIFIER": "1",
		"ARKCLI_CALLER_TYPE":        "ai_agent",
		"ARKCLI_CALLER_NAME":        "token-usage",
	}
	if home != "" {
		overrides["HOME"] = home
		overrides["USERPROFILE"] = home
	}
	return envutil.SanitizedEnv(overrides)
}

type arkcliPeriod struct {
	Label   string  `json:"label"`
	Percent float64 `json:"percent"`
	ResetAt string  `json:"reset_at"`
}

type arkcliItem struct {
	Product    string         `json:"product"`
	Edition    string         `json:"edition"`
	Subscribed bool           `json:"subscribed"`
	Periods    []arkcliPeriod `json:"periods"`
	Error      string         `json:"error"`
}

type arkcliOutput struct {
	Items []arkcliItem `json:"items"`
}

// pickArkcliItem selects the first subscribed item for a product, preferring
// personal edition over team seats.
func pickArkcliItem(out arkcliOutput, product string) *arkcliItem {
	var best *arkcliItem
	for i := range out.Items {
		item := &out.Items[i]
		if !item.Subscribed {
			continue
		}
		if item.Product != product && item.Product != product+"-team" {
			continue
		}
		if best != nil && best.Product == product && item.Product != product {
			continue // keep personal over team
		}
		best = item
	}
	return best
}

// arkcliArgs builds the argument list for a `usage plan` invocation. The
// profile is a root-level persistent flag, so it goes before the subcommand.
//
// Do not pass --product: arkcli answers subscribed=true with all-zero
// periods for a product the account does not own, and it hides team seats.
// Without it arkcli probes the account's real subscriptions and the client
// side filters the requested plan in usageViaArkcli.
func (p *VolcengineProvider) arkcliArgs(profile string) []string {
	args := []string{}
	if profile != "" {
		args = append(args, "--profile", profile)
	}
	args = append(args, "usage", "plan", "--format", "json")
	return args
}

// usageViaArkcli shells out to the official CLI. Read-only query; the local
// side effects are arkcli's own caches under ~/.arkcli.
func (p *VolcengineProvider) usageViaArkcli(profile string) (*Usage, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, p.arkcli, p.arkcliArgs(profile)...)
	cmd.Env = arkcliEnv(p.arkcliHome)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			// Some arkcli versions print their error JSON to stdout.
			msg = strings.TrimSpace(stdout.String())
		}
		if msg == "" {
			msg = err.Error()
		}
		// Preserve SSO-expiry classification before capping display output so
		// large CLI error blobs cannot flood errors or leak excess detail.
		return nil, &arkcliUsageError{
			msg:        i18n.T("provider.volcengine.usage_plan_failed", truncateMsg(msg, 240)),
			ssoExpired: isArkcliSsoExpiredMessage(msg),
		}
	}

	var out arkcliOutput
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
		return nil, fmt.Errorf("%s", i18n.T("provider.volcengine.unexpected_output", err))
	}

	usage := &Usage{
		Provider: "volcengine",
		PlanType: p.plan + "-plan",
		Rolling:  QuotaWindow{Status: StatusUnknown},
		Weekly:   QuotaWindow{Status: StatusUnknown},
		Monthly:  QuotaWindow{Status: StatusUnknown},
	}

	// Filter to items matching the configured plan, preferring personal
	// edition over team seats.
	wantPersonal := "agent-plan"
	if p.plan == PlanCoding {
		wantPersonal = "coding-plan"
	}
	best := pickArkcliItem(out, wantPersonal)
	if best == nil {
		return nil, fmt.Errorf("%s", i18n.T("provider.volcengine.no_subscription", wantPersonal))
	}

	usage.PlanType = wantPersonal
	if best.Edition != "" {
		usage.PlanType = wantPersonal + " (" + best.Edition + ")"
	}

	// Label mapping: coding plan uses "session", agent plan uses "5h".
	for _, period := range best.Periods {
		window := QuotaWindow{Status: "ok", Percent: clampPercent(period.Percent)}
		markFullExhausted(&window)
		if t, err := time.Parse(time.RFC3339, period.ResetAt); err == nil {
			window.ResetAt = t
		}
		switch period.Label {
		case "session", "5h":
			usage.Rolling = window
		case "weekly":
			usage.Weekly = window
		case "monthly":
			usage.Monthly = window
		}
	}
	usage.Account = p.whoami(profile)
	return usage, nil
}

type arkcliWhoami struct {
	AccountID string `json:"account_id"`
	Name      string `json:"name"`
}

// whoami resolves the human-readable identity of the login behind the
// profile ("name" from `arkcli auth whoami`, falling back to the account
// id). Returns "" on any failure — identity is display sugar only.
func (p *VolcengineProvider) whoami(profile string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	args := []string{}
	if profile != "" {
		args = append(args, "--profile", profile)
	}
	args = append(args, "auth", "whoami", "--format", "json")
	cmd := exec.CommandContext(ctx, p.arkcli, args...)
	cmd.Env = arkcliEnv(p.arkcliHome)
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	if err := cmd.Run(); err != nil {
		return ""
	}
	var out arkcliWhoami
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
		return ""
	}
	if out.Name != "" {
		return out.Name
	}
	return out.AccountID
}

// keyTail renders the distinguishable tail of an API key ("…fa7d").
func keyTail(apiKey string) string {
	runes := []rune(apiKey)
	if len(runes) < 4 {
		return ""
	}
	return "…" + string(runes[len(runes)-4:])
}

// collapseMsg folds all whitespace runs into single spaces — arkcli prints
// pretty-printed JSON errors whose newlines would otherwise break terminal
// rendering and eat display budgets.
func collapseMsg(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// truncateMsg collapses whitespace first and clips to n bytes.
func truncateMsg(s string, n int) string {
	s = collapseMsg(s)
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

// usageViaProbe validates the key with a 1-token completion and reads the
// rate-limit headers when Ark returns them. Without headers the windows are
// reported unknown; the note tells the user how to get full quota.
func (p *VolcengineProvider) usageViaProbe() (*Usage, error) {
	if p.apiKey == "" {
		return nil, errors.New(i18n.T("provider.volcengine.no_key_no_arkcli"))
	}

	base := p.probeBase
	if base == "" {
		base = volcengineAPIBase
	}

	payload := `{"model":"ark-code-latest","messages":[{"role":"user","content":"hi"}],"max_tokens":1}`
	req, err := http.NewRequest("POST", base+"/api/coding/v3/chat/completions", strings.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+p.apiKey)
	req.Header.Set("Content-Type", "application/json")

	client := newHTTP(20 * time.Second)
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s", i18n.T("provider.volcengine.probe_failed", err))
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusTooManyRequests {
		return nil, fmt.Errorf("%s", i18n.T("provider.volcengine.key_rejected", resp.StatusCode))
	}

	usage := &Usage{
		Provider: "volcengine",
		PlanType: p.plan + "-plan",
		Rolling:  QuotaWindow{Status: StatusUnknown},
		Weekly:   QuotaWindow{Status: StatusUnknown},
		Monthly:  QuotaWindow{Status: StatusUnknown},
	}

	limit := intHeader(resp.Header, "X-Ratelimit-Limit-Requests")
	remaining := intHeader(resp.Header, "X-Ratelimit-Remaining-Requests")
	if limit > 0 && remaining >= 0 {
		usage.Rolling = QuotaWindow{
			Status:  "ok",
			Percent: 100 - float64(remaining)*100/float64(limit),
		}
		markFullExhausted(&usage.Rolling)
		// X-Ratelimit-Reset-Requests reports an interval, not a point in
		// time, so no ResetAt can be derived from the headers.
		usage.Note = i18n.T("provider.volcengine.note_rate_limit")
	} else {
		if p.arkcliHome != "" {
			usage.Note = i18n.T("provider.volcengine.note_key_valid_home", p.arkcliHome)
		} else {
			usage.Note = i18n.T("provider.volcengine.note_key_valid")
		}
	}
	usage.Account = keyTail(p.apiKey)
	return usage, nil
}

func intHeader(h http.Header, name string) int {
	v := h.Get(name)
	if v == "" {
		return -1
	}
	n := 0
	for _, r := range v {
		if r < '0' || r > '9' {
			return -1
		}
		n = n*10 + int(r-'0')
	}
	return n
}
