package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"errors"
	"github.com/emmmdty/token-usage/internal/i18n"
)

// DSHDeepSeekProvider reads the DeepSeek Platform wallet shown by DeepSeek
// Harness. DSH stores an account grant (not a DeepSeek API key), so the
// request uses the same `x-dsh-auth-token` and client identity headers as
// the harness.
type DSHDeepSeekProvider struct {
	token string
	base  string
}

func NewDSHDeepSeekProvider(token string) *DSHDeepSeekProvider {
	return &DSHDeepSeekProvider{token: token, base: "https://platform.deepseek.com"}
}

func (p *DSHDeepSeekProvider) Name() string { return "deepseek-dsh" }

func (p *DSHDeepSeekProvider) IsAvailable() bool { return p.token != "" }

type dshWallet struct {
	Currency string `json:"currency"`
	Balance  string `json:"balance"`
}

type dshSummary struct {
	Data struct {
		BizData struct {
			NormalWallets []dshWallet `json:"normal_wallets"`
			BonusWallets  []dshWallet `json:"bonus_wallets"`
		} `json:"biz_data"`
	} `json:"data"`
}

func (p *DSHDeepSeekProvider) GetUsage() (*Usage, error) {
	if p.token == "" {
		return nil, errors.New(i18n.T("provider.dsh.missing_token"))
	}
	req, err := http.NewRequest("GET", p.base+"/api/v0/users/get_user_summary", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("x-dsh-auth-token", p.token)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 DeepSeekHarness/0.2.2")
	req.Header.Set("x-client-platform", "desktop-win")
	req.Header.Set("x-client-version", "0.2.2")
	req.Header.Set("x-client-locale", "zh_CN")
	_, offset := time.Now().Zone()
	req.Header.Set("x-client-timezone-offset", strconv.Itoa(offset))

	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s", i18n.T("provider.dsh.request_failed", err))
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, errors.New(i18n.T("provider.dsh.login_expired"))
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s", i18n.T("provider.dsh.http_error", resp.StatusCode))
	}

	body, err := readProviderBody(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("%s", i18n.T("provider.dsh.decode_failed", err))
	}
	var out dshSummary
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("%s", i18n.T("provider.dsh.decode_failed", err))
	}
	normal := out.Data.BizData.NormalWallets
	bonus := out.Data.BizData.BonusWallets
	if len(normal) == 0 && len(bonus) == 0 {
		return nil, errors.New(i18n.T("provider.dsh.no_balance"))
	}
	note := dshBalanceNote(normal, bonus)
	return &Usage{
		Provider: "deepseek-dsh",
		PlanType: "pay-as-you-go",
		Rolling:  QuotaWindow{Status: StatusUnknown},
		Weekly:   QuotaWindow{Status: StatusUnknown},
		Monthly:  QuotaWindow{Status: StatusUnknown},
		Note:     note,
	}, nil
}

func dshBalanceNote(normal, bonus []dshWallet) string {
	var parts []string
	for _, w := range normal {
		if w.Balance != "" {
			parts = append(parts, walletAmount(w))
		}
	}
	for _, w := range bonus {
		if w.Balance != "" {
			parts = append(parts, i18n.T("provider.dsh.bonus", walletAmount(w)))
		}
	}
	if len(parts) == 0 {
		return i18n.T("provider.dsh.no_balance")
	}
	return i18n.T("provider.dsh.note", strings.Join(parts, " + "))
}

func walletAmount(w dshWallet) string {
	symbol := w.Currency
	switch w.Currency {
	case "CNY":
		symbol = "¥"
	case "USD":
		symbol = "$"
	}
	return symbol + w.Balance
}
