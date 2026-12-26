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
// resolveLanguage called LoadConfig (which never creates a missing file).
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
		if cfg, err := config.LoadConfig(cfgPath); err == nil {
			configLang = cfg.Language
		}
	}
	resolvedLang := i18n.DetectLanguage(langFlag, os.Getenv("TOKEN_USAGE_LANG"), configLang, systemLanguage())
	i18n.SetLanguage(resolvedLang)

	// Update help template and command descriptions for current language
	installCustomHelp(rootCmd)
	installHelpCommand()
	refreshCmd(rootCmd)
	translateBuiltinFlags()
}

// systemLanguage resolves the process locale using the standard POSIX
// precedence: LC_ALL overrides LC_MESSAGES, which overrides LANG.
func systemLanguage() string {
	for _, key := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if value := os.Getenv(key); value != "" {
			return value
		}
	}
	return ""
}

// installHelpCommand replaces cobra's English-only help command.
func installHelpCommand() {
	helpCmd := &cobra.Command{
		Use:   "help [command]",
		Short: i18n.T("cmd.help.short"),
		Long:  i18n.T("cmd.help.long"),
		RunE: func(c *cobra.Command, args []string) error {
			target, remaining, err := c.Root().Find(args)
			if target == nil || err != nil || len(remaining) > 0 {
				return fmt.Errorf("%s", i18n.T("help.unknown_topic", strings.Join(args, " ")))
			}
			target.InitDefaultHelpFlag()
			target.InitDefaultVersionFlag()
			_ = target.Help()
			return nil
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

var globalFlagAllowlist = map[string]map[string]bool{
	"token-usage add":              {"lang": true, "no-color": true},
	"token-usage rm":               {"lang": true, "no-color": true},
	"token-usage ls":               {"lang": true, "no-color": true},
	"token-usage rename":           {"lang": true, "no-color": true},
	"token-usage export":           {"output": true, "lang": true, "no-color": true},
	"token-usage import":           {"output": true, "lang": true, "no-color": true},
	"token-usage doctor":           {"output": true, "lang": true, "no-color": true},
	"token-usage gui":              {"lang": true, "no-color": true},
	"token-usage tray":             {"lang": true, "no-color": true},
	"token-usage statusline":       {"json": true, "output": true, "lang": true, "no-color": true},
	"token-usage bind":             {"json": true, "output": true, "lang": true, "no-color": true},
	"token-usage bind set":         {"lang": true, "no-color": true},
	"token-usage bind apply":       {"lang": true, "no-color": true},
	"token-usage bind rm":          {"lang": true, "no-color": true},
	"token-usage version":          {"lang": true, "no-color": true},
	"token-usage update":           {"lang": true, "no-color": true},
	"token-usage lang":             {"lang": true, "no-color": true},
	"token-usage completion":       {"lang": true, "no-color": true},
	"token-usage help":             {"lang": true, "no-color": true},
	"token-usage alias":            {"lang": true, "no-color": true},
	"token-usage alias install":    {"lang": true, "no-color": true},
	"token-usage alias uninstall":  {"lang": true, "no-color": true},
	"token-usage provider":         {"lang": true, "no-color": true},
	"token-usage provider add":     {"lang": true, "no-color": true},
	"token-usage provider list":    {"lang": true, "no-color": true},
	"token-usage provider remove":  {"lang": true, "no-color": true},
	"token-usage provider default": {"lang": true, "no-color": true},
	"token-usage provider enable":  {"lang": true, "no-color": true},
	"token-usage provider disable": {"lang": true, "no-color": true},
}

func visibleInheritedFlags(cmd *cobra.Command) *pflag.FlagSet {
	filtered := pflag.NewFlagSet("global", pflag.ContinueOnError)
	path := cmd.CommandPath()
	allowed := globalFlagAllowlist[path]
	if allowed == nil && strings.HasPrefix(path, "token-usage codex ") {
		allowed = map[string]bool{"json": true, "output": true, "lang": true, "no-color": true}
	}
	if allowed == nil && strings.HasPrefix(path, "token-usage agy ") {
		allowed = map[string]bool{"json": true, "output": true, "lang": true, "no-color": true}
	}
	if allowed == nil {
		cmd.InheritedFlags().VisitAll(func(f *pflag.Flag) { filtered.AddFlag(f) })
		return filtered
	}
	cmd.InheritedFlags().VisitAll(func(f *pflag.Flag) {
		if allowed[f.Name] {
			filtered.AddFlag(f)
		}
	})
	return filtered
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

		// Global Flags: management commands only show the flags they can
		// actually honour, so query-only options do not clutter every help.
		if cmd.HasInheritedFlags() {
			filtered := visibleInheritedFlags(cmd)
			if filtered.HasFlags() {
				fmt.Fprintf(w, "\n%s:\n", i18n.T("framework.global_flags"))
				fmt.Fprint(w, filtered.FlagUsages())
			}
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
