// Package tui renders terminal output: quota tables, theming and legends.
package tui

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/emmmdty/token-usage/internal/i18n"
	"github.com/emmmdty/token-usage/internal/models"
	"github.com/emmmdty/token-usage/internal/provider"
	"github.com/mattn/go-runewidth"
)

type AccountResult struct {
	Name string
	// ProviderCode is the fallback column code for exceptionally long
	// custom names ("VE-C"); empty means the short display name is shown.
	ProviderCode string
	// ProviderDisplay is the qualified provider name ("Kimi · Token Plan").
	ProviderDisplay string
	// ProviderShort is the table name ("Kimi", "MiniMax (China)"). Mode is
	// carried separately so results can be grouped under section headings.
	ProviderShort string
	// Mode is "token-plan", "payg", or "other".
	Mode string
	// AccountDisplay is the masked identity shown in the table.
	AccountDisplay string
	// AccountLabel is the plain account name; the account column shows
	// Usage.Account (provider-readable identity) when available.
	AccountLabel string
	Usage        *models.Usage
	Error        string
	Note         string
}

// providerCell returns what the provider column shows: the fallback code
// when a custom name is too long, else the short vendor name.
func providerCell(r AccountResult) string {
	if r.ProviderCode != "" {
		return r.ProviderCode
	}
	if r.ProviderShort != "" {
		return r.ProviderShort
	}
	if r.ProviderDisplay != "" {
		return r.ProviderDisplay
	}
	return r.Name
}

type QuotaStyle struct {
	WarningThreshold int
	DangerThreshold  int
}

func DefaultQuotaStyle() QuotaStyle {
	return QuotaStyle{
		WarningThreshold: 50,
		DangerThreshold:  80,
	}
}

func FormatQuotaOverview(results []AccountResult, style QuotaStyle) string {
	theme := NewTheme()
	width := GetTerminalWidth()

	if len(results) == 0 {
		return theme.Muted.Render("  " + i18n.T("tui.empty") + "\n")
	}

	if width < 60 {
		return formatCompact(results, style, theme)
	}
	return formatTable(results, style, theme, width)
}

func formatTable(results []AccountResult, style QuotaStyle, theme Theme, width int) string {
	var b strings.Builder

	codeW := computeCodeWidth(results)
	acctW := computeAccountWidth(results)

	usable := width - 2
	if usable < 40 {
		usable = 40
	}

	// Row anatomy: indent(2) code(codeW) gap(2) account(acctW)
	// gap(2) col gap(2) col gap(2) col.
	fixedTotal := 2 + codeW + 2 + acctW + 2 + 2 + 2
	availCols := usable - fixedTotal
	if availCols < 0 {
		availCols = 0
	}
	colWidth := availCols / 3
	if colWidth < 8 {
		colWidth = 8
	}

	// cell = bar + " " + pct("%3d%%"=4) + " " + reset(7 fixed)
	// so barWidth = colWidth - (1+4+1+7) = colWidth - 13
	barWidth := colWidth - 13
	if barWidth < 0 {
		barWidth = 0
	}

	b.WriteString(theme.Title.Render("  "+i18n.T("tui.title")+"  ") + theme.Muted.Render(i18n.T("tui.refreshed", time.Now().Format("15:04:05"))) + "\n\n")

	// 表头与内容对齐：所有列标签与数据列同宽且左对齐。
	header := "  " +
		lipgloss.PlaceHorizontal(codeW, lipgloss.Left, theme.Header.Render(i18n.T("tui.header.provider"))) +
		"  " +
		lipgloss.PlaceHorizontal(acctW, lipgloss.Left, theme.Header.Render(i18n.T("tui.header.account"))) +
		"  " +
		lipgloss.PlaceHorizontal(colWidth, lipgloss.Left, theme.Header.Render(i18n.T("tui.header.5h"))) +
		"  " +
		lipgloss.PlaceHorizontal(colWidth, lipgloss.Left, theme.Header.Render(i18n.T("tui.header.weekly"))) +
		"  " +
		lipgloss.PlaceHorizontal(colWidth, lipgloss.Left, theme.Header.Render(i18n.T("tui.header.monthly"))) +
		"\n"
	sepLen := 2 + codeW + 2 + acctW + 2 + 3*colWidth + 2
	if sepLen > usable {
		sepLen = usable
	}

	groups, showGroups := groupResultsByMode(results)
	wroteTokenHeader := false
	for gi, group := range groups {
		if showGroups {
			if gi > 0 {
				b.WriteString("\n")
			}
			b.WriteString("  " + theme.Header.Render(group.label) + "\n")
		}
		if group.mode == "payg" {
			b.WriteString(paygHeader(codeW, acctW, sepLen, theme))
			for _, result := range group.items {
				b.WriteString(formatPaygRow(result, codeW, acctW, theme))
			}
			// A following unknown-mode group must not inherit the balance
			// header; let the next group print a fresh quota header.
			wroteTokenHeader = false
			continue
		}
		if !wroteTokenHeader {
			b.WriteString(header)
			b.WriteString("  " + theme.Border.Render(strings.Repeat("─", sepLen)) + "\n")
			wroteTokenHeader = true
		}
		for _, result := range group.items {
			if result.Error != "" {
				b.WriteString(formatErrorRow(result, codeW, acctW, theme))
			} else {
				b.WriteString(formatQuotaRow(result, codeW, acctW, colWidth, barWidth, style, theme))
			}
		}
	}

	// 图例：提供商代码 -> 完整名称。
	for _, line := range legendLines(results) {
		b.WriteString("  " + theme.Muted.Render(line) + "\n")
	}

	b.WriteString("\n")
	summary := computeSummary(results, style)
	b.WriteString("  " + theme.Muted.Render(summary) + "\n")

	b.WriteString("\n  " + theme.Success.Render("●") + theme.Muted.Render(" "+i18n.T("tui.legend.healthy")+"  ") +
		theme.Warning.Render("▲") + theme.Muted.Render(" "+i18n.T("tui.legend.warning")+"  ") +
		theme.Danger.Render("●") + theme.Muted.Render(" "+i18n.T("tui.legend.critical")) + "\n")

	return b.String()
}

