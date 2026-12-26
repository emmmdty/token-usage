package provider

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"errors"
	"github.com/emmmdty/token-usage/internal/i18n"
)

// KeyQuery fetches usage with an API key and an optional base URL. Every
// key-based provider (presets and custom entries) resolves to one of these.
type KeyQuery func(apiKey, baseURL string) (*Usage, error)

// BuiltinKeyQueries lists the registry keys available for custom providers
// (display order matters for the interactive menu).
var BuiltinKeyQueries = []string{"zai-glm", "kimi", "minimax", "minimax-balance", "deepseek", "moonshot", "siliconflow", "openrouter", "openai-compatible"}

// LookupKeyQuery resolves a query type from the registry.
func LookupKeyQuery(queryType string) (KeyQuery, bool) {
	q, ok := keyQueries[queryType]
	return q, ok
}

var keyQueries = map[string]KeyQuery{
	"opencode": opencodeKeyQuery,
	// Pasted OAuth access tokens are how extra Claude/Codex accounts are
	// added without touching the CLI login files. They use the same
	// providers as the local-source accounts.
	"claude": func(token, baseURL string) (*Usage, error) {
		return NewClaudeProviderWithToken(token, baseURL).GetUsage()
	},
	"codex": func(token, baseURL string) (*Usage, error) {
		return NewCodexProviderWithToken(token, baseURL).GetUsage()
	},
	"zai-glm":           zaiGLMQuery,
	"kimi":              kimiQuery,
	"minimax":           minimaxQuery,
	"minimax-balance":   minimaxBalanceQuery,
	"deepseek":          deepseekQuery,
	"moonshot":          moonshotQuery,
	"siliconflow":       siliconflowQuery,
	"openrouter":        openRouterQuery,
	"openai-compatible": openAICompatibleQuery,
}

func newHTTP(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		// Never follow redirects automatically: 3xx redirects can leak
		// Authorization or custom auth headers across hosts or onto HTTP.
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func scrubSecret(text, secret string) string {
	s := strings.TrimSpace(secret)
	if strings.HasPrefix(strings.ToLower(s), "bearer ") {
		s = strings.TrimSpace(s[len("bearer "):])
	}
	if len(s) < 4 {
		return text
	}
	return strings.ReplaceAll(text, s, "[REDACTED]")
}

const maxProviderResponseBytes = 1 << 20

func readProviderBody(r io.Reader) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(r, maxProviderResponseBytes+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxProviderResponseBytes {
		return nil, errors.New(i18n.T("provider.response_too_large"))
	}
	return body, nil
}

func getJSON(url, authHeader string, out interface{}) (int, error) {
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return 0, err
	}
	if authHeader != "" {
		req.Header.Set("Authorization", authHeader)
	}
	resp, err := newHTTP(15 * time.Second).Do(req)
	if err != nil {
		return 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := readProviderBody(resp.Body)
	if err != nil {
		return resp.StatusCode, err
	}
	if resp.StatusCode != http.StatusOK {
		safeBody := scrubSecret(strings.TrimSpace(string(body)), authHeader)
		return resp.StatusCode, fmt.Errorf("%s", i18n.T("provider.vendors.http_error", resp.StatusCode, truncateMsg(safeBody, 160)))
	}
	if err := json.Unmarshal(body, out); err != nil {
		return resp.StatusCode, fmt.Errorf("%s", i18n.T("provider.vendors.unexpected_format", err))
	}
	return resp.StatusCode, nil
}

// opencodeKeyQuery adapts the existing OpenCode Go client to the registry.
func opencodeKeyQuery(apiKey, baseURL string) (*Usage, error) {
	return NewOpenCodeProviderWithEndpoint(apiKey, baseURL).GetUsage()
}

// --- Z.ai / Zhipu GLM Coding Plan -------------------------------------------
// GET /api/monitor/usage/quota/limit
// Auth: "Bearer <key>" on api.z.ai; open.bigmodel.cn also accepts the bare
// token. We try Bearer first and retry bare on 401.
// Response: {"code":200,"success":true,"data":{"limits":[{"type":"TOKENS_LIMIT"|
// "CREDIT_LIMIT"|"TIME_LIMIT","percentage":42,...}]}}
func zaiGLMQuery(apiKey, baseURL string) (*Usage, error) {
	base := strings.TrimSuffix(baseURL, "/")
	if base == "" {
		base = EndpointZaiGlobal
	}
	endpoint := base + "/api/monitor/usage/quota/limit"

	type zaiLimit struct {
		Type       string          `json:"type"`
		Percentage json.RawMessage `json:"percentage"`
	}
	type zaiResp struct {
		Code    int  `json:"code"`
		Success bool `json:"success"`
		Data    struct {
			Limits []zaiLimit `json:"limits"`
		} `json:"data"`
	}

	var out zaiResp
	status, err := getJSON(endpoint, "Bearer "+apiKey, &out)
	if err != nil && status == http.StatusUnauthorized {
		// Retry with the bare token (open.bigmodel.cn style). The retry's
		// status is unused, so only the error matters here.
		_, err = getJSON(endpoint, apiKey, &out)
	}
	if err != nil {
		return nil, err
	}
	if out.Code != 200 || !out.Success {
		return nil, fmt.Errorf("%s", i18n.T("provider.vendors.zai_glm.rejected", out.Code))
	}

	usage := &Usage{
		Provider: "zai-glm",
		PlanType: "coding-plan",
		Rolling:  QuotaWindow{Status: StatusUnknown},
		Weekly:   QuotaWindow{Status: StatusUnknown},
		Monthly:  QuotaWindow{Status: StatusUnknown},
	}
	for _, limit := range out.Data.Limits {
		pct, ok := rawToPercent(limit.Percentage)
		if !ok {
			// A malformed percentage must never render as a healthy 0%;
			// leave the window unknown (or fail when nothing is usable).
			continue
		}
		window := QuotaWindow{Status: "ok", Percent: pct}
		markFullExhausted(&window)
		switch limit.Type {
		case "TOKENS_LIMIT":
			usage.Rolling = window
		case "CREDIT_LIMIT":
			usage.Monthly = window
		case "TIME_LIMIT":
			// Time windows carry no usage percentage; skip.
		}
	}
	if usage.Rolling.Status == StatusUnknown && usage.Monthly.Status == StatusUnknown {
		return nil, errors.New(i18n.T("provider.vendors.zai_glm.no_limits"))
	}
	return usage, nil
}

// clampPercent confines an unvalidated provider percentage to 0..100.
func clampPercent(p float64) float64 {
	if math.IsNaN(p) || p < 0 {
		return 0
	}
	if p > 100 {
		return 100
	}
	return p
}

func rawToPercent(raw json.RawMessage) (float64, bool) {
	s := strings.TrimSpace(strings.Trim(string(raw), `"`))
	s = strings.TrimSuffix(s, "%")
	if s == "" || s == "null" {
		return 0, false
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false
		}
		return f, true
	}
	return 0, false
}

