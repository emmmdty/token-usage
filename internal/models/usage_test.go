package models

import (
	"testing"

	"github.com/emmmdty/token-usage/internal/provider"
)

func TestFromProviderUsageRemaining(t *testing.T) {
	usage := FromProviderUsage(&provider.Usage{
		Rolling: provider.QuotaWindow{Status: "ok", Percent: 35},
		Weekly:  provider.QuotaWindow{Status: provider.StatusExhausted, Percent: 100},
		Monthly: provider.QuotaWindow{Status: provider.StatusNone},
	})

	if usage.Rolling.Remaining == nil || *usage.Rolling.Remaining != 65 {
		t.Errorf("rolling remaining = %v, want 65", usage.Rolling.Remaining)
	}
	if usage.Rolling.Percent != 35 {
		t.Errorf("rolling percent = %d, want consumed 35", usage.Rolling.Percent)
	}
	if usage.Weekly.Remaining == nil || *usage.Weekly.Remaining != 0 {
		t.Errorf("exhausted remaining = %v, want 0", usage.Weekly.Remaining)
	}
	if usage.Monthly.Remaining != nil {
		t.Errorf("not-applicable window should omit remaining, got %v", usage.Monthly.Remaining)
	}
}