// accountCell returns what the account column shows: the real identity the
// provider could read at query time, else the plain account label, else
// the full row name.
func accountCell(r AccountResult) string {
	if r.AccountDisplay != "" {
		return r.AccountDisplay
	}
	if r.AccountLabel != "" {
		return r.AccountLabel
	}
	if r.Usage != nil && r.Usage.Account != "" {
		return r.Usage.Account
	}
	return r.Name
}

// legendLines maps the codes used in the table back to full provider names
// ("VE-C / VE-C2 = Volcano Engine (Coding Plan)"). Providers shown under
// their own (short) name get no legend entry.
func legendLines(results []AccountResult) []string {
	codesByBase := map[string][]string{}
	var order []string
	for _, r := range results {
		if r.ProviderCode == "" {
			continue
		}
		base := r.ProviderDisplay
		if base == "" {
			base = r.Name
			if idx := strings.Index(base, " · "); idx >= 0 {
				base = base[:idx]
			}
		}
		if r.ProviderCode == base {
			continue
		}
		if _, ok := codesByBase[base]; !ok {
			order = append(order, base)
		}
		codes := codesByBase[base]
		if len(codes) == 0 || codes[len(codes)-1] != r.ProviderCode {
			codesByBase[base] = append(codes, r.ProviderCode)
		}
	}
	lines := make([]string, 0, len(order))
	for _, base := range order {
		lines = append(lines, fmt.Sprintf("%s = %s", strings.Join(codesByBase[base], " / "), base))
	}
	return lines
}

func computeCodeWidth(results []AccountResult) int {
	w := runewidth.StringWidth(i18n.T("tui.header.provider"))
	for _, r := range results {
		if cw := runewidth.StringWidth(providerCell(r)); cw > w {
			w = cw
		}
	}
	return w + 2
}

func computeAccountWidth(results []AccountResult) int {
	w := runewidth.StringWidth(i18n.T("tui.header.account"))
	for _, r := range results {
		if aw := runewidth.StringWidth(accountCell(r)); aw > w {
			w = aw
		}
	}
	return w + 2
}

// resultGroup is one visual section of the quota table.
type resultGroup struct {
	mode  string
	label string
	items []AccountResult
}

// groupResultsByMode splits rows into Coding Plan / Token Plan / pay-as-you-go
// / other sections. When callers do not supply mode metadata (unit tests, old JSON),
// the original flat table is kept.
func groupResultsByMode(results []AccountResult) ([]resultGroup, bool) {
	hasMode := false
	for _, r := range results {
		if r.Mode != "" {
			hasMode = true
			break
		}
	}
	if !hasMode {
		return []resultGroup{{items: results}}, false
	}

	byMode := map[string][]AccountResult{}
	for _, r := range results {
		mode := r.Mode
		if mode == "" {
			mode = "other"
		}
		byMode[mode] = append(byMode[mode], r)
	}
	order := []string{"coding-plan", "token-plan", "payg", "other"}
	groups := make([]resultGroup, 0, len(order))
	seen := map[string]bool{}
	for _, mode := range order {
		items := byMode[mode]
		if len(items) == 0 {
			continue
		}
		seen[mode] = true
		groups = append(groups, resultGroup{mode: mode, label: modeHeading(mode), items: items})
	}
	// Keep unknown modes (old JSON, future providers) visible instead of
	// silently dropping rows.
	var extra []string
	for mode := range byMode {
		if !seen[mode] {
			extra = append(extra, mode)
		}
	}
	sort.Strings(extra)
	for _, mode := range extra {
		groups = append(groups, resultGroup{mode: mode, label: mode, items: byMode[mode]})
	}
	return groups, true
}