// rawFloat accepts both JSON numbers and numeric strings (some balance APIs
// return "12.34" instead of 12.34).
func rawFloat(raw json.RawMessage) (float64, bool) {
	s := strings.TrimSpace(strings.Trim(string(raw), `"`))
	if s == "" || s == "null" {
		return 0, false
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	return f, true
}

// --- Kimi (Moonshot) Coding Plan ---------------------------------------------
// GET https://api.kimi.com/coding/v1/usages
// Bearer. Response: {"usage":{"limit":"100","remaining":"74","used":"26",...},
// "limits":[{"window":{"duration":300,"timeUnit":"TIME_UNIT_MINUTE"},"detail":{...}}]}
// Numbers arrive as JSON strings, so the parser must stay flexible.
func kimiQuery(apiKey, baseURL string) (*Usage, error) {
	base := strings.TrimSuffix(baseURL, "/")
	if base == "" {
		base = EndpointKimi
	}

	type kimiWindow struct {
		Window struct {
			Duration *int   `json:"duration"`
			TimeUnit string `json:"timeUnit"`
		} `json:"window"`
		Detail kimiDetail `json:"detail"`
	}
	type kimiResp struct {
		Usage  kimiDetail   `json:"usage"`
		Limits []kimiWindow `json:"limits"`
		// Kimi Code CLI 2.x managed endpoint shape.
		Usages struct {
			Limit5h         *kimiCodeQuota `json:"limit_5h"`
			Limit7d         *kimiCodeQuota `json:"limit_7d"`
			LimitMonthTotal *kimiCodeQuota `json:"limit_month_total"`
		} `json:"usages"`
	}

	var out kimiResp
	if _, err := getJSON(base+"/coding/v1/usages", "Bearer "+apiKey, &out); err != nil {
		return nil, err
	}

	usage := &Usage{
		Provider: "kimi",
		PlanType: "coding-plan",
		Rolling:  QuotaWindow{Status: StatusUnknown},
		Weekly:   QuotaWindow{Status: StatusUnknown},
		Monthly:  QuotaWindow{Status: StatusUnknown},
	}

	// Weekly window comes from the top-level usage block.
	if w := kimiWindowFromDetail(out.Usage); w != nil {
		usage.Weekly = *w
	}
	// Short rate-limit windows: 300 minutes == 5h rolling window. The live
	// API uses "TIME_UNIT_MINUTE", older fixtures use "MINUTE".
	for _, l := range out.Limits {
		unit := strings.ToUpper(l.Window.TimeUnit)
		if l.Window.Duration != nil && *l.Window.Duration == 300 && strings.HasSuffix(unit, "MINUTE") {
			if w := kimiWindowFromDetail(l.Detail); w != nil {
				usage.Rolling = *w
			}
		}
	}
	// Kimi Code CLI 2.x returns `usages.limit_5h/limit_7d/limit_month_total`
	// with a 0..1 used_ratio instead of the older limits array.
	if usage.Rolling.Status == StatusUnknown {
		usage.Rolling = kimiCodeWindow(out.Usages.Limit5h)
	}
	if usage.Weekly.Status == StatusUnknown {
		usage.Weekly = kimiCodeWindow(out.Usages.Limit7d)
	}
	if usage.Monthly.Status == StatusUnknown {
		usage.Monthly = kimiCodeWindow(out.Usages.LimitMonthTotal)
	}
	if usage.Rolling.Status == StatusUnknown && usage.Weekly.Status == StatusUnknown && usage.Monthly.Status == StatusUnknown {
		return nil, errors.New(i18n.T("provider.vendors.kimi.no_windows"))
	}
	return usage, nil
}

// kimiDetail is shared by the top-level usage block and limits[].detail.
// Limit/Remaining/Used are raw so both numbers and numeric strings parse.
type kimiDetail struct {
	Limit     json.RawMessage `json:"limit"`
	Remaining json.RawMessage `json:"remaining"`
	Used      json.RawMessage `json:"used"`
	ResetTime string          `json:"resetTime"`
}

type kimiCodeQuota struct {
	UsedRatio json.RawMessage `json:"used_ratio"`
	ResetTime string          `json:"reset_time"`
}

func kimiCodeWindow(q *kimiCodeQuota) QuotaWindow {
	if q == nil {
		return QuotaWindow{Status: StatusUnknown}
	}
	ratio, ok := rawFloat(q.UsedRatio)
	if !ok {
		return QuotaWindow{Status: StatusUnknown}
	}
	w := QuotaWindow{Status: "ok", Percent: clampPercent(ratio * 100)}
	markFullExhausted(&w)
	if t, err := time.Parse(time.RFC3339Nano, q.ResetTime); err == nil {
		w.ResetAt = t
	}
	return w
}

func kimiWindowFromDetail(d kimiDetail) *QuotaWindow {
	limit, hasLimit := rawFloat(d.Limit)
	remaining, hasRemaining := rawFloat(d.Remaining)
	used, hasUsed := rawFloat(d.Used)
	if !hasLimit || limit <= 0 {
		return nil
	}
	switch {
	case hasUsed:
	case hasRemaining:
		used = limit - remaining
	default:
		return nil
	}
	w := &QuotaWindow{
		Status:  "ok",
		Percent: clampPercent(used / limit * 100),
	}
	markFullExhausted(w)
	if t, err := time.Parse(time.RFC3339Nano, d.ResetTime); err == nil {
		w.ResetAt = t
	}
	return w
}

// miniMaxRemain is one model bucket from either the current Token Plan
// endpoint or the legacy Coding Plan endpoint. Both shapes are represented;
// the percentage fields are authoritative when present.
type miniMaxRemain struct {
	ModelName string `json:"model_name"`

	// Current Token Plan shape. Percentages are 0..100 and already
	// inverted by the server: "remaining" is what is left.
	CurrentIntervalRemainingPercent json.RawMessage `json:"current_interval_remaining_percent"`
	CurrentIntervalUsedPercent      json.RawMessage `json:"current_interval_used_percent"`
	CurrentIntervalStatus           *int            `json:"current_interval_status"`
	CurrentIntervalTotalCount       *float64        `json:"current_interval_total_count"`
	CurrentIntervalUsageCount       *float64        `json:"current_interval_usage_count"`
	StartTime                       *int64          `json:"start_time"`
	EndTime                         *int64          `json:"end_time"`
	RemainsTime                     *int64          `json:"remains_time"`

	CurrentWeeklyRemainingPercent json.RawMessage `json:"current_weekly_remaining_percent"`
	CurrentWeeklyUsedPercent      json.RawMessage `json:"current_weekly_used_percent"`
	CurrentWeeklyStatus           *int            `json:"current_weekly_status"`
	CurrentWeeklyTotalCount       *float64        `json:"current_weekly_total_count"`
	CurrentWeeklyUsageCount       *float64        `json:"current_weekly_usage_count"`
	WeeklyStartTime               *int64          `json:"weekly_start_time"`
	WeeklyEndTime                 *int64          `json:"weekly_end_time"`
	WeeklyRemainsTime             *int64          `json:"weekly_remains_time"`

	// Legacy Coding Plan shape.
	Total            *float64 `json:"total"`
	Remaining        *float64 `json:"remaining"`
	RemainingPercent *float64 `json:"remaining_percent"`
	Status           *int     `json:"status"`
}

type miniMaxResp struct {
	BaseResp struct {
		StatusCode *int   `json:"status_code"`
		StatusMsg  string `json:"status_msg"`
	} `json:"base_resp"`
	ModelRemains          []miniMaxRemain `json:"model_remains"`
	CurrentSubscribeTitle string          `json:"current_subscribe_title"`
	PlanName              string          `json:"plan_name"`
}

// --- MiniMax M Plan / Token Plan ---------------------------------------------
// GET https://api.minimax.io/v1/token_plan/remains
// (CN host: api.minimaxi.com — override via base URL)
// Bearer. The current response carries server-computed remaining percentages:
//
//	{"base_resp":{"status_code":0,"status_msg":"success"},
//	 "model_remains":[{"model_name":"general",
//	   "current_interval_remaining_percent":81,
//	   "current_weekly_remaining_percent":64,
//	   "start_time":...,"end_time":...,"weekly_end_time":...}]}
//
// Legacy Token Plan subscribers may still be served by the older
// /v1/api/openplatform/coding_plan/remains endpoint, which reports
// total/remaining/remaining_percent instead. Both shapes are accepted.
func minimaxQuery(apiKey, baseURL string) (*Usage, error) {
	base := strings.TrimSuffix(baseURL, "/")
	if base == "" {
		base = EndpointMiniMaxGlobal
	}

	var out miniMaxResp
	status, err := getJSON(base+"/v1/token_plan/remains", "Bearer "+apiKey, &out)
	if err != nil && (status == http.StatusNotFound || status == http.StatusMethodNotAllowed) {
		// Older Token Plan / Coding Plan accounts are only served by the
		// legacy endpoint.
		out = miniMaxResp{}
		_, err = getJSON(base+"/v1/api/openplatform/coding_plan/remains", "Bearer "+apiKey, &out)
	}
	if err != nil {
		return nil, err
	}
	if out.BaseResp.StatusCode != nil && *out.BaseResp.StatusCode != 0 {
		msg := out.BaseResp.StatusMsg
		if msg == "" {
			msg = fmt.Sprintf("status_code %d", *out.BaseResp.StatusCode)
		}
		return nil, fmt.Errorf("%s", i18n.T("provider.vendors.minimax.rejected", msg))
	}
	if len(out.ModelRemains) == 0 {
		return nil, errors.New(i18n.T("provider.vendors.minimax.no_entries"))
	}

	usage := &Usage{
		Provider: "minimax",
		PlanType: "Token Plan",
		Rolling:  QuotaWindow{Status: StatusUnknown},
		Weekly:   QuotaWindow{Status: StatusUnknown},
		Monthly:  QuotaWindow{Status: StatusNone},
	}
	title := out.CurrentSubscribeTitle
	if title == "" {
		title = out.PlanName
	}
	if title != "" {
		usage.PlanType = "Token Plan (" + title + ")"
	}

	// "general" is the text/coding quota. Video/image buckets are separate
	// pools and must not drive the headline windows.
	selected := -1
	for i := range out.ModelRemains {
		if strings.EqualFold(out.ModelRemains[i].ModelName, "general") {
			selected = i
			break
		}
	}
	if selected < 0 {
		for i := range out.ModelRemains {
			if !strings.Contains(strings.ToLower(out.ModelRemains[i].ModelName), "video") {
				selected = i
				break
			}
		}
	}
	if selected < 0 {
		selected = 0
	}

	usage.Rolling, usage.Weekly = minimaxWindows(&out.ModelRemains[selected])
	if usage.Rolling.Status == StatusUnknown && usage.Weekly.Status == StatusUnknown {
		// A response may omit "general" while carrying another usable
		// bucket; fall back to the first one with real percentages.
		for i := range out.ModelRemains {
			if i == selected {
				continue
			}
			r, w := minimaxWindows(&out.ModelRemains[i])
			if r.Status != StatusUnknown || w.Status != StatusUnknown {
				usage.Rolling, usage.Weekly = r, w
				break
			}
		}
	}
	if usage.Rolling.Status == StatusUnknown && usage.Weekly.Status == StatusUnknown {
		return nil, errors.New(i18n.T("provider.vendors.minimax.no_windows"))
	}

	usage.RawData = out.ModelRemains
	return usage, nil
}

func minimaxWindows(m *miniMaxRemain) (rolling, weekly QuotaWindow) {
	rolling = minimaxWindow(
		m.CurrentIntervalRemainingPercent,
		m.CurrentIntervalUsedPercent,
		m.CurrentIntervalTotalCount,
		m.CurrentIntervalUsageCount,
		m.CurrentIntervalStatus,
		minimaxReset(m.EndTime, m.RemainsTime),
	)
	weekly = minimaxWindow(
		m.CurrentWeeklyRemainingPercent,
		m.CurrentWeeklyUsedPercent,
		m.CurrentWeeklyTotalCount,
		m.CurrentWeeklyUsageCount,
		m.CurrentWeeklyStatus,
		minimaxReset(m.WeeklyEndTime, m.WeeklyRemainsTime),
	)

	// Legacy shape: one remaining_percent / total / remaining set applies
	// to the rolling window.
	if rolling.Status == StatusUnknown {
		if m.RemainingPercent != nil {
			rolling = minimaxWindowFromRemaining(*m.RemainingPercent, m.Status, minimaxReset(m.EndTime, m.RemainsTime))
		} else if m.Total != nil && *m.Total > 0 && m.Remaining != nil {
			used := (*m.Total - *m.Remaining) / *m.Total * 100
			rolling = minimaxWindowFromUsed(used, m.Status, minimaxReset(m.EndTime, m.RemainsTime))
		}
	}
	return rolling, weekly
}

func minimaxWindow(remainingRaw, usedRaw json.RawMessage, total, usage *float64, status *int, reset time.Time) QuotaWindow {
	remaining, hasRemaining := rawToPercent(remainingRaw)
	if hasRemaining {
		return minimaxWindowFromRemaining(remaining, status, reset)
	}
	if used, ok := rawToPercent(usedRaw); ok {
		return minimaxWindowFromUsed(used, status, reset)
	}
	return minimaxWindowFromCounts(total, usage, status, reset)
}

func minimaxWindowFromRemaining(remaining float64, status *int, reset time.Time) QuotaWindow {
	w := minimaxStatusWindow(status, remaining, reset)
	if w.Status == StatusExhausted {
		w.Percent = 100
		return w
	}
	w.Percent = clampPercent(100 - remaining)
	markFullExhausted(&w)
	return w
}

func minimaxWindowFromUsed(used float64, status *int, reset time.Time) QuotaWindow {
	w := minimaxStatusWindow(status, 100-used, reset)
	if w.Status == StatusExhausted {
		w.Percent = 100
		return w
	}
	w.Percent = clampPercent(used)
	markFullExhausted(&w)
	return w
}

// minimaxStatusWindow decides the status before a percentage is known.
// Status 3 means the bucket has no applicable quota (a model outside the
// plan, or no 5-hour window on the Scale tier), so it must render as "none"
// rather than a healthy 0% used.
func minimaxStatusWindow(status *int, remaining float64, reset time.Time) QuotaWindow {
	w := QuotaWindow{Status: "ok", ResetAt: reset}
	if status == nil {
		return w
	}
	switch *status {
	case 0:
		w.Status = StatusExhausted
	case 3:
		if remaining >= 99.5 {
			w.Status = StatusNone
		}
	}
	return w
}

func minimaxWindowFromCounts(total, usage *float64, status *int, reset time.Time) QuotaWindow {
	if total == nil || *total <= 0 || usage == nil {
		if status != nil && *status == 3 {
			return QuotaWindow{Status: StatusNone, ResetAt: reset}
		}
		return QuotaWindow{Status: StatusUnknown, ResetAt: reset}
	}
	// The count fields have changed meaning across MiniMax endpoints
	// (usage vs. remaining). They are only a last resort when no
	// percentage is present; current responses always carry percentages.
	return minimaxWindowFromUsed(*usage / *total * 100, status, reset)
}

// minimaxReset prefers the absolute window end (epoch seconds or
// milliseconds, depending on the account/endpoint), falling back to the
// relative remains_time in milliseconds.
func minimaxReset(end, remains *int64) time.Time {
	if end != nil && *end > 0 {
		switch {
		case *end > 1_000_000_000_000:
			return time.UnixMilli(*end)
		case *end > 1_000_000_000:
			return time.Unix(*end, 0)
		}
	}
	if remains != nil && *remains > 0 {
		return time.Now().Add(time.Duration(*remains) * time.Millisecond)
	}
	return time.Time{}
}

// formatBalanceAmount normalizes numeric balance strings from pay-as-you-go
// APIs to two decimal places while preserving non-numeric strings unchanged.
func formatBalanceAmount(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return s
	}
	formatted := fmt.Sprintf("%.2f", v)
	if formatted == "-0.00" {
		return "0.00"
	}
	return formatted
}

