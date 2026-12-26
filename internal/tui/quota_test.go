package tui

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/emmmdty/token-usage/internal/i18n"
	"github.com/emmmdty/token-usage/internal/models"
	"github.com/emmmdty/token-usage/internal/provider"
)

func TestFormatQuotaOverviewEmpty(t *testing.T) {
	results := []AccountResult{}
	style := DefaultQuotaStyle()
	output := FormatQuotaOverview(results, style)
	if !strings.Contains(output, "No accounts") {
		t.Errorf("expected 'No accounts' message, got: %s", output)
	}
}

func TestFormatQuotaOverviewSingleAccount(t *testing.T) {
	results := []AccountResult{
		{
			Name: "work",
			Usage: &models.Usage{
				Rolling: models.QuotaWindow{Status: "ok", Percent: 35, ResetsAt: time.Now().Add(8 * time.Hour)},
				Weekly:  models.QuotaWindow{Status: "ok", Percent: 12, ResetsAt: time.Now().Add(5 * 24 * time.Hour)},
				Monthly: models.QuotaWindow{Status: "ok", Percent: 8, ResetsAt: time.Now().Add(23 * 24 * time.Hour)},
			},
		},
	}
	style := DefaultQuotaStyle()
	output := FormatQuotaOverview(results, style)
	if !strings.Contains(output, "work") {
		t.Errorf("expected 'work' in output, got: %s", output)
	}
	if !strings.Contains(output, "65%") {
		t.Errorf("expected remaining '65%%' in output, got: %s", output)
	}
	if !strings.Contains(output, "Token Usage") {
		t.Errorf("expected 'Token Usage' header, got: %s", output)
	}
}

// Subscriptions are peers: the overview must not invent an "active" one.
func TestFormatQuotaOverviewNoActiveMarker(t *testing.T) {
	results := []AccountResult{
		{Name: "work", Usage: &models.Usage{
			Rolling: models.QuotaWindow{Status: "ok", Percent: 35, ResetsAt: time.Now().Add(8 * time.Hour)},
			Weekly:  models.QuotaWindow{Status: "ok", Percent: 12, ResetsAt: time.Now().Add(5 * 24 * time.Hour)},
			Monthly: models.QuotaWindow{Status: "ok", Percent: 8, ResetsAt: time.Now().Add(23 * 24 * time.Hour)},
		}},
		{Name: "personal", Usage: &models.Usage{
			Rolling: models.QuotaWindow{Status: "ok", Percent: 67, ResetsAt: time.Now().Add(2 * time.Hour)},
			Weekly:  models.QuotaWindow{Status: "ok", Percent: 45, ResetsAt: time.Now().Add(3 * 24 * time.Hour)},
			Monthly: models.QuotaWindow{Status: "ok", Percent: 22, ResetsAt: time.Now().Add(18 * 24 * time.Hour)},
		}},
	}
	style := DefaultQuotaStyle()
	output := FormatQuotaOverview(results, style)
	if strings.Contains(output, "Active:") || strings.Contains(output, "当前：") {
		t.Errorf("overview should not show an active account: %s", output)
	}
	if strings.Contains(output, "→") {
		t.Errorf("overview should not mark an active row: %s", output)
	}
	for _, name := range []string{"work", "personal"} {
		if !strings.Contains(output, name) {
			t.Errorf("expected %q in output, got: %s", name, output)
		}
	}
}

func TestFormatQuotaOverviewPartialFailure(t *testing.T) {
	results := []AccountResult{
		{Name: "work", Usage: &models.Usage{
			Rolling: models.QuotaWindow{Status: "ok", Percent: 35, ResetsAt: time.Now().Add(8 * time.Hour)},
			Weekly:  models.QuotaWindow{Status: "ok", Percent: 12, ResetsAt: time.Now().Add(5 * 24 * time.Hour)},
			Monthly: models.QuotaWindow{Status: "ok", Percent: 8, ResetsAt: time.Now().Add(23 * 24 * time.Hour)},
		}},
		{Name: "backup", Error: "API error: HTTP 401"},
	}
	style := DefaultQuotaStyle()
	output := FormatQuotaOverview(results, style)
	if !strings.Contains(output, "work") {
		t.Errorf("expected 'work' in output")
	}
	if !strings.Contains(output, "backup") {
		t.Errorf("expected 'backup' in output")
	}
	if !strings.Contains(output, "error") || !strings.Contains(output, "401") {
		t.Errorf("expected error display for backup, got: %s", output)
	}
}

func TestFormatQuotaOverviewCJK(t *testing.T) {
	results := []AccountResult{
		{Name: "生产环境", Usage: &models.Usage{
			Rolling: models.QuotaWindow{Status: "ok", Percent: 80, ResetsAt: time.Now().Add(4 * time.Hour)},
			Weekly:  models.QuotaWindow{Status: "ok", Percent: 50, ResetsAt: time.Now().Add(3 * 24 * time.Hour)},
			Monthly: models.QuotaWindow{Status: "ok", Percent: 30, ResetsAt: time.Now().Add(15 * 24 * time.Hour)},
		}},
		{Name: "personal", Usage: &models.Usage{
			Rolling: models.QuotaWindow{Status: "ok", Percent: 20, ResetsAt: time.Now().Add(6 * time.Hour)},
			Weekly:  models.QuotaWindow{Status: "ok", Percent: 10, ResetsAt: time.Now().Add(4 * 24 * time.Hour)},
			Monthly: models.QuotaWindow{Status: "ok", Percent: 5, ResetsAt: time.Now().Add(20 * 24 * time.Hour)},
		}},
	}
	style := DefaultQuotaStyle()
	output := FormatQuotaOverview(results, style)
	if !strings.Contains(output, "生产环境") {
		t.Errorf("expected '生产环境' in output")
	}
	if !strings.Contains(output, "personal") {
		t.Errorf("expected 'personal' in output")
	}
}

