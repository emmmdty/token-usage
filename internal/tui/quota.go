// Package tui renders terminal output: quota tables, theming and legends.
package tui

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/emmmdty/token-usage/internal/display"
	"github.com/emmmdty/token-usage/internal/i18n"
	"github.com/emmmdty/token-usage/internal/models"
	"github.com/emmmdty/token-usage/internal/provider"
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

const (
	// percentTextWidth holds values such as "100%", "99.64%" and "<0.01%".
	percentTextWidth = 6
	// cell overhead = bar + " " + pct(6 wide) [+ " " + reset(7 wide)]
	quotaCellPctOverhead  = 1 + percentTextWidth
	quotaCellFullOverhead = quotaCellPctOverhead + 1 + 7
	minBarWidth           = 3
	minTableColWidth      = quotaCellPctOverhead + minBarWidth
	// Row = indent(2) + code + gap(2) + account + gap(2) + 3 columns with
	// two 2-space gaps between them = 10 fixed columns plus content.
	tableFixedColumns = 10
)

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
	return FormatQuotaOverviewWithOptions(results, style, CurrentOptions())
}

// FormatQuotaOverviewWithOptions renders with explicit capabilities so
// tests and alternate writers can pin width and glyph support.
func FormatQuotaOverviewWithOptions(results []AccountResult, style QuotaStyle, opts Options) string {
	theme := ThemeFor(opts)
	width := opts.Width
	if width <= 0 {
		width = 80
	}

	if len(results) == 0 {
		return theme.Muted.Render("  " + i18n.T("tui.empty") + "\n")
	}

	if width < 60 {
		return formatCompact(results, style, theme, width)
	}
	layout, ok := newTableLayout(results, width)
	if !ok {
		return formatCompact(results, style, theme, width)
	}
	return formatTable(results, style, theme, layout)
}

// tableLayout is the resolved column geometry for one render.
type tableLayout struct {
	width     int
	codeW     int
	acctW     int
	colWidth  int
	barWidth  int
	showReset bool
}