// --- DeepSeek (pay-as-you-go balance) ------------------------------------------
// GET https://api.deepseek.com/user/balance
// Bearer. Response: {"is_available":true,"balance_infos":[{"currency":"CNY",
// "total_balance":"12.34",...}]}
func deepseekQuery(apiKey, baseURL string) (*Usage, error) {
	base := strings.TrimSuffix(baseURL, "/")
	if base == "" {
		base = EndpointDeepSeek
	}

	type dsResp struct {
		IsAvailable  bool `json:"is_available"`
		BalanceInfos []struct {
			Currency       string `json:"currency"`
			TotalBalance   string `json:"total_balance"`
			GrantedBalance string `json:"granted_balance"`
		} `json:"balance_infos"`
	}

	var out dsResp
	if _, err := getJSON(base+"/user/balance", "Bearer "+apiKey, &out); err != nil {
		return nil, err
	}
	if len(out.BalanceInfos) == 0 {
		return nil, errors.New(i18n.T("provider.vendors.deepseek.no_balance"))
	}
	b := out.BalanceInfos[0]
	totalBalance := formatBalanceAmount(b.TotalBalance)
	if !out.IsAvailable {
		return nil, fmt.Errorf("%s", i18n.T("provider.vendors.deepseek.not_available", totalBalance, b.Currency))
	}

	return &Usage{
		Provider: "deepseek",
		PlanType: "pay-as-you-go",
		Rolling:  QuotaWindow{Status: StatusUnknown},
		Weekly:   QuotaWindow{Status: StatusUnknown},
		Monthly:  QuotaWindow{Status: StatusUnknown},
		Note:     fmt.Sprintf(i18n.T("provider.vendors.deepseek.note"), totalBalance, b.Currency),
	}, nil
}