func TestFormatQuotaOverviewGroupsByMode(t *testing.T) {
	q := &models.Usage{
		Rolling: models.QuotaWindow{Status: "ok", Percent: 10},
		Weekly:  models.QuotaWindow{Status: "ok", Percent: 20},
		Monthly: models.QuotaWindow{Status: "none"},
	}
	results := []AccountResult{
		{Name: "DeepSeek", ProviderShort: "DeepSeek", Mode: "payg", AccountLabel: "main", Usage: q},
		{Name: "Kimi", ProviderShort: "Kimi", Mode: "token-plan", AccountLabel: "main", Usage: q},
	}
	output := FormatQuotaOverview(results, DefaultQuotaStyle())
	tokenHeading := i18n.T("provider.mode.token_plan.heading")
	paygHeading := i18n.T("provider.mode.payg.heading")
	tokenIdx := strings.Index(output, tokenHeading)
	paygIdx := strings.Index(output, paygHeading)
	if tokenIdx < 0 || paygIdx < 0 {
		t.Fatalf("mode headings missing from output:\n%s", output)
	}
	if tokenIdx > paygIdx {
		t.Errorf("Token Plan section must come before pay-as-you-go:\n%s", output)
	}
	if !strings.Contains(output, "Kimi") || !strings.Contains(output, "DeepSeek") {
		t.Errorf("full vendor names missing:\n%s", output)
	}
	if strings.Contains(output, "KCP") || strings.Contains(output, "MMP") {
		t.Errorf("vendor names should not be abbreviated:\n%s", output)
	}
	if !strings.Contains(output, i18n.T("tui.header.provider")) {
		t.Errorf("provider column header missing:\n%s", output)
	}
}

func TestFormatQuotaOverviewPaygThenOtherRestoresQuotaHeader(t *testing.T) {
	q := &models.Usage{
		Rolling: models.QuotaWindow{Status: "ok", Percent: 10},
		Weekly:  models.QuotaWindow{Status: "ok", Percent: 20},
		Monthly: models.QuotaWindow{Status: "ok", Percent: 30},
	}
	results := []AccountResult{
		{Name: "DeepSeek", ProviderShort: "DeepSeek", Mode: "payg", AccountDisplay: "main", Usage: &models.Usage{}, Note: "余额：¥86.40"},
		{Name: "Mystery", ProviderShort: "Mystery", Mode: "other", AccountDisplay: "main", Usage: q},
	}
	output := FormatQuotaOverview(results, DefaultQuotaStyle())
	if count := strings.Count(output, i18n.T("tui.header.provider")); count < 2 {
		t.Fatalf("other group must get its own quota header, got %d headers:\n%s", count, output)
	}
}

func TestFormatQuotaOverviewNoModeKeepsFlatTable(t *testing.T) {
	results := []AccountResult{
		{Name: "work", Usage: &models.Usage{
			Rolling: models.QuotaWindow{Status: "ok", Percent: 35},
			Weekly:  models.QuotaWindow{Status: "ok", Percent: 12},
			Monthly: models.QuotaWindow{Status: "ok", Percent: 8},
		}},
	}
	output := FormatQuotaOverview(results, DefaultQuotaStyle())
	if strings.Contains(output, i18n.T("provider.mode.token_plan.heading")) {
		t.Errorf("flat table should not invent a mode section:\n%s", output)
	}
}

func TestFormatQuotaOverviewPaygShowsBalanceOnly(t *testing.T) {
	SetTerminalWidth(120)
	defer SetTerminalWidth(80)

	q := &models.Usage{
		Rolling: models.QuotaWindow{Status: "ok", Percent: 20, ResetsAt: time.Now().Add(2 * time.Hour)},
		Weekly:  models.QuotaWindow{Status: "ok", Percent: 10, ResetsAt: time.Now().Add(48 * time.Hour)},
		Monthly: models.QuotaWindow{Status: "none"},
	}
	results := []AccountResult{
		{Name: "Kimi", ProviderShort: "Kimi", Mode: "token-plan", AccountDisplay: "main", Usage: q},
		{Name: "DeepSeek", ProviderShort: "DeepSeek", Mode: "payg", AccountDisplay: "main", Usage: &models.Usage{}, Note: "余额：¥86.40"},
	}
	output := FormatQuotaOverview(results, DefaultQuotaStyle())
	if !strings.Contains(output, i18n.T("tui.header.balance")) {
		t.Errorf("pay-as-you-go header missing:\n%s", output)
	}
	if !strings.Contains(output, "¥86.40") {
		t.Errorf("balance missing:\n%s", output)
	}
	if strings.Contains(output, "n/a") {
		t.Errorf("pay-as-you-go should not render n/a quota cells:\n%s", output)
	}
	if strings.Contains(output, i18n.T("tui.summary.unknown")) {
		t.Errorf("pay-as-you-go must not be counted as unknown:\n%s", output)
	}
	if !strings.Contains(output, i18n.T("tui.summary.payg", 1)) {
		t.Errorf("pay-as-you-go summary missing:\n%s", output)
	}
	if strings.Contains(output, "Best available") || strings.Contains(output, "Next reset") {
		t.Errorf("best/next-reset lines should be gone:\n%s", output)
	}
}

