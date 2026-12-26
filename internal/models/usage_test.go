package models

import (
	"encoding/json"
	"math"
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
		t.Errorf("rolling percent = %v, want consumed 35", usage.Rolling.Percent)
	}
	if usage.Weekly.Remaining == nil || *usage.Weekly.Remaining != 0 {
		t.Errorf("exhausted remaining = %v, want 0", usage.Weekly.Remaining)
	}
	if usage.Monthly.Remaining != nil {
		t.Errorf("not-applicable window should omit remaining, got %v", usage.Monthly.Remaining)
	}
}

func TestFromProviderUsageKeepsDecimalsAndTrueExhaustion(t *testing.T) {
	usage := FromProviderUsage(&provider.Usage{
		Rolling: provider.QuotaWindow{Status: "ok", Percent: 99.6},
		Weekly:  provider.QuotaWindow{Status: "ok", Percent: 100},
		Monthly: provider.QuotaWindow{Status: provider.StatusNone},
	})
	if usage.Rolling.Status != "ok" || usage.Rolling.Percent != 99.6 {
		t.Errorf("rolling = %+v, want ok/99.6", usage.Rolling)
	}
	if usage.Rolling.Remaining == nil || *usage.Rolling.Remaining != 0.4 {
		t.Errorf("rolling remaining = %v, want 0.4", usage.Rolling.Remaining)
	}
	if usage.Weekly.Status != provider.StatusExhausted || usage.Weekly.Percent != 100 {
		t.Errorf("weekly = %+v, want exhausted/100", usage.Weekly)
	}
	if usage.Weekly.Remaining == nil || *usage.Weekly.Remaining != 0 {
		t.Errorf("weekly remaining = %v, want 0", usage.Weekly.Remaining)
	}
}

func TestFromProviderUsageNaNInfAndNearFullNoise(t *testing.T) {
	usage := FromProviderUsage(&provider.Usage{
		Rolling: provider.QuotaWindow{Status: "ok", Percent: math.NaN()},
		Weekly:  provider.QuotaWindow{Status: "ok", Percent: 100 - 99.6}, // 0.4000000000000057 in IEEE-754
		Monthly: provider.QuotaWindow{Status: "ok", Percent: 99.9999999},
	})
	if usage.Rolling.Percent != 0 || usage.Rolling.Remaining == nil || *usage.Rolling.Remaining != 100 {
		t.Errorf("NaN rolling = %+v, want 0 used / 100 remaining", usage.Rolling)
	}
	if usage.Weekly.Percent != 0.4 || usage.Weekly.Remaining == nil || *usage.Weekly.Remaining != 99.6 {
		t.Errorf("noisy weekly = %+v, want 0.4 / 99.6", usage.Weekly)
	}
	if usage.Monthly.Status != "ok" || usage.Monthly.Percent >= 100 {
		t.Errorf("near-full monthly = %+v, want ok with percent < 100", usage.Monthly)
	}
	if usage.Monthly.Remaining == nil || *usage.Monthly.Remaining <= 0 {
		t.Errorf("near-full monthly remaining = %v, want > 0", usage.Monthly.Remaining)
	}
	if _, err := json.Marshal(usage); err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}

	infUsage := FromProviderUsage(&provider.Usage{
		Rolling: provider.QuotaWindow{Status: "ok", Percent: math.Inf(1)},
		Weekly:  provider.QuotaWindow{Status: "ok", Percent: math.Inf(-1)},
	})
	if infUsage.Rolling.Status != provider.StatusExhausted || infUsage.Rolling.Percent != 100 {
		t.Errorf("+Inf rolling = %+v, want exhausted/100", infUsage.Rolling)
	}
	if infUsage.Weekly.Status != "ok" || infUsage.Weekly.Percent != 0 {
		t.Errorf("-Inf weekly = %+v, want ok/0", infUsage.Weekly)
	}
	if _, err := json.Marshal(infUsage); err != nil {
		t.Fatalf("json.Marshal(infUsage) failed: %v", err)
	}
}

func TestFromProviderUsageCopiesResetCreditsSummary(t *testing.T) {
	usage := FromProviderUsage(&provider.Usage{
		Rolling:      provider.QuotaWindow{Status: "ok", Percent: 10},
		Weekly:       provider.QuotaWindow{Status: "ok", Percent: 20},
		Monthly:      provider.QuotaWindow{Status: provider.StatusNone},
		ResetCredits: &provider.CodexResetCreditsSummary{AvailableCount: 2},
	})
	if usage.ResetCredits == nil || usage.ResetCredits.AvailableCount != 2 {
		t.Fatalf("reset credits = %+v, want availableCount 2", usage.ResetCredits)
	}
	// Providers without reset credits keep the field omitted.
	plain := FromProviderUsage(&provider.Usage{
		Rolling: provider.QuotaWindow{Status: "ok", Percent: 10},
		Weekly:  provider.QuotaWindow{Status: "ok", Percent: 20},
		Monthly: provider.QuotaWindow{Status: provider.StatusNone},
	})
	if plain.ResetCredits != nil {
		t.Errorf("plain provider reset credits = %+v, want nil", plain.ResetCredits)
	}
}