func modeHeading(mode string) string {
	switch mode {
	case "coding-plan":
		return i18n.T("provider.mode.coding_plan.heading")
	case "token-plan":
		return i18n.T("provider.mode.token_plan.heading")
	case "payg":
		return i18n.T("provider.mode.payg.heading")
	default:
		return i18n.T("provider.mode.other.heading")
	}
}

func formatCompact(results []AccountResult, style QuotaStyle, theme Theme) string {
	var b strings.Builder
	b.WriteString("  " + i18n.T("tui.compact.title") + "\n")

	groups, showGroups := groupResultsByMode(results)
	for _, group := range groups {
		b.WriteString("\n")
		if showGroups {
			b.WriteString("  " + theme.Header.Render(group.label) + "\n\n")
		}
		for _, result := range group.items {
			if group.mode == "payg" {
				if result.Error != "" {
					b.WriteString(fmt.Sprintf("  %s  %s\n", theme.Bold.Render(result.Name), theme.Error.Render(i18n.T("tui.error"))))
					b.WriteString(fmt.Sprintf("    %s\n", theme.Muted.Render(truncateError(result.Error, 40))))
				} else {
					b.WriteString(fmt.Sprintf("  %s\n", theme.Bold.Render(result.Name)))
					balance := balanceText(result.Note)
					if balance == "" {
						balance = "n/a"
					}
					b.WriteString(fmt.Sprintf("    %s: %s\n", i18n.T("tui.label.balance"), theme.Muted.Render(truncateError(balance, 60))))
				}
				continue
			}
			if result.Error != "" {
				b.WriteString(fmt.Sprintf("  %s  %s\n", theme.Bold.Render(result.Name), theme.Error.Render(i18n.T("tui.error"))))
				b.WriteString(fmt.Sprintf("    %s\n", theme.Muted.Render(truncateError(result.Error, 40))))
			} else {
				b.WriteString(fmt.Sprintf("  %s\n", theme.Bold.Render(result.Name)))
				b.WriteString(fmt.Sprintf("    5H: %s  W: %s  M: %s\n",
					formatPercentCompact(result.Usage.Rolling, style, theme),
					formatPercentCompact(result.Usage.Weekly, style, theme),
					formatPercentCompact(result.Usage.Monthly, style, theme)))
				if result.Note != "" {
					b.WriteString(fmt.Sprintf("    %s\n", theme.Muted.Render(truncateError(result.Note, 60))))
				}
			}
		}
	}

	summary := computeSummary(results, style)
	b.WriteString("\n  " + theme.Muted.Render(summary) + "\n")
	return b.String()
}

func formatPercentCompact(window models.QuotaWindow, style QuotaStyle, theme Theme) string {
	if window.Status == provider.StatusExhausted {
		return theme.Danger.Render("0%")
	}
	if window.Status == "idle" {
		return theme.Muted.Render(i18n.T("tui.idle"))
	}
	if window.Status == provider.StatusNone {
		return theme.Muted.Render(i18n.T("tui.none"))
	}
	if window.Status != "ok" {
		return theme.Muted.Render("n/a")
	}
	return formatRemainingPercent(window.Percent, style, theme)
}

func formatErrorRow(result AccountResult, codeW, acctW int, theme Theme) string {
	code := providerCell(result)
	name := theme.Bold.Render(padRight(code, codeW) + "  " + padRight(accountCell(result), acctW))
	errText := theme.Error.Render("✗ " + truncateError(result.Error, 50))
	return fmt.Sprintf("  %s  %s\n", name, errText)
}

func paygHeader(codeW, acctW, sepLen int, theme Theme) string {
	header := "  " +
		lipgloss.PlaceHorizontal(codeW, lipgloss.Left, theme.Header.Render(i18n.T("tui.header.provider"))) +
		"  " +
		lipgloss.PlaceHorizontal(acctW, lipgloss.Left, theme.Header.Render(i18n.T("tui.header.account"))) +
		"  " +
		theme.Header.Render(i18n.T("tui.header.balance")) + "\n"
	return header + "  " + theme.Border.Render(strings.Repeat("─", sepLen)) + "\n"
}