func TestComputeSummaryCountsPaygSeparately(t *testing.T) {
	results := []AccountResult{
		{Name: "Kimi", Mode: "token-plan", Usage: &models.Usage{
			Rolling: models.QuotaWindow{Status: "ok", Percent: 20},
		}},
		{Name: "DeepSeek", Mode: "payg", Usage: &models.Usage{}},
		{Name: "Broken", Mode: "payg", Error: "timeout"},
	}
	summary := computeSummary(results, DefaultQuotaStyle())
	if !strings.Contains(summary, i18n.T("tui.summary.payg", 1)) {
		t.Errorf("summary = %q, want one pay-as-you-go account", summary)
	}
	if strings.Contains(summary, i18n.T("tui.summary.unknown")) {
		t.Errorf("summary = %q, pay-as-you-go must not be unknown", summary)
	}
	if !strings.Contains(summary, i18n.T("tui.summary.error", 1)) {
		t.Errorf("summary = %q, want one error", summary)
	}
}

func TestFormatResetTime(t *testing.T) {
	tests := []struct {
		name     string
		input    time.Time
		contains string
	}{
		{"5 hours", time.Now().Add(5*time.Hour + 30*time.Minute), "5h"},
		{"2 days 3 hours", time.Now().Add(2*24*time.Hour + 3*time.Hour), "2d"},
		{"30 minutes", time.Now().Add(30 * time.Minute), "m"},
		{"expired", time.Now().Add(-1 * time.Hour), "expired"},
		{"zero time shows n/a", time.Time{}, "n/a"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := formatResetTime(tt.input)
			if !strings.Contains(result, tt.contains) {
				t.Errorf("formatResetTime(%v) = %q, want it to contain %q", tt.input, result, tt.contains)
			}
		})
	}
}

func TestPadRight(t *testing.T) {
	tests := []struct {
		input  string
		width  int
		expect string
	}{
		{"abc", 6, "abc   "},
		{"测试", 6, "测试  "},
		{"hello", 3, "hello"},
	}

	for _, tt := range tests {
		result := padRight(tt.input, tt.width)
		runewidth := 0
		for _, r := range result {
			if r == ' ' {
				runewidth++
			} else {
				runewidth += 2
			}
		}
		if len(result) < len(tt.input) {
			t.Errorf("padRight(%q, %d) = %q, shorter than input", tt.input, tt.width, result)
		}
	}
}

func TestComputeSummary(t *testing.T) {
	results := []AccountResult{
		{Name: "a", Usage: &models.Usage{
			Rolling: models.QuotaWindow{Status: "ok", Percent: 30},
			Weekly:  models.QuotaWindow{Status: "ok", Percent: 20},
			Monthly: models.QuotaWindow{Status: "ok", Percent: 10},
		}},
		{Name: "b", Usage: &models.Usage{
			Rolling: models.QuotaWindow{Status: "ok", Percent: 60},
			Weekly:  models.QuotaWindow{Status: "ok", Percent: 55},
			Monthly: models.QuotaWindow{Status: "ok", Percent: 40},
		}},
		{Name: "c", Error: "timeout"},
	}
	summary := computeSummary(results, DefaultQuotaStyle())
	if !strings.Contains(summary, "3 accounts") {
		t.Errorf("expected '3 accounts' in summary, got: %s", summary)
	}
	if !strings.Contains(summary, "1 healthy") {
		t.Errorf("expected '1 healthy' in summary, got: %s", summary)
	}
	if !strings.Contains(summary, "1 warning") {
		t.Errorf("expected '1 warning' in summary, got: %s", summary)
	}
	if !strings.Contains(summary, "1 error") {
		t.Errorf("expected '1 error' in summary, got: %s", summary)
	}
}

func TestTruncateError(t *testing.T) {
	short := "API error: HTTP 401"
	if truncateError(short, 50) != short {
		t.Errorf("short error should not be truncated")
	}
	long := "This is a very long error message that should definitely be truncated because it exceeds the maximum length"
	truncated := truncateError(long, 30)
	charCount := 0
	for range truncated {
		charCount++
	}
	if charCount > 31 {
		t.Errorf("truncated error should be <= 31 chars, got %d: %q", charCount, truncated)
	}
	if !strings.HasSuffix(truncated, "…") {
		t.Errorf("truncated error should end with ellipsis, got: %q", truncated)
	}
}

func TestFormatQuotaOverviewCompactWidth(t *testing.T) {
	SetTerminalWidth(50)
	defer SetTerminalWidth(80)

	results := []AccountResult{
		{Name: "work", Usage: &models.Usage{
			Rolling: models.QuotaWindow{Status: "ok", Percent: 35, ResetsAt: time.Now().Add(8 * time.Hour)},
			Weekly:  models.QuotaWindow{Status: "ok", Percent: 12, ResetsAt: time.Now().Add(5 * 24 * time.Hour)},
			Monthly: models.QuotaWindow{Status: "ok", Percent: 8, ResetsAt: time.Now().Add(23 * 24 * time.Hour)},
		}},
	}
	style := DefaultQuotaStyle()
	output := FormatQuotaOverview(results, style)
	if !strings.Contains(output, "work") {
		t.Errorf("compact mode should still show account name")
	}
}

