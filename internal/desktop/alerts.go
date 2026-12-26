package desktop

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/emmmdty/token-usage/internal/display"
	"github.com/emmmdty/token-usage/internal/i18n"
)

// QuotaAlertSnapshot is the sanitized per-account summary fed into
// AlertEvaluator after each background poll.
type QuotaAlertSnapshot struct {
	Provider       string
	ProviderLabel  string
	Account        string
	AccountDisplay string
	Remaining      float64
	Exhausted      bool
	Managed        bool
	Active         bool
	PayG           bool
	HasError       bool
}

// Alert is a deduplicated desktop notification produced by AlertEvaluator.
type Alert struct {
	Key   string
	Title string
	Body  string
}

// AlertEvaluator tracks previous quota states and enforces per-key cooldowns
// so background polling notifies on meaningful transitions without spamming.
type AlertEvaluator struct {
	mu           sync.Mutex
	lowThreshold float64
	cooldown     time.Duration
	lastSent     map[string]time.Time
	wasExhausted map[string]bool
	initialized  bool
}

// NewAlertEvaluator builds an evaluator with the given low-remaining percent
// threshold (e.g. 15) and notification cooldown (default 2h).
func NewAlertEvaluator(lowThreshold float64, cooldown time.Duration) *AlertEvaluator {
	if lowThreshold <= 0 {
		lowThreshold = 15
	}
	if cooldown <= 0 {
		cooldown = 2 * time.Hour
	}
	return &AlertEvaluator{
		lowThreshold: lowThreshold,
		cooldown:     cooldown,
		lastSent:     map[string]time.Time{},
		wasExhausted: map[string]bool{},
	}
}

func alertAccountKey(provider, account string) string {
	return strings.ToLower(strings.TrimSpace(provider)) + "/" + strings.ToLower(strings.TrimSpace(account))
}

// Evaluate compares the latest quota snapshots against prior state and returns
// zero or more new alerts ready to display.
func (e *AlertEvaluator) Evaluate(snaps []QuotaAlertSnapshot, now time.Time) []Alert {
	if now.IsZero() {
		now = time.Now()
	}
	e.mu.Lock()
	defer e.mu.Unlock()

	// Precompute the healthiest alternate managed account per provider for
	// actionable switch suggestions.
	bestAlt := map[string]*QuotaAlertSnapshot{}
	for i := range snaps {
		s := &snaps[i]
		if s.HasError || s.PayG || !s.Managed || s.Active || s.Exhausted {
			continue
		}
		cur := bestAlt[s.Provider]
		if cur == nil || s.Remaining > cur.Remaining {
			bestAlt[s.Provider] = s
		}
	}

	var alerts []Alert
	for _, s := range snaps {
		if s.HasError || s.PayG {
			continue
		}
		acctKey := alertAccountKey(s.Provider, s.Account)
		label := display.SanitizeControl(strings.TrimSpace(s.ProviderLabel))
		if label == "" {
			label = s.Provider
		}
		acctDisp := display.SanitizeControl(strings.TrimSpace(s.AccountDisplay))
		if acctDisp != "" && acctDisp != "local" {
			label = fmt.Sprintf("%s (%s)", label, acctDisp)
		}

		prevExh := e.wasExhausted[acctKey]
		e.wasExhausted[acctKey] = s.Exhausted

		// 1. Recovery alert: previously exhausted account is usable again.
		if e.initialized && prevExh && !s.Exhausted && s.Remaining > 0 {
			key := "recovered:" + acctKey
			if e.canSend(key, now) {
				alerts = append(alerts, Alert{
					Key:   key,
					Title: i18n.T("tray.alert.recovered_title"),
					Body:  i18n.T("tray.alert.recovered_body", label, display.Percent(s.Remaining)),
				})
				e.lastSent[key] = now
			}
			continue
		}

		// 2. Exhausted or low-quota alert.
		if s.Exhausted {
			key := "exhausted:" + acctKey
			if e.canSend(key, now) {
				body := i18n.T("tray.alert.exhausted_body", label)
				if s.Active {
					if alt := bestAlt[s.Provider]; alt != nil && alt.Remaining > 0 {
						body = i18n.T("tray.alert.exhausted_switch_body", label, display.SanitizeControl(alt.AccountDisplay), display.Percent(alt.Remaining))
					}
				}
				alerts = append(alerts, Alert{
					Key:   key,
					Title: i18n.T("tray.alert.exhausted_title"),
					Body:  body,
				})
				e.lastSent[key] = now
			}
			continue
		}

		if s.Remaining <= e.lowThreshold {
			key := "low:" + acctKey
			if e.canSend(key, now) {
				body := i18n.T("tray.alert.low_body", label, display.Percent(s.Remaining))
				if s.Active {
					if alt := bestAlt[s.Provider]; alt != nil && alt.Remaining >= s.Remaining+15 {
						body = i18n.T("tray.alert.low_switch_body", label, display.Percent(s.Remaining), display.SanitizeControl(alt.AccountDisplay), display.Percent(alt.Remaining))
					}
				}
				alerts = append(alerts, Alert{
					Key:   key,
					Title: i18n.T("tray.alert.low_title"),
					Body:  body,
				})
				e.lastSent[key] = now
			}
		}
	}

	e.initialized = true
	return alerts
}

func (e *AlertEvaluator) canSend(key string, now time.Time) bool {
	if prev, ok := e.lastSent[key]; ok && now.Sub(prev) < e.cooldown {
		return false
	}
	return true
}