// --- MiniMax API balance (pay-as-you-go) --------------------------------------
// GET https://www.minimaxi.com/account/query_balance
// Bearer. Response:
// {"available_amount":"-0.16","cash_balance":"0.00","owed_amount":"0.16",
//
//	"base_resp":{"status_code":0,"status_msg":"success"}}
func minimaxBalanceQuery(apiKey, baseURL string) (*Usage, error) {
	base := strings.TrimSuffix(baseURL, "/")
	if base == "" {
		base = EndpointMiniMaxBalance
	}

	var out struct {
		Available json.RawMessage `json:"available_amount"`
		Owed      json.RawMessage `json:"owed_amount"`
		BaseResp  struct {
			StatusCode int    `json:"status_code"`
			StatusMsg  string `json:"status_msg"`
		} `json:"base_resp"`
	}
	if _, err := getJSON(base+"/account/query_balance", "Bearer "+apiKey, &out); err != nil {
		return nil, err
	}
	if out.BaseResp.StatusCode != 0 {
		msg := out.BaseResp.StatusMsg
		if msg == "" {
			msg = fmt.Sprintf("status_code %d", out.BaseResp.StatusCode)
		}
		return nil, fmt.Errorf("%s", i18n.T("provider.vendors.minimax.rejected", msg))
	}
	available, ok := rawFloat(out.Available)
	if !ok {
		return nil, errors.New(i18n.T("provider.vendors.minimax_balance.no_balance"))
	}
	owed, _ := rawFloat(out.Owed)

	note := fmt.Sprintf(i18n.T("provider.vendors.minimax_balance.note"), available)
	if owed > 0 {
		note = fmt.Sprintf(i18n.T("provider.vendors.minimax_balance.note_owed"), available, owed)
	}
	return &Usage{
		Provider: "minimax-api",
		PlanType: "pay-as-you-go",
		Rolling:  QuotaWindow{Status: StatusUnknown},
		Weekly:   QuotaWindow{Status: StatusUnknown},
		Monthly:  QuotaWindow{Status: StatusUnknown},
		Note:     note,
	}, nil
}