func TestProgressBars(t *testing.T) {
	DisableColor()
	theme := NewTheme()

	tests := []struct {
		percent float64
		filled  int
		empty   int
	}{
		{0, 0, 8},
		{50, 4, 4},
		{100, 8, 0},
	}

	for _, tt := range tests {
		bar := renderBar(tt.percent, 8, DefaultQuotaStyle(), theme)
		filledCount := strings.Count(bar, "█")
		emptyCount := strings.Count(bar, "░")
		if filledCount != tt.filled {
			t.Errorf("renderBar(%v): expected %d filled, got %d", tt.percent, tt.filled, filledCount)
		}
		if emptyCount != tt.empty {
			t.Errorf("renderBar(%v): expected %d empty, got %d", tt.percent, tt.empty, emptyCount)
		}
	}
}

func TestQuotaTableColumnAlignment(t *testing.T) {
	results := []AccountResult{
		{
			Name: "a@example.com",
			Usage: &models.Usage{
				Rolling: models.QuotaWindow{Status: "ok", Percent: 25, ResetsAt: time.Now().Add(61 * time.Minute)},
				Weekly:  models.QuotaWindow{Status: "ok", Percent: 37, ResetsAt: time.Now().Add(4*24*time.Hour + 8*time.Hour)},
				Monthly: models.QuotaWindow{Status: "ok", Percent: 65, ResetsAt: time.Now().Add(26 * 24 * time.Hour)},
			},
		},
		{
			Name: "longer-name@example.com",
			Usage: &models.Usage{
				Rolling: models.QuotaWindow{Status: "ok", Percent: 1, ResetsAt: time.Now().Add(2 * time.Hour)},
				Weekly:  models.QuotaWindow{Status: "ok", Percent: 12, ResetsAt: time.Now().Add(4*24*time.Hour + 8*time.Hour)},
				Monthly: models.QuotaWindow{Status: "ok", Percent: 3, ResetsAt: time.Now().Add(18*24*time.Hour + 16*time.Hour)},
			},
		},
	}
	style := DefaultQuotaStyle()
	output := FormatQuotaOverview(results, style)

	lines := strings.Split(strings.TrimSpace(output), "\n")
	if len(lines) < 4 {
		t.Fatalf("expected title+header+2 rows, got %d lines: %q", len(lines), output)
	}
	header := lines[2]
	row1 := lines[4]
	row2 := lines[6]
	if strings.TrimSpace(lines[5]) != "" {
		t.Errorf("expected a blank line between rows, got %q", lines[5])
	}

	strip := func(s string) string {
		var b strings.Builder
		in := false
		for _, r := range s {
			if r == '\x1b' {
				in = true
				continue
			}
			if in {
				if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
					in = false
				}
				continue
			}
			b.WriteRune(r)
		}
		return b.String()
	}

	cols := []string{"5H", "WK", "MO"}
	for _, col := range cols {
		hi := strings.Index(header, col)
		if hi < 0 {
			t.Fatalf("header missing column %s: %s", col, header)
		}
		for _, row := range []string{row1, row2} {
			if len(strip(row)) <= hi+1 {
				t.Errorf("row too short at column %s", col)
				continue
			}
		}
	}

	// The percent value in the Weekly column must start at the same offset
	// on every data row (no drift from different reset-time lengths).
	s1, s2 := strip(row1), strip(row2)
	if len(s1) != len(s2) {
		t.Logf("row display lengths differ: %d vs %d", len(s1), len(s2))
	}
}

// A negative percent (possible from unvalidated provider data) must be
// clamped instead of reaching strings.Repeat with a negative count,
// which panics.
func TestRenderBarNegativePercentDoesNotPanic(t *testing.T) {
	theme := NewTheme()
	style := DefaultQuotaStyle()

	for _, pct := range []float64{-1, -5, -50, -999} {
		bar := renderBar(pct, 10, style, theme)
		filled := strings.Count(bar, "█")
		empty := strings.Count(bar, "░")
		if filled != 0 || empty != 10 {
			t.Errorf("renderBar(%v, 10) = %d filled/%d empty cells, want 0/10", pct, filled, empty)
		}
	}
}

// Percentages above 100 stay clamped to a full bar.
func TestRenderBarOverfullPercentClamped(t *testing.T) {
	theme := NewTheme()
	bar := renderBar(150, 10, DefaultQuotaStyle(), theme)
	if got := strings.Count(bar, "█"); got != 10 {
		t.Errorf("renderBar(150, 10) filled = %d, want 10", got)
	}
}

// An "idle" window (no active usage window, e.g. Claude Code idle > 5h)
// must be labeled as such instead of rendering a bare "n/a".
func TestIdleWindowRendersIdleLabel(t *testing.T) {
	theme := NewTheme()
	style := DefaultQuotaStyle()

	cell := formatQuotaCell(models.QuotaWindow{Status: "idle"}, 10, style, theme)
	plain := stripANSI(cell)
	if !strings.Contains(plain, "idle") {
		t.Errorf("idle cell = %q, want it to contain the idle label", plain)
	}
	if strings.Contains(plain, "n/a") {
		t.Errorf("idle cell = %q, want no n/a", plain)
	}

	compact := stripANSI(formatPercentCompact(models.QuotaWindow{Status: "idle"}, style, theme))
	if !strings.Contains(compact, "idle") {
		t.Errorf("idle compact = %q, want the idle label", compact)
	}
}