func formatPaygRow(result AccountResult, codeW, acctW int, theme Theme) string {
	name := theme.Bold.Render(padRight(providerCell(result), codeW) + "  " + padRight(accountCell(result), acctW))
	if result.Error != "" {
		return fmt.Sprintf("  %s  %s\n", name, theme.Error.Render("✗ "+truncateError(result.Error, 60)))
	}
	balance := balanceText(result.Note)
	if balance == "" {
		balance = "n/a"
	}
	return fmt.Sprintf("  %s  %s\n", name, theme.Account.Render(balance))
}

// balanceText removes the redundant label when the value already sits under
// a BALANCE/余额 column.
func balanceText(note string) string {
	note = strings.TrimSpace(note)
	for _, prefix := range []string{"余额：", "余额: ", "balance: ", "Balance: ", "额度：", "额度: "} {
		note = strings.TrimPrefix(note, prefix)
	}
	return note
}

func formatQuotaRow(result AccountResult, codeW, acctW, colWidth, barWidth int, style QuotaStyle, theme Theme) string {
	codeCol := theme.Account.Render(padRight(providerCell(result), codeW))
	acctCol := theme.Bold.Render(padRight(accountCell(result), acctW))
	rolling := formatQuotaCell(result.Usage.Rolling, barWidth, style, theme)
	weekly := formatQuotaCell(result.Usage.Weekly, barWidth, style, theme)
	monthly := formatQuotaCell(result.Usage.Monthly, barWidth, style, theme)

	row := "  " + codeCol + "  " + acctCol + "  " +
		lipgloss.PlaceHorizontal(colWidth, lipgloss.Left, rolling) +
		"  " +
		lipgloss.PlaceHorizontal(colWidth, lipgloss.Left, weekly) +
		"  " +
		lipgloss.PlaceHorizontal(colWidth, lipgloss.Left, monthly)

	if result.Note != "" {
		row += "\n" + theme.Muted.Render(fmt.Sprintf("    ↳ %s", result.Note))
	}
	return row + "\n"
}

// formatQuotaCell renders the quota that is LEFT. "none" marks a window the
// provider does not have at all (e.g. Codex monthly), "idle" means no active
// usage window right now, and everything else (unknown placeholders, empty
// status) falls back to n/a. Exhausted windows show 0% with an empty bar.
func formatQuotaCell(window models.QuotaWindow, barWidth int, style QuotaStyle, theme Theme) string {
	if window.Status == provider.StatusExhausted {
		bar := renderBar(0, barWidth, style, theme)
		pctStr := theme.Danger.Render(fmt.Sprintf("%3d%%", 0))
		reset := theme.Muted.Render(" " + formatResetTimeFixed(window.ResetsAt))
		return bar + " " + pctStr + reset
	}
	if window.Status == provider.StatusNone {
		return theme.Muted.Render(padRight("  "+i18n.T("tui.none"), barWidth+13))
	}
	if window.Status == "idle" {
		return theme.Muted.Render(padRight("  "+i18n.T("tui.idle"), barWidth+13))
	}
	if window.Status != "ok" {
		return theme.Muted.Render(padRight("n/a", barWidth+13))
	}
	remaining := remainingPercent(window.Percent)
	bar := renderBar(remaining, barWidth, style, theme)
	pct := formatRemainingPercent(window.Percent, style, theme)
	reset := theme.Muted.Render(" " + formatResetTimeFixed(window.ResetsAt))
	return bar + " " + pct + reset
}

// formatResetTimeFixed returns the reset time padded to a fixed display
// width so pct columns stay aligned across rows.
func formatResetTimeFixed(resetsAt time.Time) string {
	return padRight(formatResetTime(resetsAt), 7)
}

// renderBar fills the bar with the remaining percentage. Color still
// follows consumed usage, so a nearly empty bar is red and a full one is
// green.
func renderBar(remaining, width int, style QuotaStyle, theme Theme) string {
	filled := (remaining * width) / 100
	// Provider data is unvalidated; clamp on both sides so a negative or
	// oversized percent can never reach strings.Repeat with a bad count.
	if filled > width {
		filled = width
	}
	if filled < 0 {
		filled = 0
	}
	empty := width - filled

	used := 100 - remaining
	barStyle := theme.Success
	switch {
	case used >= style.DangerThreshold:
		barStyle = theme.Danger
	case used >= style.WarningThreshold:
		barStyle = theme.Warning
	}

	filledStr := strings.Repeat("█", filled)
	emptyStr := strings.Repeat("░", empty)

	return barStyle.Render(filledStr) + theme.BarEmpty.Render(emptyStr)
}