func (l tableLayout) rowWidth() int {
	return tableFixedColumns + l.codeW + l.acctW + 3*l.colWidth
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// newTableLayout caps name columns so long emails/labels cannot squeeze the
// quota columns to zero. Returns false when the table cannot fit cleanly.
func newTableLayout(results []AccountResult, width int) (tableLayout, bool) {
	codeMax := clampInt(width/6, 10, 18)
	acctMax := clampInt(width/5, 12, 24)
	codeW := computeCodeWidth(results)
	if codeW > codeMax {
		codeW = codeMax
	}
	acctW := computeAccountWidth(results)
	if acctW > acctMax {
		acctW = acctMax
	}

	availCols := width - (tableFixedColumns + codeW + acctW)
	if availCols < 3*minTableColWidth {
		return tableLayout{}, false
	}
	colWidth := availCols / 3

	layout := tableLayout{
		width:    width,
		codeW:    codeW,
		acctW:    acctW,
		colWidth: colWidth,
	}
	switch {
	case colWidth >= quotaCellFullOverhead+minBarWidth:
		layout.showReset = true
		layout.barWidth = colWidth - quotaCellFullOverhead
	case colWidth >= quotaCellPctOverhead+minBarWidth:
		layout.barWidth = colWidth - quotaCellPctOverhead
	default:
		return tableLayout{}, false
	}
	return layout, true
}

func formatTable(results []AccountResult, style QuotaStyle, theme Theme, layout tableLayout) string {
	var b strings.Builder

	b.WriteString(theme.Title.Render("  "+i18n.T("tui.title")) + theme.Muted.Render("  ·  "+i18n.T("tui.refreshed", time.Now().Format("15:04:05"))) + "\n\n")

	header := "  " +
		theme.Header.Render(PadRight(i18n.T("tui.header.provider"), layout.codeW)) + "  " +
		theme.Header.Render(PadRight(i18n.T("tui.header.account"), layout.acctW)) + "  " +
		theme.Header.Render(PadRight(i18n.T("tui.header.5h"), layout.colWidth)) + "  " +
		theme.Header.Render(PadRight(i18n.T("tui.header.weekly"), layout.colWidth)) + "  " +
		theme.Header.Render(PadRight(i18n.T("tui.header.monthly"), layout.colWidth)) + "\n"
	sepLen := layout.rowWidth() - 2
	if sepLen < 0 {
		sepLen = 0
	}
	separator := "  " + theme.Border.Render(strings.Repeat(theme.Glyphs.Rule, sepLen)) + "\n"

	groups, showGroups := groupResultsByMode(results)
	wroteTokenHeader := false
	for gi, group := range groups {
		if showGroups {
			if gi > 0 {
				b.WriteString("\n")
			}
			b.WriteString("  " + theme.Section.Render(Truncate(group.label, layout.width-2, theme.Glyphs.Ellipsis)) + "\n")
		}
		if group.mode == "payg" {
			b.WriteString(paygHeader(layout, theme))
			for i, result := range group.items {
				if i > 0 {
					b.WriteString("\n")
				}
				b.WriteString(formatPaygRow(result, layout, theme))
			}
			// A following unknown-mode group must not inherit the balance
			// header; let the next group print a fresh quota header.
			wroteTokenHeader = false
			continue
		}
		if !wroteTokenHeader {
			b.WriteString(header)
			b.WriteString(separator)
			wroteTokenHeader = true
		}
		for i, result := range group.items {
			if i > 0 {
				b.WriteString("\n")
			}
			if group.exhausted {
				b.WriteString(formatExhaustedQuotaRow(result, layout, theme))
			} else if result.Error != "" {
				b.WriteString(formatErrorRow(result, layout, theme))
			} else {
				b.WriteString(formatQuotaRow(result, layout, style, theme))
			}
		}
	}

	// 图例：提供商代码 -> 完整名称。
	legends := legendLines(results)
	if len(legends) > 0 {
		b.WriteString("\n")
	}
	for _, line := range legends {
		b.WriteString("  " + theme.Muted.Render(Truncate(line, max(layout.width-2, 1), theme.Glyphs.Ellipsis)) + "\n")
	}

	b.WriteString("\n")
	b.WriteString(renderSummaryLines(results, style, theme, layout.width-2))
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
	w := DisplayWidth(i18n.T("tui.header.provider"))
	for _, r := range results {
		if cw := DisplayWidth(providerCell(r)); cw > w {
			w = cw
		}
	}
	return w
}

func computeAccountWidth(results []AccountResult) int {
	w := DisplayWidth(i18n.T("tui.header.account"))
	for _, r := range results {
		if aw := DisplayWidth(accountCell(r)); aw > w {
			w = aw
		}
	}
	return w
}

// resultGroup is one visual section of the quota table.
type resultGroup struct {
	mode      string
	label     string
	items     []AccountResult
	exhausted bool
}

// isExhaustedResult reports whether any quota window of a subscription
// account is exhausted. Pay-as-you-go balance rows are not window-based.
func isExhaustedResult(r AccountResult) bool {
	if r.Mode == "payg" || r.Usage == nil {
		return false
	}
	for _, w := range []models.QuotaWindow{r.Usage.Rolling, r.Usage.Weekly, r.Usage.Monthly} {
		if w.Status == provider.StatusExhausted {
			return true
		}
	}
	return false
}

// exhaustedRecoveryTime returns the latest reset among exhausted windows:
// an account cannot be used again until every exhausted window has reset.
func exhaustedRecoveryTime(r AccountResult) (time.Time, bool) {
	if !isExhaustedResult(r) || r.Usage == nil {
		return time.Time{}, false
	}
	var latest time.Time
	found := false
	for _, w := range []models.QuotaWindow{r.Usage.Rolling, r.Usage.Weekly, r.Usage.Monthly} {
		if w.Status != provider.StatusExhausted || w.ResetsAt.IsZero() {
			continue
		}
		if !found || w.ResetsAt.After(latest) {
			latest = w.ResetsAt
			found = true
		}
	}
	return latest, found
}

func sortExhaustedGroup(items []AccountResult) {
	sort.SliceStable(items, func(i, j int) bool {
		ti, oki := exhaustedRecoveryTime(items[i])
		tj, okj := exhaustedRecoveryTime(items[j])
		if oki != okj {
			return oki // known recovery times sort before unknown ones
		}
		if !oki {
			return false
		}
		return ti.Before(tj)
	})
}

// groupResultsByMode splits rows into Coding Plan / Token Plan / exhausted /
// pay-as-you-go / other sections. Exhausted subscription rows move into a
// dedicated section after subscriptions and before pay-as-you-go, ordered by
// nearest recovery time. When callers do not supply mode metadata (unit
// tests, old JSON), the original flat table is kept.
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
	var exhausted []AccountResult
	for _, r := range results {
		mode := r.Mode
		if mode == "" {
			mode = "other"
		}
		if mode != "payg" && isExhaustedResult(r) {
			exhausted = append(exhausted, r)
			continue
		}
		byMode[mode] = append(byMode[mode], r)
	}
	sortExhaustedGroup(exhausted)

	groups := make([]resultGroup, 0, 5)
	for _, mode := range []string{"coding-plan", "token-plan"} {
		items := byMode[mode]
		if len(items) == 0 {
			continue
		}
		groups = append(groups, resultGroup{mode: mode, label: modeHeading(mode), items: items})
	}
	if len(exhausted) > 0 {
		groups = append(groups, resultGroup{
			mode:      "exhausted",
			label:     i18n.T("tui.section.exhausted"),
			items:     exhausted,
			exhausted: true,
		})
	}
	// Keep unknown modes (old JSON, future providers) visible before
	// pay-as-you-go so balance rows stay at the very bottom.
	var extra []string
	for mode := range byMode {
		if mode == "coding-plan" || mode == "token-plan" || mode == "payg" {
			continue
		}
		extra = append(extra, mode)
	}
	sort.Strings(extra)
	for _, mode := range extra {
		groups = append(groups, resultGroup{mode: mode, label: mode, items: byMode[mode]})
	}
	if items := byMode["payg"]; len(items) > 0 {
		groups = append(groups, resultGroup{mode: "payg", label: modeHeading("payg"), items: items})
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

func formatCompact(results []AccountResult, style QuotaStyle, theme Theme, width int) string {
	var b strings.Builder
	inner := max(width-2, 1)
	ellipsis := theme.Glyphs.Ellipsis

	b.WriteString("  " + theme.Title.Render(Truncate(i18n.T("tui.compact.title"), inner, ellipsis)) + "\n")

	groups, showGroups := groupResultsByMode(results)
	for _, group := range groups {
		b.WriteString("\n")
		if showGroups {
			b.WriteString("  " + theme.Section.Render(Truncate(group.label, inner, ellipsis)) + "\n\n")
		}
		if group.exhausted {
			for i, result := range group.items {
				if i > 0 {
					b.WriteString("\n")
				}
				writeCompactExhausted(&b, result, theme, width)
			}
			continue
		}
		for i, result := range group.items {
			if i > 0 {
				b.WriteString("\n")
			}
			name := Truncate(result.Name, inner, ellipsis)
			if group.mode == "payg" {
				if result.Error != "" {
					writeCompactError(&b, name, result.Error, theme, width, ellipsis)
				} else {
					b.WriteString("  " + theme.Bold.Render(name) + "\n")
					balance := balanceText(result.Note)
					if balance == "" {
						balance = "n/a"
					}
					line := i18n.T("tui.label.balance") + ": " + balance
					b.WriteString("    " + theme.Muted.Render(Truncate(line, max(width-4, 1), ellipsis)) + "\n")
				}
				continue
			}
			if result.Error != "" {
				writeCompactError(&b, name, result.Error, theme, width, ellipsis)
				continue
			}
			b.WriteString("  " + theme.Bold.Render(name) + "\n")
			writeCompactWindows(&b, result, style, theme, width)
			if result.Note != "" {
				b.WriteString("    " + theme.Muted.Render(Truncate(result.Note, max(width-4, 1), ellipsis)) + "\n")
			}
		}
	}

	b.WriteString("\n")
	b.WriteString(renderSummaryLines(results, style, theme, inner))
	return b.String()
}

func writeCompactError(b *strings.Builder, name, detail string, theme Theme, width int, ellipsis string) {
	label := i18n.T("tui.error")
	available := width - 2 - DisplayWidth(label) - 2
	if available >= 1 {
		b.WriteString("  " + theme.Bold.Render(Truncate(name, available, ellipsis)) + "  " + theme.Error.Render(label) + "\n")
	} else {
		b.WriteString("  " + theme.Bold.Render(Truncate(name, max(width-2, 1), ellipsis)) + "\n")
		b.WriteString("  " + theme.Error.Render(Truncate(label, max(width-2, 1), ellipsis)) + "\n")
	}
	b.WriteString("    " + theme.Muted.Render(Truncate(detail, max(width-4, 1), ellipsis)) + "\n")
}

func usageWindowsOrUnknown(u *models.Usage) [3]models.QuotaWindow {
	if u == nil {
		return [3]models.QuotaWindow{
			{Status: provider.StatusUnknown},
			{Status: provider.StatusUnknown},
			{Status: provider.StatusUnknown},
		}
	}
	return [3]models.QuotaWindow{u.Rolling, u.Weekly, u.Monthly}
}

func writeCompactWindows(b *strings.Builder, result AccountResult, style QuotaStyle, theme Theme, width int) {
	labels := [3]string{
		i18n.T("tui.compact.5h"),
		i18n.T("tui.compact.weekly"),
		i18n.T("tui.compact.monthly"),
	}
	windows := usageWindowsOrUnknown(result.Usage)
	if width >= 40 {
		line := "    " +
			labels[0] + ": " + formatPercentCompact(windows[0], style, theme) + "  " +
			labels[1] + ": " + formatPercentCompact(windows[1], style, theme) + "  " +
			labels[2] + ": " + formatPercentCompact(windows[2], style, theme)
		b.WriteString(line + "\n")
		return
	}
	for i := range labels {
		b.WriteString("    " + labels[i] + ": " + formatPercentCompact(windows[i], style, theme) + "\n")
	}
}

func writeCompactExhausted(b *strings.Builder, result AccountResult, theme Theme, width int) {
	inner := max(width-2, 1)
	ellipsis := theme.Glyphs.Ellipsis
	b.WriteString("  " + theme.Muted.Render(Truncate(result.Name, inner, ellipsis)) + "\n")
	labels := [3]string{
		i18n.T("tui.compact.5h"),
		i18n.T("tui.compact.weekly"),
		i18n.T("tui.compact.monthly"),
	}
	windows := usageWindowsOrUnknown(result.Usage)
	if width >= 40 {
		line := "    " +
			labels[0] + ": " + plainCompactPercent(windows[0]) + "  " +
			labels[1] + ": " + plainCompactPercent(windows[1]) + "  " +
			labels[2] + ": " + plainCompactPercent(windows[2])
		b.WriteString(theme.Muted.Render(line) + "\n")
	} else {
		for i := range labels {
			b.WriteString(theme.Muted.Render("    "+labels[i]+": "+plainCompactPercent(windows[i])) + "\n")
		}
	}
	recovery, _ := exhaustedRecoveryTime(result)
	recoveryLine := i18n.T("tui.exhausted.recovery", formatResetTime(recovery))
	b.WriteString(theme.Muted.Render("    "+Truncate(recoveryLine, max(width-4, 1), ellipsis)) + "\n")
	if result.Note != "" {
		b.WriteString(theme.Muted.Render("    "+Truncate(result.Note, max(width-4, 1), ellipsis)) + "\n")
	}
}

func plainCompactPercent(window models.QuotaWindow) string {
	switch window.Status {
	case provider.StatusExhausted:
		return "0%"
	case "idle":
		return i18n.T("tui.idle")
	case provider.StatusNone:
		return i18n.T("tui.none")
	case "ok":
		return display.Percent(remainingPercent(window.Percent))
	default:
		return "n/a"
	}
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
	return styleRemainingPercent(window.Percent, display.Percent(remainingPercent(window.Percent)), style, theme)
}

func formatErrorRow(result AccountResult, layout tableLayout, theme Theme) string {
	ellipsis := theme.Glyphs.Ellipsis
	code := PadRight(Truncate(providerCell(result), layout.codeW, ellipsis), layout.codeW)
	acct := PadRight(Truncate(accountCell(result), layout.acctW, ellipsis), layout.acctW)
	name := theme.Provider.Render(code) + "  " + theme.Bold.Render(acct)
	prefix := "  " + name + "  "
	remaining := layout.width - DisplayWidth(code) - layout.acctW - 6
	errText := theme.Error.Render(theme.Glyphs.Error + " " + Truncate(result.Error, max(remaining, 1), ellipsis))
	return prefix + errText + "\n"
}

func paygHeader(layout tableLayout, theme Theme) string {
	header := "  " +
		theme.Header.Render(PadRight(i18n.T("tui.header.provider"), layout.codeW)) + "  " +
		theme.Header.Render(PadRight(i18n.T("tui.header.account"), layout.acctW)) + "  " +
		theme.Header.Render(i18n.T("tui.header.balance")) + "\n"
	sepLen := layout.rowWidth() - 2
	if sepLen < 0 {
		sepLen = 0
	}
	return header + "  " + theme.Border.Render(strings.Repeat(theme.Glyphs.Rule, sepLen)) + "\n"
}

func formatPaygRow(result AccountResult, layout tableLayout, theme Theme) string {
	ellipsis := theme.Glyphs.Ellipsis
	code := PadRight(Truncate(providerCell(result), layout.codeW, ellipsis), layout.codeW)
	acct := PadRight(Truncate(accountCell(result), layout.acctW, ellipsis), layout.acctW)
	name := theme.Provider.Render(code) + "  " + theme.Bold.Render(acct)
	remaining := layout.width - (6 + layout.codeW + layout.acctW)
	if result.Error != "" {
		return "  " + name + "  " + theme.Error.Render(theme.Glyphs.Error+" "+Truncate(result.Error, max(remaining, 1), ellipsis)) + "\n"
	}
	balance := balanceText(result.Note)
	if balance == "" {
		balance = "n/a"
	}
	return "  " + name + "  " + theme.Account.Render(Truncate(balance, max(remaining, 1), ellipsis)) + "\n"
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

func formatQuotaRow(result AccountResult, layout tableLayout, style QuotaStyle, theme Theme) string {
	ellipsis := theme.Glyphs.Ellipsis
	code := PadRight(Truncate(providerCell(result), layout.codeW, ellipsis), layout.codeW)
	acct := PadRight(Truncate(accountCell(result), layout.acctW, ellipsis), layout.acctW)

	windows := usageWindowsOrUnknown(result.Usage)
	rolling := formatQuotaCellLayout(windows[0], layout, style, theme)
	weekly := formatQuotaCellLayout(windows[1], layout, style, theme)
	monthly := formatQuotaCellLayout(windows[2], layout, style, theme)

	row := "  " + theme.Provider.Render(code) + "  " + theme.Bold.Render(acct) + "  " +
		rolling + "  " + weekly + "  " + monthly

	if result.Note != "" {
		prefix := "    " + theme.Glyphs.Note + " "
		available := layout.width - DisplayWidth(prefix)
		row += "\n" + theme.Muted.Render(prefix+Truncate(result.Note, max(available, 1), ellipsis))
	}
	return row + "\n"
}

// formatExhaustedQuotaRow renders an exhausted subscription row. The whole
// row (including other non-exhausted windows) is muted; its recovery time is
// printed on a dedicated muted line below the quota cells.
func formatExhaustedQuotaRow(result AccountResult, layout tableLayout, theme Theme) string {
	ellipsis := theme.Glyphs.Ellipsis
	code := PadRight(Truncate(providerCell(result), layout.codeW, ellipsis), layout.codeW)
	acct := PadRight(Truncate(accountCell(result), layout.acctW, ellipsis), layout.acctW)

	windows := usageWindowsOrUnknown(result.Usage)
	rolling := plainQuotaCellText(windows[0], layout.barWidth, layout.showReset, theme)
	weekly := plainQuotaCellText(windows[1], layout.barWidth, layout.showReset, theme)
	monthly := plainQuotaCellText(windows[2], layout.barWidth, layout.showReset, theme)

	row := "  " + code + "  " + acct + "  " + rolling + "  " + weekly + "  " + monthly
	recovery, _ := exhaustedRecoveryTime(result)
	recoveryLine := i18n.T("tui.exhausted.recovery", formatResetTime(recovery))
	row += "\n    " + Truncate(recoveryLine, max(layout.width-4, 1), ellipsis)
	if result.Note != "" {
		prefix := "    " + theme.Glyphs.Note + " "
		available := layout.width - DisplayWidth(prefix)
		row += "\n" + prefix + Truncate(result.Note, max(available, 1), ellipsis)
	}
	return theme.Muted.Render(row) + "\n"
}

// plainQuotaCellText mirrors renderQuotaCell's geometry without colours so
// the whole exhausted row can be wrapped in one muted style.
func plainQuotaCellText(window models.QuotaWindow, barWidth int, showReset bool, theme Theme) string {
	cellWidth := barWidth + quotaCellPctOverhead
	if showReset {
		cellWidth = barWidth + quotaCellFullOverhead
	}
	switch window.Status {
	case provider.StatusExhausted:
		bar := strings.Repeat(theme.Glyphs.BarEmpty, barWidth)
		pct := padPercent("0%")
		if showReset {
			return bar + " " + pct + " " + formatResetTimeFixed(window.ResetsAt)
		}
		return bar + " " + pct
	case provider.StatusNone:
		return PadRight("  "+i18n.T("tui.none"), cellWidth)
	case "idle":
		return PadRight("  "+i18n.T("tui.idle"), cellWidth)
	case "ok":
		remaining := remainingPercent(window.Percent)
		filled := barFillCount(remaining, barWidth)
		bar := strings.Repeat(theme.Glyphs.BarFilled, filled) +
			strings.Repeat(theme.Glyphs.BarEmpty, barWidth-filled)
		pct := padPercent(display.Percent(remaining))
		if showReset {
			return bar + " " + pct + " " + formatResetTimeFixed(window.ResetsAt)
		}
		return bar + " " + pct
	default:
		return PadRight("n/a", cellWidth)
	}
}

func formatQuotaCellLayout(window models.QuotaWindow, layout tableLayout, style QuotaStyle, theme Theme) string {
	return renderQuotaCell(window, layout.barWidth, layout.showReset, style, theme)
}

// formatQuotaCell renders a full-width cell (bar + percent + reset) and is
// kept for callers/tests that do not use the responsive table layout.
func formatQuotaCell(window models.QuotaWindow, barWidth int, style QuotaStyle, theme Theme) string {
	return renderQuotaCell(window, barWidth, true, style, theme)
}

// renderQuotaCell renders the quota that is LEFT. "none" marks a window the
// provider does not have at all (e.g. Codex monthly), "idle" means no active
// usage window right now, and everything else (unknown placeholders, empty
// status) falls back to n/a. Exhausted windows show 0% with an empty bar.
func renderQuotaCell(window models.QuotaWindow, barWidth int, showReset bool, style QuotaStyle, theme Theme) string {
	cellWidth := barWidth + quotaCellPctOverhead
	if showReset {
		cellWidth = barWidth + quotaCellFullOverhead
	}
	if window.Status == provider.StatusExhausted {
		bar := renderBar(0, barWidth, style, theme)
		pctStr := theme.Danger.Render(padPercent("0%"))
		if showReset {
			return bar + " " + pctStr + " " + theme.Muted.Render(formatResetTimeFixed(window.ResetsAt))
		}
		return bar + " " + pctStr
	}
	if window.Status == provider.StatusNone {
		return theme.Muted.Render(PadRight("  "+i18n.T("tui.none"), cellWidth))
	}
	if window.Status == "idle" {
		return theme.Muted.Render(PadRight("  "+i18n.T("tui.idle"), cellWidth))
	}
	if window.Status != "ok" {
		return theme.Muted.Render(PadRight("n/a", cellWidth))
	}
	remaining := remainingPercent(window.Percent)
	bar := renderBar(remaining, barWidth, style, theme)
	pct := formatRemainingPercent(window.Percent, style, theme)
	if showReset {
		return bar + " " + pct + " " + theme.Muted.Render(formatResetTimeFixed(window.ResetsAt))
	}
	return bar + " " + pct
}

// formatResetTimeFixed returns the reset time padded to a fixed display
// width so pct columns stay aligned across rows.
func formatResetTimeFixed(resetsAt time.Time) string {
	return padRight(formatResetTime(resetsAt), 7)
}

// renderBar fills the bar with the remaining percentage. Color still
// follows consumed usage, so a nearly empty bar is red and a full one is
// green.
func padPercent(s string) string {
	return PadLeft(s, percentTextWidth)
}

func barFillCount(remaining float64, width int) int {
	if math.IsNaN(remaining) || remaining <= 0 || width <= 0 {
		return 0
	}
	if remaining >= 100 {
		return width
	}
	filled := int(math.Round(remaining * float64(width) / 100))
	// Provider data is unvalidated; clamp on both sides so a negative or
	// oversized percent can never reach strings.Repeat with a bad count.
	if filled > width {
		filled = width
	}
	if filled < 0 {
		filled = 0
	}
	return filled
}

func renderBar(remaining float64, width int, style QuotaStyle, theme Theme) string {
	filled := barFillCount(remaining, width)
	empty := width - filled

	used := 100 - remaining
	if math.IsNaN(used) {
		used = 100
	}
	barStyle := theme.Success
	switch {
	case used >= float64(style.DangerThreshold):
		barStyle = theme.Danger
	case used >= float64(style.WarningThreshold):
		barStyle = theme.Warning
	}

	filledStr := strings.Repeat(theme.Glyphs.BarFilled, filled)
	emptyStr := strings.Repeat(theme.Glyphs.BarEmpty, empty)

	return barStyle.Render(filledStr) + theme.BarEmpty.Render(emptyStr)
}

func remainingPercent(used float64) float64 {
	if math.IsNaN(used) {
		return 0
	}
	if used < 0 {
		return 100
	}
	if used > 100 {
		return 0
	}
	return 100 - used
}

func styleRemainingPercent(used float64, s string, style QuotaStyle, theme Theme) string {
	if math.IsNaN(used) {
		return theme.Danger.Render(s)
	}
	switch {
	case used >= float64(style.DangerThreshold):
		return theme.Danger.Render(s)
	case used >= float64(style.WarningThreshold):
		return theme.Warning.Render(s)
	default:
		return theme.Success.Render(s)
	}
}

func formatRemainingPercent(used float64, style QuotaStyle, theme Theme) string {
	return styleRemainingPercent(used, padPercent(display.Percent(remainingPercent(used))), style, theme)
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

type summaryCounts struct {
	total     int
	healthy   int
	warnings  int
	criticals int
	errors    int
	unknowns  int
	payg      int
}

func countSummary(results []AccountResult, style QuotaStyle) summaryCounts {
	c := summaryCounts{total: len(results)}
	for _, r := range results {
		if r.Error != "" {
			c.errors++
			continue
		}
		if r.Mode == "payg" {
			c.payg++
			continue
		}
		maxPercent, hasData := maxKnownPercent(r.Usage)
		if !hasData {
			c.unknowns++
			continue
		}
		if maxPercent >= float64(style.DangerThreshold) {
			c.criticals++
		} else if maxPercent >= float64(style.WarningThreshold) {
			c.warnings++
		} else {
			c.healthy++
		}
	}
	return c
}

func computeSummary(results []AccountResult, style QuotaStyle) string {
	c := countSummary(results, style)
	parts := []string{}
	if c.healthy > 0 {
		parts = append(parts, i18n.T("tui.summary.healthy", c.healthy))
	}
	if c.warnings > 0 {
		parts = append(parts, i18n.T("tui.summary.warning", c.warnings))
	}
	if c.criticals > 0 {
		parts = append(parts, i18n.T("tui.summary.critical", c.criticals))
	}
	if c.payg > 0 {
		parts = append(parts, i18n.T("tui.summary.payg", c.payg))
	}
	if c.unknowns > 0 {
		parts = append(parts, i18n.T("tui.summary.unknown", c.unknowns))
	}
	if c.errors > 0 {
		parts = append(parts, i18n.T("tui.summary.error", c.errors))
	}

	noun := i18n.T("tui.summary.accounts", c.total)
	if c.total == 1 {
		noun = i18n.T("tui.summary.account", c.total)
	}
	return fmt.Sprintf("%s  %s", noun, strings.Join(parts, "  "))
}

type summaryPart struct {
	text string
	kind int
}

const (
	summaryNeutral = iota
	summaryHealthy
	summaryWarning
	summaryCritical
	summaryPayg
	summaryUnknown
	summaryError
)

func summaryParts(results []AccountResult, style QuotaStyle) []summaryPart {
	c := countSummary(results, style)
	parts := make([]summaryPart, 0, 7)
	noun := i18n.T("tui.summary.accounts", c.total)
	if c.total == 1 {
		noun = i18n.T("tui.summary.account", c.total)
	}
	parts = append(parts, summaryPart{text: noun, kind: summaryNeutral})
	if c.healthy > 0 {
		parts = append(parts, summaryPart{text: i18n.T("tui.summary.healthy", c.healthy), kind: summaryHealthy})
	}
	if c.warnings > 0 {
		parts = append(parts, summaryPart{text: i18n.T("tui.summary.warning", c.warnings), kind: summaryWarning})
	}
	if c.criticals > 0 {
		parts = append(parts, summaryPart{text: i18n.T("tui.summary.critical", c.criticals), kind: summaryCritical})
	}
	if c.payg > 0 {
		parts = append(parts, summaryPart{text: i18n.T("tui.summary.payg", c.payg), kind: summaryPayg})
	}
	if c.unknowns > 0 {
		parts = append(parts, summaryPart{text: i18n.T("tui.summary.unknown", c.unknowns), kind: summaryUnknown})
	}
	if c.errors > 0 {
		parts = append(parts, summaryPart{text: i18n.T("tui.summary.error", c.errors), kind: summaryError})
	}
	return parts
}

func (p summaryPart) render(theme Theme) string {
	switch p.kind {
	case summaryHealthy:
		return theme.Success.Render(theme.Glyphs.Healthy+" ") + theme.Muted.Render(p.text)
	case summaryWarning:
		return theme.Warning.Render(theme.Glyphs.Warning+" ") + theme.Muted.Render(p.text)
	case summaryCritical:
		return theme.Danger.Render(theme.Glyphs.Critical+" ") + theme.Muted.Render(p.text)
	case summaryPayg:
		return theme.Account.Render(p.text)
	case summaryUnknown:
		return theme.Muted.Render(p.text)
	case summaryError:
		return theme.Error.Render(theme.Glyphs.Error + " " + p.text)
	default:
		return theme.Muted.Render(p.text)
	}
}

func (p summaryPart) plainWidth(theme Theme) int {
	prefix := ""
	switch p.kind {
	case summaryHealthy:
		prefix = theme.Glyphs.Healthy + " "
	case summaryWarning:
		prefix = theme.Glyphs.Warning + " "
	case summaryCritical:
		prefix = theme.Glyphs.Critical + " "
	case summaryError:
		prefix = theme.Glyphs.Error + " "
	}
	return DisplayWidth(prefix) + DisplayWidth(p.text)
}

// renderSummaryLines renders status counts with colour/glyph markers and
// wraps them to the available width. The leading indent is included, and
// continuation lines keep the same two-space indent.
func renderSummaryLines(results []AccountResult, style QuotaStyle, theme Theme, width int) string {
	parts := summaryParts(results, style)
	maxWidth := max(width, 12)
	var b strings.Builder
	lineWidth := 0
	for i, part := range parts {
		separator := ""
		if i > 0 {
			separator = "  "
		}
		partWidth := part.plainWidth(theme)
		sepWidth := DisplayWidth(separator)
		if i > 0 && lineWidth > 0 && lineWidth+sepWidth+partWidth > maxWidth {
			b.WriteString("\n  ")
			lineWidth = 0
			separator = ""
			sepWidth = 0
		} else if i == 0 {
			b.WriteString("  ")
			lineWidth = 2
		}
		b.WriteString(separator)
		b.WriteString(part.render(theme))
		lineWidth += sepWidth + partWidth
	}
	b.WriteString("\n")
	return b.String()
}

// maxKnownPercent returns the highest percentage across windows that carry
// real data. Exhausted windows always count as (at least) 100% so an
// exhausted account classifies as critical. Other windows with status != "ok"
// (none/idle/unknown) are ignored; hasData is false when no window resolved.
func maxKnownPercent(u *models.Usage) (float64, bool) {
	if u == nil {
		return 0, false
	}
	maxPercent := 0.0
	hasData := false
	for _, w := range []models.QuotaWindow{u.Rolling, u.Weekly, u.Monthly} {
		if w.Status == provider.StatusExhausted {
			hasData = true
			maxPercent = 100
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
	return Truncate(s, maxLen, "…")
}