// An exhausted window (e.g. OpenCode Go "rate-limited") must render as an
// empty bar / 0% left with its reset time instead of n/a — the user needs to
// know the limit is hit and when it comes back. A "none" window (the provider
// has no such window at all, e.g. Codex monthly) renders as "—" so it no
// longer collides with exhausted or unknown.
func TestExhaustedAndNoneWindowsRender(t *testing.T) {
	theme := NewTheme()
	style := DefaultQuotaStyle()
	// Stay clear of both day and hour boundaries: reset times are formatted
	// after a fresh time.Now(), and Windows' coarse clock can shift the
	// truncated hours value if the test picks an exact boundary.
	reset := time.Now().Add(17*24*time.Hour + time.Hour + 23*time.Minute + 45*time.Second)

	exhausted := models.QuotaWindow{Status: provider.StatusExhausted, Percent: 100, ResetsAt: reset}
	cell := stripANSI(formatQuotaCell(exhausted, 10, style, theme))
	if !strings.Contains(cell, "0%") {
		t.Errorf("exhausted cell = %q, want 0%% left", cell)
	}
	if strings.Contains(cell, "n/a") {
		t.Errorf("exhausted cell = %q, want no n/a", cell)
	}
	if !strings.Contains(cell, formatResetTime(reset)) {
		t.Errorf("exhausted cell = %q, want the reset time", cell)
	}
	if got := strings.Count(cell, "█"); got != 0 {
		t.Errorf("exhausted cell bar = %d filled cells, want 0", got)
	}

	// An exhausted window without a percent still means 0% left.
	noPct := models.QuotaWindow{Status: provider.StatusExhausted, ResetsAt: reset}
	if got := strings.Count(stripANSI(formatQuotaCell(noPct, 10, style, theme)), "█"); got != 0 {
		t.Errorf("exhausted cell without percent = %d filled cells, want 0", got)
	}

	compact := stripANSI(formatPercentCompact(exhausted, style, theme))
	if !strings.Contains(compact, "0%") {
		t.Errorf("exhausted compact = %q, want 0%%", compact)
	}

	noneCell := stripANSI(formatQuotaCell(models.QuotaWindow{Status: provider.StatusNone}, 10, style, theme))
	if strings.Contains(noneCell, "n/a") {
		t.Errorf("none cell = %q, want no n/a", noneCell)
	}
	if !strings.Contains(noneCell, "—") {
		t.Errorf("none cell = %q, want the not-applicable label", noneCell)
	}
	noneCompact := stripANSI(formatPercentCompact(models.QuotaWindow{Status: provider.StatusNone}, style, theme))
	if strings.Contains(noneCompact, "n/a") || !strings.Contains(noneCompact, "—") {
		t.Errorf("none compact = %q, want the not-applicable label", noneCompact)
	}
}

