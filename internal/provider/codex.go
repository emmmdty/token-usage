package provider

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/emmmdty/token-usage/internal/codex"
	"github.com/emmmdty/token-usage/internal/i18n"
)

type CodexProvider struct {
	authPath string
	endpoint string
	// accessToken, when set, is used directly instead of reading the local
	// auth file (manual accounts).
	accessToken string
}

// codexClientUA mirrors the official Codex CLI user agent. The pin forces a
// conscious bump when the installed CLI moves ahead; the quota endpoint does
// not gate on User-Agent today, but matching official traffic is defensive.
const codexClientUA = "codex-cli/0.177.4"

func NewCodexProvider(authPath string) *CodexProvider {
	return &CodexProvider{
		authPath: authPath,
		endpoint: EndpointCodex,
	}
}

func NewCodexProviderWithEndpoint(authPath, endpoint string) *CodexProvider {
	p := NewCodexProvider(authPath)
	if endpoint != "" {
		p.endpoint = endpoint
	}
	return p
}

// NewCodexProviderWithToken builds a provider that uses a pasted OAuth
// access token instead of the local auth file.
func NewCodexProviderWithToken(accessToken, endpoint string) *CodexProvider {
	p := NewCodexProvider("")
	p.accessToken = accessToken
	if endpoint != "" {
		p.endpoint = endpoint
	}
	return p
}

func (p *CodexProvider) Name() string {
	return "codex"
}

func (p *CodexProvider) IsAvailable() bool {
	if p.accessToken != "" {
		return true
	}
	_, err := os.Stat(p.authPath)
	return err == nil
}

// codexAccountEmail reads the signed-in email from an ID token's JWT
// payload. It is kept for compatibility with existing callers/tests; new
// code uses codex.ParseAuth which extracts email and account_id together.
func codexAccountEmail(idToken string) string {
	parts := strings.Split(idToken, ".")
	if len(parts) < 2 {
		return ""
	}
	payload := strings.TrimRight(parts[1], "=")
	data, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return ""
	}
	var claims struct {
		Email string `json:"email"`
	}
	if err := json.Unmarshal(data, &claims); err != nil {
		return ""
	}
	return claims.Email
}

func (p *CodexProvider) loadDoc() (*codex.AuthDoc, error) {
	if p.accessToken != "" {
		return codex.ParseAccessToken(p.accessToken), nil
	}
	_, doc, err := codex.ReadAuthFile(p.authPath)
	if err != nil {
		if errors.Is(err, codex.ErrNotAuthFile) {
			return nil, errors.New(i18n.T("provider.codex.no_token"))
		}
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("%s", i18n.T("provider.codex.read_auth", err))
		}
		if errors.Is(err, os.ErrPermission) {
			return nil, fmt.Errorf("%s", i18n.T("provider.codex.read_auth", err))
		}
		if _, ok := err.(*os.PathError); ok {
			return nil, fmt.Errorf("%s", i18n.T("provider.codex.read_auth", err))
		}
		return nil, fmt.Errorf("%s", i18n.T("provider.codex.parse_auth", err))
	}
	if doc.AccessToken == "" {
		return nil, errors.New(i18n.T("provider.codex.no_token"))
	}
	return doc, nil
}

func (p *CodexProvider) GetUsage() (*Usage, error) {
	doc, err := p.loadDoc()
	if err != nil {
		return nil, err
	}
	return p.getUsageCached(doc)
}

