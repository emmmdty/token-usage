package cmd

import (
	"fmt"
	"os"
	"strings"

	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/i18n"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// configExistedAtStartup records whether the config file was present before
// resolveLanguage called LoadOrCreateConfig (which creates a default file).
// The first-run scan needs this distinction: stat-ing inside a command would
// always see the file that language resolution just created.
var configExistedAtStartup bool

// resolveLanguage detects and applies the language setting, then refreshes
// all command descriptions and the help template. Runs before cobra.Execute
// so it works even for --help (which skips PersistentPreRun).
func resolveLanguage() {
	configLang := ""
	configExistedAtStartup = false
	if cfgPath, err := getConfigPath(); err == nil {
		if _, err := os.Stat(cfgPath); err == nil {
			configExistedAtStartup = true
		}
		if cfg, err := config.LoadOrCreateConfig(cfgPath); err == nil {
			configLang = cfg.Language
		}
	}
	resolvedLang := i18n.DetectLanguage(langFlag, os.Getenv("TOKEN_USAGE_LANG"), configLang, os.Getenv("LANG"))
	i18n.SetLanguage(resolvedLang)

	// Update help template and command descriptions for current language
	installCustomHelp(rootCmd)
	installHelpCommand()
	refreshCmd(rootCmd)
	translateBuiltinFlags()
}

// installHelpCommand replaces cobra's English-only help command.
func installHelpCommand() {
	helpCmd := &cobra.Command{
		Use:   "help [command]",
		Short: i18n.T("cmd.help.short"),
		Long:  i18n.T("cmd.help.long"),
		Run: func(c *cobra.Command, args []string) {
			target, _, err := c.Root().Find(args)
			if target == nil || err != nil {
				fmt.Fprintf(c.OutOrStdout(), i18n.T("help.unknown_topic")+"\n", args)
				_ = c.Root().Usage()
				return
			}
			target.InitDefaultHelpFlag()
			target.InitDefaultVersionFlag()
			_ = target.Help()
		},
	}
	helpCmd.InitDefaultHelpFlag()
	if f := helpCmd.Flags().Lookup("help"); f != nil {
		f.Usage = i18n.T("flag.help")
	}
	rootCmd.SetHelpCommand(helpCmd)
}

// translateBuiltinFlags localizes the flags cobra adds on its own.
func translateBuiltinFlags() {
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		c.InitDefaultHelpFlag()
		if f := c.Flags().Lookup("help"); f != nil {
			if v := i18n.T("flag.help"); v != "flag.help" {
				f.Usage = v
			}
		}
		if c == rootCmd {
			c.InitDefaultVersionFlag()
			if f := c.Flags().Lookup("version"); f != nil {
				if v := i18n.T("flag.version"); v != "flag.version" {
					f.Usage = v
				}
			}
		}
		for _, child := range c.Commands() {
			walk(child)
		}
	}
	walk(rootCmd)
}

func refreshCmd(cmd *cobra.Command) {
	// Map the full command path to its i18n key prefix:
	//   token-usage provider list -> cmd.provider.list
	// Using only cmd.Name() would look up "cmd.list" and replace every
	// subcommand's help with the literal key.
	keyPrefix := "cmd.root"
	if cmd != rootCmd {
		parts := strings.Fields(cmd.CommandPath())
		if len(parts) > 1 {
			keyPrefix = "cmd." + strings.Join(parts[1:], ".")
		}
	}
	cmd.Short = translateOrKeep(keyPrefix+".short", cmd.Short)
	cmd.Long = translateOrKeep(keyPrefix+".long", cmd.Long)

	cmd.Flags().VisitAll(func(f *pflag.Flag) {
		key := "flag." + strings.ReplaceAll(f.Name, "-", "_")
		if desc := i18n.T(key); desc != key {
			f.Usage = desc
		}
	})
	cmd.PersistentFlags().VisitAll(func(f *pflag.Flag) {
		key := "flag." + strings.ReplaceAll(f.Name, "-", "_")
		if desc := i18n.T(key); desc != key {
			f.Usage = desc
		}
	})

	for _, child := range cmd.Commands() {
		refreshCmd(child)
	}
}

// installCustomHelp installs a help function that translates cobra framework
// labels (Usage:, Available Commands:, etc.) based on current language.
// translateOrKeep returns the translation when the key exists, otherwise
// the command's current (hardcoded) text. Commands without a .long entry
// must not end up displaying the literal key.
func translateOrKeep(key, current string) string {
	if v := i18n.T(key); v != key {
		return v
	}
	return current
}

func installCustomHelp(cmd *cobra.Command) {
	cmd.SetHelpFunc(func(cmd *cobra.Command, _ []string) {
		w := cmd.OutOrStdout()

		// Long or Short description
		desc := cmd.Long
		if desc == "" {
			desc = cmd.Short
		}
		if desc != "" {
			fmt.Fprintln(w, desc)
			fmt.Fprintln(w)
		}

		// Usage line
		if cmd.Runnable() {
			fmt.Fprintf(w, "%s: %s\n", i18n.T("framework.usage"), cmd.UseLine())
		}

		// Aliases
		if len(cmd.Aliases) > 0 {
			fmt.Fprintf(w, "\n%s:", i18n.T("framework.aliases"))
			for _, a := range cmd.Aliases {
				fmt.Fprintf(w, " %s", a)
			}
			fmt.Fprintln(w)
		}

		// Available Commands
		commands := cmd.Commands()
		if len(commands) > 0 {
			fmt.Fprintf(w, "\n%s:\n", i18n.T("framework.available_commands"))
			for _, c := range commands {
				if !c.IsAvailableCommand() && c.Name() != "help" {
					continue
				}
				fmt.Fprintf(w, "  %-16s %s\n", c.Name(), c.Short)
			}
		}

		// Flags
		if cmd.HasLocalFlags() {
			fmt.Fprintf(w, "\n%s:\n", i18n.T("framework.flags"))
			fmt.Fprint(w, cmd.LocalFlags().FlagUsages())
		}

		// Global Flags
		if cmd.HasInheritedFlags() {
			fmt.Fprintf(w, "\n%s:\n", i18n.T("framework.global_flags"))
			fmt.Fprint(w, cmd.InheritedFlags().FlagUsages())
		}

		// Examples
		if cmd.HasExample() {
			fmt.Fprintf(w, "\n%s:\n%s\n", i18n.T("framework.examples"), cmd.Example)
		}

		// Help trail
		if cmd.HasParent() {
			fmt.Fprintf(w, "\n%s\n", strings.ReplaceAll(
				i18n.T("framework.help_trail"),
				"token-usage",
				cmd.Root().Name(),
			))
		}
	})
}