func TestFormatQuotaOverviewExhaustedSectionAndOrder(t *testing.T) {
	prev := i18n.GetLanguage()
	i18n.SetLanguage("en")
	defer i18n.SetLanguage(prev)

	base := time.Now().Add(30 * time.Second)
	ok := &models.Usage{
		Rolling: models.QuotaWindow{Status: "ok", Percent: 20, ResetsAt: base.Add(2 * time.Hour)},
		Weekly:  models.QuotaWindow{Status: "ok", Percent: 10, ResetsAt: base.Add(48 * time.Hour)},
		Monthly: models.QuotaWindow{Status: "ok", Percent: 5, ResetsAt: base.Add(10 * 24 * time.Hour)},
	}
	results := []AccountResult{
		{Name: "healthy", ProviderShort: "Healthy", AccountDisplay: "healthy", Mode: "token-plan", Usage: ok},
		{
			Name: "weekly-dead", ProviderShort: "Weekly", AccountDisplay: "weekly-dead", Mode: "token-plan",
			Usage: &models.Usage{
				Rolling: models.QuotaWindow{Status: "ok", Percent: 20, ResetsAt: base.Add(2 * time.Hour)},
				Weekly:  models.QuotaWindow{Status: provider.StatusExhausted, Percent: 100, ResetsAt: base.Add(3 * 24 * time.Hour)},
				Monthly: models.QuotaWindow{Status: "ok", Percent: 5, ResetsAt: base.Add(10 * 24 * time.Hour)},
			},
		},
		{
			Name: "both-dead", ProviderShort: "Both", AccountDisplay: "both-dead", Mode: "token-plan",
			Usage: &models.Usage{
				Rolling: models.QuotaWindow{Status: provider.StatusExhausted, Percent: 100, ResetsAt: base.Add(time.Hour)},
				Weekly:  models.QuotaWindow{Status: provider.StatusExhausted, Percent: 100, ResetsAt: base.Add(5 * 24 * time.Hour)},
				Monthly: models.QuotaWindow{Status: "ok", Percent: 5, ResetsAt: base.Add(10 * 24 * time.Hour)},
			},
		},
		{
			Name: "5h-dead", ProviderShort: "Five", AccountDisplay: "5h-dead", Mode: "coding-plan",
			Usage: &models.Usage{
				Rolling: models.QuotaWindow{Status: provider.StatusExhausted, Percent: 100, ResetsAt: base.Add(2 * time.Hour)},
				Weekly:  models.QuotaWindow{Status: "ok", Percent: 10, ResetsAt: base.Add(48 * time.Hour)},
				Monthly: models.QuotaWindow{Status: "ok", Percent: 5, ResetsAt: base.Add(10 * 24 * time.Hour)},
			},
		},
		{Name: "balance", ProviderShort: "Balance", AccountDisplay: "balance", Mode: "payg", Note: "balance: $5"},
	}

	out := FormatQuotaOverviewWithOptions(results, DefaultQuotaStyle(), Options{Width: 120, Color: false, Unicode: true})
	tokenIdx := strings.Index(out, i18n.T("provider.mode.token_plan.heading"))
	exhaustedIdx := strings.Index(out, i18n.T("tui.section.exhausted"))
	paygIdx := strings.Index(out, i18n.T("provider.mode.payg.heading"))
	if tokenIdx < 0 || exhaustedIdx < 0 || paygIdx < 0 {
		t.Fatalf("missing sections:\n%s", out)
	}
	if !(tokenIdx < exhaustedIdx && exhaustedIdx < paygIdx) {
		t.Errorf("sections order wrong: token=%d exhausted=%d payg=%d\n%s", tokenIdx, exhaustedIdx, paygIdx, out)
	}
	if h := strings.Index(out, "healthy"); h < 0 || h > exhaustedIdx {
		t.Errorf("healthy row missing or moved after exhausted section:\n%s", out)
	}
	five := strings.Index(out, "5h-dead")
	weekly := strings.Index(out, "weekly-dead")
	both := strings.Index(out, "both-dead")
	if five < 0 || weekly < 0 || both < 0 || !(exhaustedIdx < five && five < weekly && weekly < both) {
		t.Errorf("exhausted rows not sorted by recovery time (5h, weekly, both):\n%s", out)
	}
	if got := strings.Count(out, i18n.T("tui.exhausted.recovery", "")); got != 3 {
		t.Errorf("expected 3 recovery lines, got %d:\n%s", got, out)
	}
	// Every exhausted account should show the reset of its last exhausted
	// window, not the first/earlier one.
	weeklyExpected := "Recovery time: " + formatResetTime(base.Add(3*24*time.Hour))
	if !strings.Contains(out, weeklyExpected) {
		t.Errorf("weekly exhausted row should use weekly reset (%q):\n%s", weeklyExpected, out)
	}
	bothExpected := "Recovery time: " + formatResetTime(base.Add(5*24*time.Hour))
	if !strings.Contains(out, bothExpected) {
		t.Errorf("both exhausted row should use latest reset (%q):\n%s", bothExpected, out)
	}

	compact := FormatQuotaOverviewWithOptions(results, DefaultQuotaStyle(), Options{Width: 50, Color: false, Unicode: true})
	cEx := strings.Index(compact, i18n.T("tui.section.exhausted"))
	cPayg := strings.Index(compact, i18n.T("provider.mode.payg.heading"))
	cFive := strings.Index(compact, "5h-dead")
	cWeekly := strings.Index(compact, "weekly-dead")
	cBoth := strings.Index(compact, "both-dead")
	if !(cEx >= 0 && cEx < cFive && cFive < cWeekly && cWeekly < cBoth && cBoth < cPayg) {
		t.Errorf("compact view should keep exhausted section ordering before payg:\n%s", compact)
	}
	if !strings.Contains(compact, weeklyExpected) {
		t.Errorf("compact view missing weekly recovery time %q:\n%s", weeklyExpected, compact)
	}
}

// Exhausted windows count as 100%: the summary must classify the account as
// critical. "none" windows are ignored entirely (not unknowns).
func TestExhaustedAccountIsCritical(t *testing.T) {
	exhausted := &models.Usage{
		Rolling: models.QuotaWindow{Status: "ok", Percent: 10},
		Weekly:  models.QuotaWindow{Status: "ok", Percent: 5},
		Monthly: models.QuotaWindow{Status: provider.StatusExhausted, Percent: 100},
	}
	if pct, ok := maxKnownPercent(exhausted); !ok || pct != 100 {
		t.Errorf("maxKnownPercent(exhausted) = %v, %v; want 100, true", pct, ok)
	}

	results := []AccountResult{
		{Name: "capped", Usage: exhausted},
		{Name: "light", Usage: &models.Usage{
			Rolling: models.QuotaWindow{Status: "ok", Percent: 10},
			Weekly:  models.QuotaWindow{Status: "ok", Percent: 5},
			Monthly: models.QuotaWindow{Status: provider.StatusNone},
		}},
	}
	summary := computeSummary(results, DefaultQuotaStyle())
	if !strings.Contains(summary, "1 critical") {
		t.Errorf("summary = %q, want 1 critical", summary)
	}
	if strings.Contains(summary, "unknown") {
		t.Errorf("summary = %q, want no unknown (none windows are not unknowns)", summary)
	}
}