// --- Moonshot / Kimi open-platform balance -----------------------------------
// GET https://api.moonshot.cn/v1/users/me/balance (global: api.moonshot.ai)
// Bearer. Response:
// {"code":0,"status":true,"data":{"available_balance":12.34,
// "voucher_balance":0,"cash_balance":12.34}}
func moonshotQuery(apiKey, baseURL string) (*Usage, error) {
	base := strings.TrimSuffix(baseURL, "/")
	if base == "" {
		base = EndpointMoonshotChina
	}

	var out struct {
		Code   int  `json:"code"`
		Status bool `json:"status"`
		Data   struct {
			Available json.RawMessage `json:"available_balance"`
		} `json:"data"`
	}
	if _, err := getJSON(base+"/v1/users/me/balance", "Bearer "+apiKey, &out); err != nil {
		return nil, err
	}
	if out.Code != 0 {
		return nil, fmt.Errorf("%s", i18n.T("provider.vendors.moonshot.rejected", out.Code))
	}
	balance, ok := rawFloat(out.Data.Available)
	if !ok {
		return nil, errors.New(i18n.T("provider.vendors.moonshot.no_balance"))
	}
	return &Usage{
		Provider: "moonshot",
		PlanType: "pay-as-you-go",
		Rolling:  QuotaWindow{Status: StatusUnknown},
		Weekly:   QuotaWindow{Status: StatusUnknown},
		Monthly:  QuotaWindow{Status: StatusUnknown},
		Note:     fmt.Sprintf(i18n.T("provider.vendors.moonshot.note"), balance),
	}, nil
}

