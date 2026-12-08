package cmd

import (
	"fmt"
	"os"

	"github.com/emmmdty/token-usage/internal/i18n"
	"github.com/spf13/cobra"
)

// completionCmd replaces cobra's auto-generated English-only completion
// command so the help stays bilingual.
var completionCmd = &cobra.Command{
	Use:   "completion [bash|zsh|fish|powershell]",
	Short: "Generate shell completion script",
	Long: `Generate a shell completion script and print it to stdout.

Load it in your shell, for example:
  token-usage completion zsh > "${fpath[1]}/_token-usage"`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		switch args[0] {
		case "bash":
			return rootCmd.GenBashCompletionV2(os.Stdout, true)
		case "zsh":
			return rootCmd.GenZshCompletion(os.Stdout)
		case "fish":
			return rootCmd.GenFishCompletion(os.Stdout, true)
		case "powershell":
			return rootCmd.GenPowerShellCompletionWithDesc(os.Stdout)
		default:
			return fmt.Errorf("%s", i18n.T("error.completion.unsupported", args[0]))
		}
	},
}

func init() {
	rootCmd.CompletionOptions.DisableDefaultCmd = true
	rootCmd.AddCommand(completionCmd)
}