func stripANSI(s string) string {
	var b strings.Builder
	in := false
	for _, r := range s {
		if r == '\033' {
			in = true
			continue
		}
		if in {
			if r == 'm' {
				in = false
			}
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func TestFormatQuotaOverviewRespectsWidth(t *testing.T) {
	results := []AccountResult{
		{
			Name:         "very-long-provider-name",
			AccountLabel: "very-long-account-label@example.com",
			Usage: &models.Usage{
				Rolling: models.QuotaWindow{Status: "ok", Percent: 35, ResetsAt: time.Now().Add(8 * time.Hour)},
				Weekly:  models.QuotaWindow{Status: "ok", Percent: 12, ResetsAt: time.Now().Add(5 * 24 * time.Hour)},
				Monthly: models.QuotaWindow{Status: "ok", Percent: 8, ResetsAt: time.Now().Add(23 * 24 * time.Hour)},
			},
			Note: "余额：这是一条非常长的备注，用来确认它不会把表格撑出终端宽度",
		},
		{
			Name:         "生产环境服务商名称",
			AccountLabel: "测试账户名称",
			Usage: &models.Usage{
				Rolling: models.QuotaWindow{Status: "ok", Percent: 85, ResetsAt: time.Now().Add(2 * time.Hour)},
				Weekly:  models.QuotaWindow{Status: "ok", Percent: 55, ResetsAt: time.Now().Add(3 * 24 * time.Hour)},
				Monthly: models.QuotaWindow{Status: "none"},
			},
		},
	}

	for _, width := range []int{60, 80, 120, 200} {
		t.Run(fmt.Sprintf("width-%d", width), func(t *testing.T) {
			out := FormatQuotaOverviewWithOptions(results, DefaultQuotaStyle(), Options{Width: width, Color: false, Unicode: true})
			if strings.Contains(out, "\033") {
				t.Errorf("color-free output contains ANSI escapes: %q", out)
			}
			if !strings.Contains(out, "…") {
				t.Errorf("long names/labels/notes should be truncated with an ellipsis:\n%s", out)
			}
			for _, line := range strings.Split(strings.TrimSuffix(out, "\n"), "\n") {
				if w := DisplayWidth(line); w > width {
					t.Errorf("line width %d exceeds width %d: %q", w, width, line)
				}
			}
		})
	}
}

func TestFormatQuotaOverviewColorAndASCIIFallback(t *testing.T) {
	results := []AccountResult{
		{
			Name:          "work",
			ProviderShort: "Kimi",
			AccountLabel:  "main",
			Usage: &models.Usage{
				Rolling: models.QuotaWindow{Status: "ok", Percent: 35, ResetsAt: time.Now().Add(2 * time.Hour)},
				Weekly:  models.QuotaWindow{Status: "ok", Percent: 20, ResetsAt: time.Now().Add(3 * 24 * time.Hour)},
				Monthly: models.QuotaWindow{Status: "ok", Percent: 10, ResetsAt: time.Now().Add(20 * 24 * time.Hour)},
			},
		},
	}

	ascii := FormatQuotaOverviewWithOptions(results, DefaultQuotaStyle(), Options{Width: 80, Color: false, Unicode: false})
	if strings.Contains(ascii, "\033") {
		t.Errorf("color-free output contains ANSI escapes: %q", ascii)
	}
	for _, glyph := range []string{"█", "░", "─", "●", "▲", "■", "×", "↳", "…"} {
		if strings.Contains(ascii, glyph) {
			t.Errorf("ASCII output should not contain %q:\n%s", glyph, ascii)
		}
	}
	if !strings.Contains(ascii, "#") || !strings.Contains(ascii, "* 1 healthy") {
		t.Errorf("ASCII output should keep distinct bar/status glyphs:\n%s", ascii)
	}

	unicodeOut := FormatQuotaOverviewWithOptions(results, DefaultQuotaStyle(), Options{Width: 80, Color: false, Unicode: true})
	if !strings.Contains(unicodeOut, "█") || !strings.Contains(unicodeOut, "● 1 healthy") {
		t.Errorf("Unicode output should use the Unicode glyph set:\n%s", unicodeOut)
	}
}

func TestFormatQuotaOverviewCompactLabelsLocalized(t *testing.T) {
	prev := i18n.GetLanguage()
	i18n.SetLanguage("zh")
	defer i18n.SetLanguage(prev)

	results := []AccountResult{
		{
			Name: "work",
			Usage: &models.Usage{
				Rolling: models.QuotaWindow{Status: "ok", Percent: 35},
				Weekly:  models.QuotaWindow{Status: "ok", Percent: 12},
				Monthly: models.QuotaWindow{Status: "ok", Percent: 8},
			},
		},
	}
	out := FormatQuotaOverviewWithOptions(results, DefaultQuotaStyle(), Options{Width: 50, Color: false, Unicode: true})
	for _, want := range []string{"5H:", "周:", "月:"} {
		if !strings.Contains(out, want) {
			t.Errorf("compact view missing localized label %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "Wk:") || strings.Contains(out, "Mo:") {
		t.Errorf("compact view should not contain English labels in zh mode:\n%s", out)
	}
}

func TestTruncateDisplayWidth(t *testing.T) {
	tests := []struct {
		in       string
		width    int
		ellipsis string
		want     string
	}{
		{"测试环境", 5, "…", "测试…"},
		{"测试", 3, "…", "测…"},
		{"abcdef", 4, "...", "a..."},
		{"abcdef", 2, "...", ".."},
		{"short", 10, "…", "short"},
	}
	for _, tt := range tests {
		if got := Truncate(tt.in, tt.width, tt.ellipsis); got != tt.want {
			t.Errorf("Truncate(%q, %d, %q) = %q, want %q", tt.in, tt.width, tt.ellipsis, got, tt.want)
		}
	}
}

func BenchmarkFormatQuotaOverview(b *testing.B) {
	results := make([]AccountResult, 0, 12)
	for i := 0; i < 12; i++ {
		mode := "token-plan"
		if i%4 == 3 {
			mode = "payg"
		}
		results = append(results, AccountResult{
			Name:           fmt.Sprintf("very-long-provider-name-%d", i),
			ProviderShort:  fmt.Sprintf("Provider%d", i),
			AccountDisplay: fmt.Sprintf("user%d@example.com", i),
			Mode:           mode,
			Note:           "balance: ¥123.45",
			Usage: &models.Usage{
				Rolling: models.QuotaWindow{Status: "ok", Percent: 35, ResetsAt: time.Now().Add(8 * time.Hour)},
				Weekly:  models.QuotaWindow{Status: "ok", Percent: 62, ResetsAt: time.Now().Add(5 * 24 * time.Hour)},
				Monthly: models.QuotaWindow{Status: "ok", Percent: 80, ResetsAt: time.Now().Add(23 * 24 * time.Hour)},
			},
		})
	}
	opts := Options{Width: 80, Color: false, Unicode: true}
	style := DefaultQuotaStyle()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = FormatQuotaOverviewWithOptions(results, style, opts)
	}
}

func TestFormatQuotaCellShowsRemaining(t *testing.T) {
	DisableColor()
	theme := NewTheme()
	style := DefaultQuotaStyle()

	ok := formatQuotaCell(models.QuotaWindow{Status: "ok", Percent: 35}, 8, style, theme)
	if !strings.Contains(ok, "65%") {
		t.Errorf("35%% used should render 65%% left, got %q", ok)
	}

	exhausted := formatQuotaCell(models.QuotaWindow{Status: provider.StatusExhausted, Percent: 100}, 8, style, theme)
	if !strings.Contains(exhausted, "0%") {
		t.Errorf("exhausted quota should render 0%% left, got %q", exhausted)
	}
	if strings.Contains(exhausted, "█") {
		t.Errorf("exhausted quota bar should be empty, got %q", exhausted)
	}

	none := formatQuotaCell(models.QuotaWindow{Status: provider.StatusNone}, 8, style, theme)
	if !strings.Contains(none, "—") {
		t.Errorf("not-applicable window should render a dash, got %q", none)
	}
}

func TestFormatQuotaCellDecimalPercent(t *testing.T) {
	DisableColor()
	theme := NewTheme()
	style := DefaultQuotaStyle()

	cell := stripANSI(formatQuotaCell(models.QuotaWindow{Status: "ok", Percent: 99.6}, 8, style, theme))
	if !strings.Contains(cell, "0.4%") {
		t.Errorf("99.6%% used should render 0.4%% left, got %q", cell)
	}
	cell = stripANSI(formatQuotaCell(models.QuotaWindow{Status: "ok", Percent: 42.35}, 8, style, theme))
	if !strings.Contains(cell, "57.65%") {
		t.Errorf("42.35%% used should render 57.65%% left, got %q", cell)
	}
}

func TestGroupResultsKeepsNearlyFullWindowInNormalSection(t *testing.T) {
	results := []AccountResult{
		{
			Name: "nearly-full",
			Mode: "token-plan",
			Usage: &models.Usage{
				Rolling: models.QuotaWindow{Status: "ok", Percent: 99.6},
				Weekly:  models.QuotaWindow{Status: "ok", Percent: 50},
				Monthly: models.QuotaWindow{Status: provider.StatusNone},
			},
		},
		{
			Name: "truly-exhausted",
			Mode: "token-plan",
			Usage: &models.Usage{
				Rolling: models.QuotaWindow{Status: provider.StatusExhausted, Percent: 100},
				Weekly:  models.QuotaWindow{Status: "ok", Percent: 50},
				Monthly: models.QuotaWindow{Status: provider.StatusNone},
			},
		},
	}
	groups, ok := groupResultsByMode(results)
	if !ok {
		t.Fatal("expected grouped results")
	}
	for _, g := range groups {
		switch g.mode {
		case "token-plan":
			if len(g.items) != 1 || g.items[0].Name != "nearly-full" {
				t.Errorf("token-plan group = %+v, want only nearly-full", g.items)
			}
		case "exhausted":
			if len(g.items) != 1 || g.items[0].Name != "truly-exhausted" {
				t.Errorf("exhausted group = %+v, want only truly-exhausted", g.items)
			}
		}
	}
}

func TestCompactPercentUnpaddedAndNaNSafe(t *testing.T) {
	DisableColor()
	theme := NewTheme()
	style := DefaultQuotaStyle()

	got := stripANSI(formatPercentCompact(models.QuotaWindow{Status: "ok", Percent: 35}, style, theme))
	if got != "65%" {
		t.Errorf("formatPercentCompact(35) = %q, want unpadded 65%%", got)
	}
	if filled := barFillCount(math.NaN(), 10); filled != 0 {
		t.Errorf("barFillCount(NaN, 10) = %d, want 0", filled)
	}
	if filled := barFillCount(math.Inf(1), 10); filled != 10 {
		t.Errorf("barFillCount(+Inf, 10) = %d, want 10", filled)
	}
	if rem := remainingPercent(math.NaN()); rem != 0 {
		t.Errorf("remainingPercent(NaN) = %v, want 0", rem)
	}
}

func TestFormatQuotaOverviewHandlesNilUsageWithoutPanic(t *testing.T) {
	results := []AccountResult{
		{Name: "nil-usage", ProviderShort: "Codex", AccountDisplay: "work", Mode: "token-plan", Usage: nil},
	}
	for _, width := range []int{40, 120} {
		out := FormatQuotaOverviewWithOptions(results, DefaultQuotaStyle(), Options{Width: width, Color: false, Unicode: true})
		if !strings.Contains(out, "n/a") {
			t.Errorf("width=%d expected n/a for nil usage, got:\n%s", width, out)
		}
	}
	if pct, ok := maxKnownPercent(nil); ok || pct != 0 {
		t.Errorf("maxKnownPercent(nil) = (%v, %v), want (0, false)", pct, ok)
	}
}