// --- SiliconFlow balance ------------------------------------------------------
// GET https://api.siliconflow.cn/v1/user/info (global: api.siliconflow.com)
// Bearer. Response:
// {"code":20000,"status":true,"data":{"balance":"1.00",
// "chargeBalance":"1.00","totalBalance":"1.00"}}
func siliconflowQuery(apiKey, baseURL string) (*Usage, error) {
	base := strings.TrimSuffix(baseURL, "/")
	if base == "" {
		base = EndpointSiliconFlowChina
	}

	var out struct {
		Code   int  `json:"code"`
		Status bool `json:"status"`
		Data   struct {
			Balance       json.RawMessage `json:"balance"`
			ChargeBalance json.RawMessage `json:"chargeBalance"`
			TotalBalance  json.RawMessage `json:"totalBalance"`
		} `json:"data"`
	}
	if _, err := getJSON(base+"/v1/user/info", "Bearer "+apiKey, &out); err != nil {
		return nil, err
	}
	if out.Code != 0 && out.Code != 20000 {
		return nil, fmt.Errorf("%s", i18n.T("provider.vendors.siliconflow.rejected", out.Code))
	}
	balance, ok := rawFloat(out.Data.TotalBalance)
	if !ok {
		balance, ok = rawFloat(out.Data.Balance)
	}
	if !ok {
		return nil, errors.New(i18n.T("provider.vendors.siliconflow.no_balance"))
	}
	return &Usage{
		Provider: "siliconflow",
		PlanType: "pay-as-you-go",
		Rolling:  QuotaWindow{Status: StatusUnknown},
		Weekly:   QuotaWindow{Status: StatusUnknown},
		Monthly:  QuotaWindow{Status: StatusUnknown},
		Note:     fmt.Sprintf(i18n.T("provider.vendors.siliconflow.note"), balance),
	}, nil
}

