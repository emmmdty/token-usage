// Package models holds the shared usage/quota data shapes used for output.
package models

import (
	"time"

	"github.com/emmmdty/token-usage/internal/provider"
)

// QuotaWindow 表示一个配额窗口
type QuotaWindow struct {
	Status  string `json:"status"`
	Percent int    `json:"percent"` // percentage consumed
	// Remaining is the percentage left. It is present for resolved and
	// exhausted windows; none/idle/unknown windows omit it.
	Remaining *int      `json:"remaining,omitempty"`
	ResetsAt  time.Time `json:"resetsAt"`
}

// Usage 表示配额使用情况
type Usage struct {
	Rolling QuotaWindow `json:"rolling"`
	Weekly  QuotaWindow `json:"weekly"`
	Monthly QuotaWindow `json:"monthly"`
	Note    string      `json:"note,omitempty"`
	// Account is the provider-readable account identity (display only).
	Account string `json:"account,omitempty"`
}

// Model 表示一个可用模型
type Model struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Pricing struct {
		Input  float64 `json:"input"`
		Output float64 `json:"output"`
	} `json:"pricing"`
}

// FromProviderUsage 将 provider.Usage 转换为 models.Usage
func FromProviderUsage(p *provider.Usage) *Usage {
	return &Usage{
		Rolling: fromProviderWindow(p.Rolling),
		Weekly:  fromProviderWindow(p.Weekly),
		Monthly: fromProviderWindow(p.Monthly),
		Note:    p.Note,
		Account: p.Account,
	}
}

func fromProviderWindow(w provider.QuotaWindow) QuotaWindow {
	out := QuotaWindow{
		Status:   w.Status,
		Percent:  w.Percent,
		ResetsAt: w.ResetAt,
	}
	switch w.Status {
	case "ok":
		remaining := 100 - clamp(w.Percent)
		out.Remaining = &remaining
	case provider.StatusExhausted:
		remaining := 0
		out.Remaining = &remaining
	}
	return out
}

func clamp(p int) int {
	if p < 0 {
		return 0
	}
	if p > 100 {
		return 100
	}
	return p
}
