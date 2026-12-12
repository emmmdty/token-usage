package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"errors"
	"github.com/emmmdty/token-usage/internal/i18n"
)

// MiniMaxOAuthProvider reads the quota of a MiniMax Code OAuth login. The
// account popup endpoint is different from the API-key Token Plan endpoint:
//
//	GET <api host>/backend/account/token_plan/remains_percent
//
// with the `mmoat_...` access token as Bearer.
type MiniMaxOAuthProvider struct {
	token   string
	baseURL string
}

func NewMiniMaxOAuthProvider(token, baseURL string) *MiniMaxOAuthProvider {
	base := strings.TrimSuffix(baseURL, "/")
	if base == "" {
		base = "https://api.minimaxi.com"
	}
	return &MiniMaxOAuthProvider{token: token, baseURL: base}
}

func (p *MiniMaxOAuthProvider) Name() string { return "minimax" }

func (p *MiniMaxOAuthProvider) IsAvailable() bool { return p.token != "" }

type mmOAuthRemain struct {
	ModelName string `json:"model_name"`

	IntervalUsed      json.RawMessage `json:"current_interval_used_percent"`
	IntervalTotal     json.RawMessage `json:"current_interval_total_percent"`
	IntervalRemaining json.RawMessage `json:"current_interval_remaining_percent"`
	IntervalStatus    *int            `json:"current_interval_status"`
	IntervalEnd       *int64          `json:"end_time"`

	WeeklyUsed      json.RawMessage `json:"current_weekly_used_percent"`
	WeeklyTotal     json.RawMessage `json:"current_weekly_total_percent"`
	WeeklyRemaining json.RawMessage `json:"current_weekly_remaining_percent"`
	WeeklyStatus    *int            `json:"current_weekly_status"`
	WeeklyEnd       *int64          `json:"weekly_end_time"`
}

func (p *MiniMaxOAuthProvider) GetUsage() (*Usage, error) {
	if p.token == "" {
		return nil, errors.New(i18n.T("provider.minimax.missing_token"))
	}
	url := p.baseURL + "/backend/account/token_plan/remains_percent"
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+p.token)
	req.Header.Set("Accept", "application/json")

	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s", i18n.T("provider.minimax.request_failed", err))
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, errors.New(i18n.T("provider.minimax.login_expired"))
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s", i18n.T("provider.minimax.http_error", resp.StatusCode))
	}

	var out struct {
		ModelRemains []mmOAuthRemain `json:"model_remains"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("%s", i18n.T("provider.minimax.decode_failed", err))
	}
	if len(out.ModelRemains) == 0 {
		return nil, errors.New(i18n.T("provider.minimax.no_entries"))
	}

	selected := -1
	for i, item := range out.ModelRemains {
		if strings.EqualFold(item.ModelName, "general") {
			selected = i
			break
		}
	}
	if selected < 0 {
		selected = 0
	}
	item := out.ModelRemains[selected]

	usage := &Usage{
		Provider: "minimax",
		PlanType: "Token Plan",
		Rolling:  mmOAuthWindow(item.IntervalUsed, item.IntervalTotal, item.IntervalRemaining, item.IntervalStatus, item.IntervalEnd),
		Weekly:   mmOAuthWindow(item.WeeklyUsed, item.WeeklyTotal, item.WeeklyRemaining, item.WeeklyStatus, item.WeeklyEnd),
		Monthly:  QuotaWindow{Status: StatusNone},
	}
	if usage.Rolling.Status == StatusUnknown && usage.Weekly.Status == StatusUnknown {
		return nil, errors.New(i18n.T("provider.minimax.no_windows"))
	}
	return usage, nil
}

func mmOAuthWindow(usedRaw, totalRaw, remainingRaw json.RawMessage, status *int, end *int64) QuotaWindow {
	w := QuotaWindow{Status: StatusUnknown}
	if status != nil {
		// MiniMax documents 1 = active, 2 = exhausted, 3 = no limit.
		switch *status {
		case 2:
			w.Status = StatusExhausted
		case 3:
			w.Status = StatusNone
			return w
		}
	}
	if w.Status == StatusUnknown {
		if used, ok := rawToPercent(usedRaw); ok {
			w.Percent = clampPercent(used)
			w.Status = "ok"
		} else if remaining, ok := rawToPercent(remainingRaw); ok {
			w.Percent = clampPercent(100 - remaining)
			w.Status = "ok"
		} else if total, ok := rawToPercent(totalRaw); ok && total > 0 {
			// Some responses only expose a total percentage; without a used
			// value this is not a usable window.
			_ = total
		}
	}
	if end != nil && *end > 0 {
		w.ResetAt = time.UnixMilli(*end)
	}
	if w.Status == StatusExhausted {
		w.Percent = 100
	}
	return w
}