func remainingPercent(used int) int {
	if used < 0 {
		return 100
	}
	if used > 100 {
		return 0
	}
	return 100 - used
}

func formatRemainingPercent(used int, style QuotaStyle, theme Theme) string {
	s := fmt.Sprintf("%3d%%", remainingPercent(used))
	switch {
	case used >= style.DangerThreshold:
		return theme.Danger.Render(s)
	case used >= style.WarningThreshold:
		return theme.Warning.Render(s)
	default:
		return theme.Success.Render(s)
	}
}

func formatResetTime(resetsAt time.Time) string {
	// 零值时间表示 API 没有返回该窗口的重置时间（如 Claude/Codex 没有 monthly 限制，
	// 或 5h 字段缺失）。显示 "n/a" 而不是误导性的 "expired"。
	if resetsAt.IsZero() {
		return "n/a"
	}
	duration := time.Until(resetsAt)
	if duration < 0 {
		return "expired"
	}

	days := int(duration.Hours() / 24)
	hours := int(duration.Hours()) % 24
	minutes := int(duration.Minutes()) % 60

	if days > 0 {
		return fmt.Sprintf("%dd%dh", days, hours)
	}
	if hours > 0 {
		return fmt.Sprintf("%dh%dm", hours, minutes)
	}
	if minutes == 0 {
		return "<1m"
	}
	return fmt.Sprintf("%dm", minutes)
}

func padRight(s string, width int) string {
	sw := runewidth.StringWidth(s)
	if sw >= width {
		return s
	}
	return s + strings.Repeat(" ", width-sw)
}

func computeSummary(results []AccountResult, style QuotaStyle) string {
	total := len(results)
	healthy := 0
	warnings := 0
	criticals := 0
	errors := 0
	unknowns := 0
	payg := 0
	for _, r := range results {
		if r.Error != "" {
			errors++
			continue
		}
		if r.Mode == "payg" {
			payg++
			continue
		}
		maxPercent, hasData := maxKnownPercent(r.Usage)
		if !hasData {
			unknowns++
			continue
		}
		if maxPercent >= style.DangerThreshold {
			criticals++
		} else if maxPercent >= style.WarningThreshold {
			warnings++
		} else {
			healthy++
		}
	}

	parts := []string{}
	if healthy > 0 {
		parts = append(parts, i18n.T("tui.summary.healthy", healthy))
	}
	if warnings > 0 {
		parts = append(parts, i18n.T("tui.summary.warning", warnings))
	}
	if criticals > 0 {
		parts = append(parts, i18n.T("tui.summary.critical", criticals))
	}
	if payg > 0 {
		parts = append(parts, i18n.T("tui.summary.payg", payg))
	}
	if unknowns > 0 {
		parts = append(parts, i18n.T("tui.summary.unknown", unknowns))
	}
	if errors > 0 {
		parts = append(parts, i18n.T("tui.summary.error", errors))
	}

	noun := i18n.T("tui.summary.accounts", total)
	if total == 1 {
		noun = i18n.T("tui.summary.account", total)
	}
	return fmt.Sprintf("%s  %s", noun, strings.Join(parts, "  "))
}

// maxKnownPercent returns the highest percentage across windows that carry
// real data. Exhausted windows always count as (at least) 100% so an
// exhausted account classifies as critical. Other windows with status != "ok"
// (none/idle/unknown) are ignored; hasData is false when no window resolved.
func maxKnownPercent(u *models.Usage) (int, bool) {
	maxPercent := 0
	hasData := false
	for _, w := range []models.QuotaWindow{u.Rolling, u.Weekly, u.Monthly} {
		if w.Status == provider.StatusExhausted {
			hasData = true
			if w.Percent > maxPercent {
				maxPercent = w.Percent
			}
			if maxPercent < 100 {
				maxPercent = 100
			}
			continue
		}
		if w.Status != "ok" {
			continue
		}
		hasData = true
		if w.Percent > maxPercent {
			maxPercent = w.Percent
		}
	}
	return maxPercent, hasData
}

func truncateError(s string, maxLen int) string {
	w := runewidth.StringWidth(s)
	if w <= maxLen {
		return s
	}
	truncated := ""
	current := 0
	for _, r := range s {
		rw := runewidth.RuneWidth(r)
		if current+rw+1 > maxLen {
			truncated += "…"
			break
		}
		truncated += string(r)
		current += rw
	}
	return truncated
}
