// Package display holds formatting helpers shared by the CLI and TUI.
package display

import (
	"strings"
	"unicode"
)

// safeAccountLabels are generic labels that carry no identity and should stay
// readable in pickers and tables.
var safeAccountLabels = map[string]bool{
	"main":         true,
	"local":        true,
	"current":      true,
	"default":      true,
	"work":         true,
	"personal":     true,
	"coding":       true,
	"coding-plan":  true,
	"agent":        true,
	"opencode":     true,
	"open code":    true,
	"dsh":          true,
	"mcode":        true,
	"zcode":        true,
	"kimi code":    true,
	"kimi-code":    true,
	"minimax code": true,
	"bailian":      true,
	"volcengine":   true,
	"arkcli":       true,
	"phone":        true,
	"phone1":       true,
	"phone2":       true,
	"phone3":       true,
	"phone4":       true,
	"phone5":       true,
}

// MaskAccount hides the middle of an account identifier while keeping the
// beginning and end visible, e.g. emmmtjk -> em***jk and 13868182487 ->
// 138****2487. Generic labels such as "main" or "coding-plan" stay intact.
// For email addresses, everything from "@" onward (the domain) is omitted.
func MaskAccount(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if safeAccountLabels[strings.ToLower(s)] {
		return s
	}

	if at := strings.IndexByte(s, '@'); at > 0 {
		local := []rune(s[:at])
		// Keep one visible character on each side for short local parts so
		// prefix and suffix never overlap (abc@x.com -> a***c).
		if len(local) == 1 {
			return string(local[:1]) + "***"
		}
		if len(local) <= 4 {
			return string(local[:1]) + "***" + string(local[len(local)-1:])
		}
		return string(local[:2]) + "***" + string(local[len(local)-2:])
	}

	if isDigits(s) {
		return maskPureDigits([]rune(s))
	}
	if masked, ok := maskNumericWithSeparators(s); ok {
		return masked
	}

	// Labels with separators (coding-plan, team-a) are human-readable names,
	// not phone numbers or account ids.
	if strings.ContainsAny(s, "-_./ ") {
		return s
	}

	r := []rune(s)
	switch {
	case len(r) <= 2:
		return s
	case len(r) <= 4:
		return string(r[:1]) + strings.Repeat("*", len(r)-2) + string(r[len(r)-1:])
	case len(r) <= 8:
		return string(r[:2]) + strings.Repeat("*", len(r)-4) + string(r[len(r)-2:])
	default:
		return string(r[:2]) + "****" + string(r[len(r)-2:])
	}
}

func isDigits(s string) bool {
	for _, r := range s {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return s != ""
}

func maskPureDigits(r []rune) string {
	switch {
	case len(r) >= 9:
		return string(r[:3]) + strings.Repeat("*", len(r)-7) + string(r[len(r)-4:])
	case len(r) >= 5:
		return string(r[:2]) + strings.Repeat("*", len(r)-4) + string(r[len(r)-2:])
	default:
		return string(r)
	}
}

func maskDigitRunes(r []rune) string {
	switch {
	case len(r) >= 9:
		return string(r[:3]) + strings.Repeat("*", len(r)-7) + string(r[len(r)-4:])
	case len(r) >= 5:
		return string(r[:2]) + strings.Repeat("*", len(r)-4) + string(r[len(r)-2:])
	case len(r) >= 3:
		return string(r[:1]) + strings.Repeat("*", len(r)-2) + string(r[len(r)-1:])
	default:
		return string(r)
	}
}

// maskNumericWithSeparators masks phone/account numbers that also carry
// separators such as the "-2" suffix created by older duplicate imports.
// It only applies when the label consists entirely of digits and separators,
// so ordinary names like "coding-plan" or "team-a" stay readable.
func maskNumericWithSeparators(s string) (string, bool) {
	totalDigits := 0
	for _, r := range s {
		if unicode.IsDigit(r) {
			totalDigits++
			continue
		}
		if !strings.ContainsRune("-_,. ()+", r) {
			return "", false
		}
	}
	if totalDigits < 5 {
		return "", false
	}
	var b strings.Builder
	var run []rune
	flush := func() {
		if len(run) > 0 {
			b.WriteString(maskDigitRunes(run))
			run = run[:0]
		}
	}
	for _, r := range s {
		if unicode.IsDigit(r) {
			run = append(run, r)
			continue
		}
		flush()
		b.WriteRune(r)
	}
	flush()
	return b.String(), true
}

// SanitizeControl removes terminal control characters (C0/C1 controls and
// DEL) plus Unicode bidirectional formatting controls so untrusted
// provider/account/local metadata cannot inject ANSI sequences or spoof row
// order in a terminal.
func SanitizeControl(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || isBidiControl(r) {
			return -1
		}
		return r
	}, s)
}

func isBidiControl(r rune) bool {
	switch r {
	case 0x061c, 0x200e, 0x200f, 0x202a, 0x202b, 0x202c, 0x202d, 0x202e,
		0x2066, 0x2067, 0x2068, 0x2069:
		return true
	}
	return false
}