func (p *CodexProvider) requestUsage(doc *codex.AuthDoc) (*Usage, int, time.Duration, bool, error) {
	// wham/usage endpoint (codex/usage is protected by Cloudflare).
	req, err := http.NewRequest("GET", p.endpoint+"/backend-api/wham/usage", nil)
	if err != nil {
		return nil, 0, 0, false, fmt.Errorf("%s", i18n.T("provider.codex.create_request", err))
	}
	req.Header.Set("Authorization", "Bearer "+doc.AccessToken)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", codexClientUA)

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, 0, false, fmt.Errorf("%s", i18n.T("provider.codex.make_request", err))
	}
	defer func() { _ = resp.Body.Close() }()

	const maxBody = 1 << 20
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return nil, resp.StatusCode, 0, false, fmt.Errorf("%s", i18n.T("provider.codex.read_response", err))
	}
	if len(respBody) > maxBody {
		return nil, resp.StatusCode, 0, false, errors.New(i18n.T("provider.codex.response_too_large"))
	}
	respStr := string(respBody)
	lowerBody := strings.ToLower(respStr)
	isHTML := strings.Contains(lowerBody, "<html") || strings.Contains(lowerBody, "<!doctype")
	retryAfter := parseRetryAfter(resp.Header.Get("Retry-After"))

	if isHTML {
		return nil, resp.StatusCode, retryAfter, true, errors.New(i18n.T("provider.codex.blocked"))
	}
	if resp.StatusCode == http.StatusUnauthorized {
		return nil, resp.StatusCode, retryAfter, false, errors.New(i18n.T("provider.codex.token_expired"))
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, resp.StatusCode, retryAfter, false, fmt.Errorf("%s", i18n.T("provider.codex.rate_limited"))
	}
	if resp.StatusCode == http.StatusForbidden {
		return nil, resp.StatusCode, retryAfter, false, errors.New(i18n.T("provider.codex.blocked"))
	}
	if resp.StatusCode != http.StatusOK {
		return nil, resp.StatusCode, retryAfter, false, fmt.Errorf("%s", i18n.T("provider.codex.http_error", resp.StatusCode))
	}

	var result struct {
		PlanType  string `json:"plan_type"`
		RateLimit struct {
			PrimaryWindow struct {
				UsedPercent    float64 `json:"used_percent"`
				ResetAfterSecs int     `json:"reset_after_seconds"`
				ResetAt        *int64  `json:"reset_at"`
			} `json:"primary_window"`
			SecondaryWindow struct {
				UsedPercent    float64 `json:"used_percent"`
				ResetAfterSecs int     `json:"reset_after_seconds"`
				ResetAt        *int64  `json:"reset_at"`
			} `json:"secondary_window"`
		} `json:"rate_limit"`
	}
	if err := json.Unmarshal(respBody, &result); err != nil {
		return nil, resp.StatusCode, 0, false, fmt.Errorf("%s", i18n.T("provider.codex.decode_response", err))
	}

	usage := &Usage{
		Provider: "codex",
		PlanType: result.PlanType,
		Account:  doc.Email,
	}
	if usage.Account == "" && doc.IDToken != "" {
		usage.Account = codexAccountEmail(doc.IDToken)
	}
	now := codexNow()
	usage.Rolling = codexQuotaWindow(result.RateLimit.PrimaryWindow.UsedPercent,
		result.RateLimit.PrimaryWindow.ResetAfterSecs, result.RateLimit.PrimaryWindow.ResetAt, now)
	usage.Weekly = codexQuotaWindow(result.RateLimit.SecondaryWindow.UsedPercent,
		result.RateLimit.SecondaryWindow.ResetAfterSecs, result.RateLimit.SecondaryWindow.ResetAt, now)
	usage.Monthly = QuotaWindow{Status: StatusNone}
	return usage, resp.StatusCode, retryAfter, false, nil
}

func normalizeCodexUsageExhaustion(usage *Usage) {
	if usage == nil {
		return
	}
	for _, window := range []*QuotaWindow{&usage.Rolling, &usage.Weekly, &usage.Monthly} {
		markFullExhausted(window)
	}
}

func codexQuotaWindow(usedPercent float64, resetAfterSecs int, resetAt *int64, now time.Time) QuotaWindow {
	window := QuotaWindow{
		Percent: clampPercent(usedPercent),
		Status:  "ok",
	}
	// The wham/usage endpoint reports used_percent as a float and never
	// sends an explicit exhausted status. Only a raw 100%+ value is
	// genuinely exhausted; 99.6% stays "ok" with 0.4% left so rounding can
	// never move a still-usable account into the exhausted section.
	if usedPercent >= 100 {
		window.Status = StatusExhausted
		window.Percent = 100
	}
	switch {
	case resetAt != nil && *resetAt > 0:
		window.ResetAt = time.Unix(*resetAt, 0)
	case resetAfterSecs > 0:
		window.ResetAt = now.Add(time.Duration(resetAfterSecs) * time.Second)
	}
	return window
}