// --- OpenRouter ---------------------------------------------------------------
// GET https://openrouter.ai/api/v1/credits (management key required) returns
// {"data":{"total_credits":100.5,"total_usage":25.75}}. With a normal API key
// that endpoint is forbidden, so fall back to GET /key:
// {"data":{"usage":1.25,"limit":10,"limit_remaining":8.75}}
func openRouterQuery(apiKey, baseURL string) (*Usage, error) {
	base := strings.TrimSuffix(baseURL, "/")
	if base == "" {
		base = EndpointOpenRouter
	}

	var credits struct {
		Data struct {
			TotalCredits json.RawMessage `json:"total_credits"`
			TotalUsage   json.RawMessage `json:"total_usage"`
		} `json:"data"`
	}
	status, err := getJSON(base+"/credits", "Bearer "+apiKey, &credits)
	if err == nil {
		total, okTotal := rawFloat(credits.Data.TotalCredits)
		used, okUsed := rawFloat(credits.Data.TotalUsage)
		if okTotal && okUsed {
			return &Usage{
				Provider: "openrouter",
				PlanType: "pay-as-you-go",
				Rolling:  QuotaWindow{Status: StatusUnknown},
				Weekly:   QuotaWindow{Status: StatusUnknown},
				Monthly:  QuotaWindow{Status: StatusUnknown},
				Note: fmt.Sprintf(i18n.T("provider.vendors.openrouter.credits_note"),
					used, total, total-used),
			}, nil
		}
	}
	if err != nil && status != http.StatusUnauthorized && status != http.StatusForbidden {
		return nil, err
	}

	var key struct {
		Data struct {
			Usage          json.RawMessage `json:"usage"`
			Limit          json.RawMessage `json:"limit"`
			LimitRemaining json.RawMessage `json:"limit_remaining"`
		} `json:"data"`
	}
	if _, err := getJSON(base+"/key", "Bearer "+apiKey, &key); err != nil {
		return nil, err
	}
	used, ok := rawFloat(key.Data.Usage)
	if !ok {
		return nil, errors.New(i18n.T("provider.vendors.openrouter.no_data"))
	}
	if limit, ok := rawFloat(key.Data.Limit); ok {
		remaining, ok := rawFloat(key.Data.LimitRemaining)
		if !ok {
			remaining = limit - used
		}
		return &Usage{
			Provider: "openrouter",
			PlanType: "pay-as-you-go",
			Rolling:  QuotaWindow{Status: StatusUnknown},
			Weekly:   QuotaWindow{Status: StatusUnknown},
			Monthly:  QuotaWindow{Status: StatusUnknown},
			Note: fmt.Sprintf(i18n.T("provider.vendors.openrouter.key_note"),
				used, limit, remaining),
		}, nil
	}
	return &Usage{
		Provider: "openrouter",
		PlanType: "pay-as-you-go",
		Rolling:  QuotaWindow{Status: StatusUnknown},
		Weekly:   QuotaWindow{Status: StatusUnknown},
		Monthly:  QuotaWindow{Status: StatusUnknown},
		Note:     fmt.Sprintf(i18n.T("provider.vendors.openrouter.key_usage_note"), used),
	}, nil
}

