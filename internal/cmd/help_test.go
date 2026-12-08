package cmd

import (
	"strings"
	"testing"

	"github.com/emmmdty/token-usage/internal/i18n"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// Every command and local flag must have help text in both catalogs; a
// missing key would silently fall back to English (or the literal key).
func TestCommandHelpHasBothLanguages(t *testing.T) {
	oldLang := i18n.GetLanguage()
	defer i18n.SetLanguage(oldLang)

	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		parts := strings.Fields(c.CommandPath())
		key := "cmd.root"
		if c != rootCmd {
			key = "cmd." + strings.Join(parts[1:], ".")
		}

		for _, lang := range []string{"en", "zh"} {
			i18n.SetLanguage(lang)
			if got := i18n.T(key + ".short"); got == key+".short" {
				t.Errorf("[%s] command %q has no short help", lang, c.CommandPath())
			}
			if got := i18n.T(key + ".long"); got == key+".long" {
				t.Errorf("[%s] command %q has no long help", lang, c.CommandPath())
			}
		}

		c.LocalFlags().VisitAll(func(f *pflag.Flag) {
			flagKey := "flag." + strings.ReplaceAll(f.Name, "-", "_")
			for _, lang := range []string{"en", "zh"} {
				i18n.SetLanguage(lang)
				if got := i18n.T(flagKey); got == flagKey {
					t.Errorf("[%s] flag --%s on %q has no description", lang, f.Name, c.CommandPath())
				}
			}
		})

		for _, child := range c.Commands() {
			walk(child)
		}
	}
	walk(rootCmd)
}
