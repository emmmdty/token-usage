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

func (p *CodexProvider) GetResetCredits() (*CodexResetCredits, error) {
	doc, err := p.loadDoc()
	if err != nil {
		return nil, err
	}
	return p.getResetCreditsCached(doc)
}

func (p *CodexProvider) doCodexGet(doc *codex.AuthDoc, path string) ([]byte, int, time.Duration, bool, error) {
	req, err := http.NewRequest("GET", p.endpoint+path, nil)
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
	return respBody, resp.StatusCode, retryAfter, false, nil
}

func (p *CodexProvider) requestUsage(doc *codex.AuthDoc) (*Usage, int, time.Duration, bool, error) {
	// wham/usage endpoint (codex/usage is protected by Cloudflare).
	respBody, status, retryAfter, html, err := p.doCodexGet(doc, "/backend-api/wham/usage")
	if err != nil {
		return nil, status, retryAfter, html, err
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
		RateLimitResetCredits *struct {
			AvailableCount *int `json:"available_count"`
		} `json:"rate_limit_reset_credits"`
	}
	if err := json.Unmarshal(respBody, &result); err != nil {
		return nil, status, 0, false, fmt.Errorf("%s", i18n.T("provider.codex.decode_response", err))
	}

	usage := &Usage{
		Provider: "codex",
		PlanType: result.PlanType,
		Account:  doc.Email,
	}
	if usage.Account == "" && doc.IDToken != "" {
		usage.Account = codexAccountEmail(doc.IDToken)
	}
	if result.RateLimitResetCredits != nil && result.RateLimitResetCredits.AvailableCount != nil {
		count := *result.RateLimitResetCredits.AvailableCount
		if count < 0 {
			count = 0
		}
		usage.ResetCredits = &CodexResetCreditsSummary{AvailableCount: count}
	}
	now := codexNow()
	usage.Rolling = codexQuotaWindow(result.RateLimit.PrimaryWindow.UsedPercent,
		result.RateLimit.PrimaryWindow.ResetAfterSecs, result.RateLimit.PrimaryWindow.ResetAt, now)
	usage.Weekly = codexQuotaWindow(result.RateLimit.SecondaryWindow.UsedPercent,
		result.RateLimit.SecondaryWindow.ResetAfterSecs, result.RateLimit.SecondaryWindow.ResetAt, now)
	usage.Monthly = QuotaWindow{Status: StatusNone}
	return usage, status, retryAfter, false, nil
}

func (p *CodexProvider) requestResetCredits(doc *codex.AuthDoc) (*CodexResetCredits, int, time.Duration, bool, error) {
	respBody, status, retryAfter, html, err := p.doCodexGet(doc, "/backend-api/wham/rate-limit-reset-credits")
	if err != nil {
		return nil, status, retryAfter, html, err
	}
	var result struct {
		AvailableCount int `json:"available_count"`
		Credits        []struct {
			ID          string  `json:"id"`
			ResetType   string  `json:"reset_type"`
			Status      string  `json:"status"`
			GrantedAt   string  `json:"granted_at"`
			ExpiresAt   *string `json:"expires_at"`
			Title       string  `json:"title"`
			Description string  `json:"description"`
		} `json:"credits"`
	}
	if err := json.Unmarshal(respBody, &result); err != nil {
		return nil, status, 0, false, fmt.Errorf("%s", i18n.T("provider.codex.decode_response", err))
	}
	out := &CodexResetCredits{
		AvailableCount: result.AvailableCount,
	}
	if result.Credits != nil {
		out.Credits = make([]CodexResetCredit, 0, len(result.Credits))
	}
	for _, raw := range result.Credits {
		credit := CodexResetCredit{
			Status:      raw.Status,
			ResetType:   raw.ResetType,
			Title:       raw.Title,
			Description: raw.Description,
		}
		if t, ok := parseCodexResetTimestamp(raw.GrantedAt); ok {
			credit.GrantedAt = &t
		}
		if raw.ExpiresAt != nil {
			if t, ok := parseCodexResetTimestamp(*raw.ExpiresAt); ok {
				credit.ExpiresAt = &t
			}
		}
		out.Credits = append(out.Credits, credit)
	}
	normalizeCodexResetCredits(out, codexNow())
	return out, status, retryAfter, false, nil
}

func parseCodexResetTimestamp(value string) (time.Time, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return time.Time{}, false
	}
	return t, true
}

// normalizeCodexResetCredits keeps only currently usable credits, drops
// locally expired cards, and recomputes the count and nearest expiry. The
// backend count is preserved only when no per-credit list was returned.
func normalizeCodexResetCredits(in *CodexResetCredits, now time.Time) *CodexResetCredits {
	if in == nil {
		return nil
	}
	out := &CodexResetCredits{
		AvailableCount: in.AvailableCount,
		Credits:        make([]CodexResetCredit, 0, len(in.Credits)),
	}
	if in.Credits == nil {
		return out
	}
	var nearest *time.Time
	for _, credit := range in.Credits {
		if credit.Status != "" && credit.Status != "available" {
			continue
		}
		if credit.ExpiresAt != nil && !now.Before(*credit.ExpiresAt) {
			continue
		}
		out.Credits = append(out.Credits, credit)
		if credit.ExpiresAt != nil && (nearest == nil || credit.ExpiresAt.Before(*nearest)) {
			exp := *credit.ExpiresAt
			nearest = &exp
		}
	}
	out.AvailableCount = len(out.Credits)
	out.NearestExpiry = nearest
	return out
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
