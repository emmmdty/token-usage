package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"errors"
	"github.com/emmmdty/token-usage/internal/envutil"
	"github.com/emmmdty/token-usage/internal/i18n"
)

// BailianProvider reads Alibaba Cloud Bailian Coding Plan quota through the
// official `bl` CLI. The quota endpoint requires the console login, not the
// plan's model API key, so shelling out to the unmodified CLI is both the
// documented and the safest path.
type BailianProvider struct {
	bin string
}

func NewBailianProvider() *BailianProvider {
	return &BailianProvider{bin: lookPathBailian()}
}

func lookPathBailian() string {
	for _, name := range []string{"bl", "bailian"} {
		if path, err := exec.LookPath(name); err == nil {
			return path
		}
	}
	return ""
}

func BailianAvailable() bool {
	return lookPathBailian() != ""
}

func (p *BailianProvider) Name() string { return "bailian" }

func (p *BailianProvider) IsAvailable() bool { return p.bin != "" }

type blQuota struct {
	UsedQuota  *float64        `json:"usedQuota"`
	TotalQuota *float64        `json:"totalQuota"`
	ResetTime  json.RawMessage `json:"resetTime"`
	Percentage *float64        `json:"percentage"`
}

type blCodingPlanUsage struct {
	Per5Hour     *blQuota `json:"per5Hour"`
	PerWeek      *blQuota `json:"perWeek"`
	PerBillMonth *blQuota `json:"perBillMonth"`
	InstanceType string   `json:"instanceType"`
}

func (p *BailianProvider) GetUsage() (*Usage, error) {
	if p.bin == "" {
		return nil, errors.New(i18n.T("provider.bailian.cli_required"))
	}

	return cachedQuery("bailian:"+p.bin, 120*time.Second, func() (*Usage, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		cmd := exec.CommandContext(ctx, p.bin, "usage", "coding-plan", "--output", "json")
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
			return nil, fmt.Errorf("%s", i18n.T("provider.bailian.cli_error", truncateMsg(msg, 200)))
		}

		var out blCodingPlanUsage
		if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
			return nil, fmt.Errorf("%s", i18n.T("provider.bailian.unexpected_output", err))
		}
		if out.Per5Hour == nil && out.PerWeek == nil && out.PerBillMonth == nil {
			return nil, errors.New(i18n.T("provider.bailian.no_subscription"))
		}

		usage := &Usage{
			Provider: "bailian",
			PlanType: "Coding Plan",
			Rolling:  blWindow(out.Per5Hour),
			Weekly:   blWindow(out.PerWeek),
			Monthly:  blWindow(out.PerBillMonth),
		}
		if out.InstanceType != "" {
			usage.PlanType = "Coding Plan (" + out.InstanceType + ")"
		}
		if usage.Rolling.Status == StatusUnknown && usage.Weekly.Status == StatusUnknown && usage.Monthly.Status == StatusUnknown {
			return nil, errors.New(i18n.T("provider.bailian.no_windows"))
		}
		return usage, nil
	})
}

func blWindow(q *blQuota) QuotaWindow {
	if q == nil {
		return QuotaWindow{Status: StatusUnknown}
	}
	window := QuotaWindow{Status: StatusUnknown}
	if q.UsedQuota != nil && q.TotalQuota != nil && *q.TotalQuota > 0 {
		window.Percent = clampPercent(*q.UsedQuota / *q.TotalQuota * 100)
		window.Status = "ok"
	} else if q.Percentage != nil {
		pct := *q.Percentage
		if pct > 0 && pct < 1 {
			pct *= 100
		}
		window.Percent = clampPercent(pct)
		window.Status = "ok"
	}
	markFullExhausted(&window)
	if f, ok := rawFloat(q.ResetTime); ok && f > 0 {
		if f > 1e12 {
			f /= 1000
		}
		window.ResetAt = time.Unix(int64(f), 0)
	}
	return window
}
