package tui

import (
	"os"
	"strings"
	"sync"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
	"golang.org/x/term"
)

// Options controls one terminal render. It is resolved once per command run
// and passed to the renderer so output stays testable and deterministic.
type Options struct {
	Width   int
	Color   bool
	Unicode bool
}

// Glyphs holds the symbols used by the renderers. The ASCII set is used when
// the locale cannot display UTF-8, and distinct status shapes keep colour-free
// output readable.
type Glyphs struct {
	Healthy    string
	Warning    string
	Critical   string
	StatusOK   string
	StatusWarn string
	StatusFail string
	Error      string
	Note       string
	Rule       string
	Ellipsis   string
	BarFilled  string
	BarEmpty   string
}

var (
	isColorEnabled = true
	unicodeEnabled = true
	terminalWidth  = 80
)

func init() {
	if os.Getenv("NO_COLOR") != "" {
		isColorEnabled = false
	}
	if w, _, err := term.GetSize(int(os.Stdout.Fd())); err == nil && w > 0 {
		terminalWidth = w
	}
	if !term.IsTerminal(int(os.Stdout.Fd())) {
		isColorEnabled = false
	}
	unicodeEnabled = detectUnicodeLocale()
	if !isColorEnabled {
		lipgloss.SetColorProfile(termenv.Ascii)
	}
}

// detectUnicodeLocale treats an unset locale as UTF-8 capable (common on
// Windows) and only falls back to ASCII for explicit C/POSIX-style locales.
func detectUnicodeLocale() bool {
	for _, key := range []string{"LC_ALL", "LC_CTYPE", "LANG"} {
		v := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
		if v == "" {
			continue
		}
		return strings.Contains(v, "utf-8") || strings.Contains(v, "utf8")
	}
	return true
}

// CurrentOptions returns the terminal capabilities for this process.
func CurrentOptions() Options {
	return Options{
		Width:   terminalWidth,
		Color:   isColorEnabled,
		Unicode: unicodeEnabled,
	}
}

// DisableColor forces plain output and updates the shared lipgloss profile.
// It is safe to call multiple times.
func DisableColor() {
	isColorEnabled = false
	lipgloss.SetColorProfile(termenv.Ascii)
}

// SetTerminalWidth overrides the detected width (used by tests and callers
// that already know the output width).
func SetTerminalWidth(w int) {
	if w > 0 {
		terminalWidth = w
	}
}

// GetTerminalWidth returns the width used for the next render.
func GetTerminalWidth() int {
	return terminalWidth
}

type Theme struct {
	Primary   lipgloss.Style
	Section   lipgloss.Style
	Provider  lipgloss.Style
	Success   lipgloss.Style
	Warning   lipgloss.Style
	Danger    lipgloss.Style
	Muted     lipgloss.Style
	Border    lipgloss.Style
	Title     lipgloss.Style
	Header    lipgloss.Style
	Dim       lipgloss.Style
	Bold      lipgloss.Style
	Error     lipgloss.Style
	Account   lipgloss.Style
	BarFilled lipgloss.Style
	BarEmpty  lipgloss.Style
	Glyphs    Glyphs
}

type themeKey struct {
	color   bool
	unicode bool
}

var (
	themeMu    sync.Mutex
	themeCache = map[themeKey]Theme{}
)

func glyphsFor(unicode bool) Glyphs {
	if unicode {
		return Glyphs{
			Healthy:    "●",
			Warning:    "▲",
			Critical:   "■",
			StatusOK:   "✓",
			StatusWarn: "!",
			StatusFail: "×",
			Error:      "×",
			Note:       "↳",
			Rule:       "─",
			Ellipsis:   "…",
			BarFilled:  "█",
			BarEmpty:   "░",
		}
	}
	return Glyphs{
		Healthy:    "*",
		Warning:    "!",
		Critical:   "X",
		StatusOK:   "OK",
		StatusWarn: "!",
		StatusFail: "X",
		Error:      "x",
		Note:       "->",
		Rule:       "-",
		Ellipsis:   "...",
		BarFilled:  "#",
		BarEmpty:   ".",
	}
}

// ThemeFor returns the cached theme for the requested capabilities. Styles
// are built once per colour/unicode combination instead of once per render.
func ThemeFor(opts Options) Theme {
	key := themeKey{color: opts.Color, unicode: opts.Unicode}
	themeMu.Lock()
	defer themeMu.Unlock()
	if theme, ok := themeCache[key]; ok {
		return theme
	}
	theme := buildTheme(key.color, key.unicode)
	themeCache[key] = theme
	return theme
}

func buildTheme(color, unicode bool) Theme {
	glyphs := glyphsFor(unicode)
	if !color {
		return Theme{
			Primary:   lipgloss.NewStyle(),
			Section:   lipgloss.NewStyle().Bold(true),
			Provider:  lipgloss.NewStyle(),
			Success:   lipgloss.NewStyle(),
			Warning:   lipgloss.NewStyle(),
			Danger:    lipgloss.NewStyle(),
			Muted:     lipgloss.NewStyle(),
			Border:    lipgloss.NewStyle(),
			Title:     lipgloss.NewStyle().Bold(true),
			Header:    lipgloss.NewStyle().Bold(true),
			Dim:       lipgloss.NewStyle(),
			Bold:      lipgloss.NewStyle().Bold(true),
			Error:     lipgloss.NewStyle().Bold(true),
			Account:   lipgloss.NewStyle(),
			BarFilled: lipgloss.NewStyle(),
			BarEmpty:  lipgloss.NewStyle(),
			Glyphs:    glyphs,
		}
	}

	return Theme{
		Primary:   lipgloss.NewStyle().Foreground(lipgloss.Color("39")),
		Section:   lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("39")),
		Provider:  lipgloss.NewStyle().Foreground(lipgloss.Color("111")),
		Success:   lipgloss.NewStyle().Foreground(lipgloss.Color("42")),
		Warning:   lipgloss.NewStyle().Foreground(lipgloss.Color("214")),
		Danger:    lipgloss.NewStyle().Foreground(lipgloss.Color("203")),
		Muted:     lipgloss.NewStyle().Foreground(lipgloss.Color("248")),
		Border:    lipgloss.NewStyle().Foreground(lipgloss.Color("240")),
		Title:     lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("39")),
		Header:    lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("252")),
		Dim:       lipgloss.NewStyle().Foreground(lipgloss.Color("245")),
		Bold:      lipgloss.NewStyle().Bold(true),
		Error:     lipgloss.NewStyle().Foreground(lipgloss.Color("203")).Bold(true),
		Account:   lipgloss.NewStyle().Foreground(lipgloss.Color("255")),
		BarFilled: lipgloss.NewStyle().Foreground(lipgloss.Color("42")),
		BarEmpty:  lipgloss.NewStyle().Foreground(lipgloss.Color("239")),
		Glyphs:    glyphs,
	}
}

// NewTheme returns the theme for the current colour state with the Unicode
// glyph set. Callers that need ASCII fallback should use ThemeFor directly.
func NewTheme() Theme {
	return ThemeFor(Options{Width: terminalWidth, Color: isColorEnabled, Unicode: true})
}
