package desktop

import (
	"strings"
	"testing"
	"time"
)

func TestAlertEvaluatorLowSwitchRecoveryAndCooldown(t *testing.T) {
	ev := NewAlertEvaluator(15, 2*time.Hour)
	base := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)

	// Active Codex account at 10% with healthy alternate at 85%.
	snaps := []QuotaAlertSnapshot{
		{Provider: "codex", ProviderLabel: "Codex", Account: "work", AccountDisplay: "w***k", Remaining: 10, Managed: true, Active: true},
		{Provider: "codex", ProviderLabel: "Codex", Account: "personal", AccountDisplay: "p***l", Remaining: 85, Managed: true, Active: false},
	}
	alerts := ev.Evaluate(snaps, base)
	if len(alerts) != 1 {
		t.Fatalf("expected 1 low alert, got %+v", alerts)
	}
	if !strings.Contains(alerts[0].Key, "low:codex/work") {
		t.Errorf("unexpected alert key: %s", alerts[0].Key)
	}
	if !strings.Contains(alerts[0].Body, "p***l") {
		t.Errorf("expected alternate switch suggestion in body, got %q", alerts[0].Body)
	}

	// Re-evaluating within cooldown suppresses duplicate low alert.
	if dup := ev.Evaluate(snaps, base.Add(30*time.Minute)); len(dup) != 0 {
		t.Fatalf("expected cooldown suppression, got %+v", dup)
	}

	// Transition to exhausted fires exhausted alert.
	snaps[0].Remaining = 0
	snaps[0].Exhausted = true
	exhAlerts := ev.Evaluate(snaps, base.Add(40*time.Minute))
	if len(exhAlerts) != 1 || !strings.Contains(exhAlerts[0].Key, "exhausted:codex/work") {
		t.Fatalf("expected exhausted alert, got %+v", exhAlerts)
	}

	// Transition back to usable fires recovery alert.
	snaps[0].Remaining = 100
	snaps[0].Exhausted = false
	recAlerts := ev.Evaluate(snaps, base.Add(50*time.Minute))
	if len(recAlerts) != 1 || !strings.Contains(recAlerts[0].Key, "recovered:codex/work") {
		t.Fatalf("expected recovery alert, got %+v", recAlerts)
	}
}

func TestSanitizeNotifyTextStripsControlsAndBoundsLength(t *testing.T) {
	got := sanitizeNotifyText("hello\x1b[31m\nworld\r\n!", 20)
	if strings.ContainsAny(got, "\x1b\r\n") {
		t.Errorf("control chars leaked: %q", got)
	}
	long := sanitizeNotifyText(strings.Repeat("a", 200), 20)
	if len([]rune(long)) > 20 {
		t.Errorf("length exceeded 20 runes: %d", len([]rune(long)))
	}
}