// --- Generic OpenAI-compatible --------------------------------------------------
// No standard quota endpoint exists. Probe /models for key validity and try
// the OpenAI-style billing endpoints; without a usable quota source the query
// fails loudly so custom-provider validation rejects the entry.
func openAICompatibleQuery(apiKey, baseURL string) (*Usage, error) {
	base := strings.TrimSuffix(baseURL, "/")
	if base == "" {
		return nil, errors.New(i18n.T("provider.vendors.openai.base_url_required"))
	}

	type billingSub struct {
		TotalGranted float64 `json:"total_granted"`
		TotalUsed    float64 `json:"total_used"`
		TotalAvail   float64 `json:"total_available"`
	}
	// OpenAI-style billing endpoints. Compatible servers may implement
	// either the subscription endpoint or the legacy credit-grants one.
	for _, path := range []string{"/dashboard/billing/subscription", "/dashboard/billing/credit_grants"} {
		var sub billingSub
		if _, err := getJSON(base+path, "Bearer "+apiKey, &sub); err == nil && sub.TotalGranted > 0 {
			rolling := QuotaWindow{Status: "ok", Percent: clampPercent(sub.TotalUsed / sub.TotalGranted * 100)}
			markFullExhausted(&rolling)
			return &Usage{
				Provider: "custom",
				PlanType: "prepaid",
				Rolling:  rolling,
				Weekly:   QuotaWindow{Status: StatusUnknown},
				Monthly:  QuotaWindow{Status: StatusUnknown},
				Note:     fmt.Sprintf(i18n.T("provider.vendors.openai.note"), sub.TotalUsed, sub.TotalGranted),
			}, nil
		}
	}

	// No quota endpoint answered. Probe /models so a rejected key gets an
	// auth error instead of being misreported as "no quota endpoint".
	var models any
	status, err := getJSON(base+"/models", "Bearer "+apiKey, &models)
	if err != nil {
		if status == http.StatusUnauthorized || status == http.StatusForbidden {
			return nil, fmt.Errorf("%s", i18n.T("provider.vendors.openai.key_rejected", base))
		}
		return nil, fmt.Errorf("%s", i18n.T("provider.vendors.openai.key_check_failed", base, truncateMsg(err.Error(), 160)))
	}
	return nil, fmt.Errorf("%s", i18n.T("provider.vendors.openai.no_endpoint", base))
}
