package cmd

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/emmmdty/token-usage/internal/fsutil"
	"github.com/emmmdty/token-usage/internal/i18n"
	"github.com/spf13/cobra"
)

// goos is a variable so tests can simulate platform-specific behavior.
var goos = runtime.GOOS

// rcFileFor maps a $SHELL value to the rc file the alias lives in.
func rcFileFor(shell, home string) string {
	if strings.Contains(shell, "zsh") {
		return filepath.Join(home, ".zshrc")
	}
	return filepath.Join(home, ".bashrc")
}

// checkAliasPlatform rejects the alias commands where they cannot do the
// right thing (no bash/zsh rc-file convention).
func checkAliasPlatform() error {
	if goos == "windows" {
		return fmt.Errorf("%s", i18n.T("error.alias.windows"))
	}
	return nil
}

var aliasCmd = &cobra.Command{
	Use:   "alias",
	Short: "Manage shell aliases",
	Long: `Manage the 'tu' shell alias for token-usage.

Use 'alias install' to add it to your shell rc file, or 'alias uninstall'
to remove it.`,
}

var aliasInstallCmd = &cobra.Command{
	Use:   "install",
	Short: "Install shell alias",
	Long: `Install the 'tu' shell alias for token-usage.

Detects your shell from $SHELL: zsh writes to ~/.zshrc, anything else to
~/.bashrc. Re-running replaces an existing 'tu' alias after confirmation.
Restart your terminal or re-source the rc file afterwards.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := checkAliasPlatform(); err != nil {
			return err
		}
		homeDir, err := os.UserHomeDir()
		if err != nil {
			return fmt.Errorf("%s", i18n.T("error.alias.home", err))
		}
		rcFile := rcFileFor(os.Getenv("SHELL"), homeDir)

		backupExisting := true
		if aliasExists(rcFile, "tu") {
			if !toolAliasExists(rcFile, "tu") {
				return fmt.Errorf("%s", i18n.T("error.alias.foreign_exists", rcFile))
			}
			fmt.Printf("%s", i18n.T("output.alias.already_exists", rcFile)+"\n")
			ok, err := promptYesNo(bufio.NewReader(os.Stdin), i18n.T("output.alias.overwrite"), false)
			if err != nil {
				return err
			}
			if !ok {
				fmt.Println(i18n.T("output.alias.cancelled"))
				return nil
			}
			// Replace the existing tool alias instead of appending a
			// second alias line (removeAlias already writes the backup).
			if err := removeAlias(rcFile, "tu"); err != nil {
				return err
			}
			backupExisting = false
		}

		if err := appendAliasAtomic(rcFile, backupExisting); err != nil {
			return err
		}

		fmt.Printf("%s", i18n.T("output.alias.added", rcFile)+"\n")
		fmt.Println(i18n.T("output.alias.restart", rcFile))

		return nil
	},
}

var aliasUninstallCmd = &cobra.Command{
	Use:   "uninstall",
	Short: "Uninstall shell alias",
	Long: `Remove the 'tu' shell alias (and its marker comment) from your rc file.

Detects your shell from $SHELL: zsh writes to ~/.zshrc, anything else to
~/.bashrc. Does nothing when the alias is not present.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := checkAliasPlatform(); err != nil {
			return err
		}
		homeDir, err := os.UserHomeDir()
		if err != nil {
			return fmt.Errorf("%s", i18n.T("error.alias.home", err))
		}
		rcFile := rcFileFor(os.Getenv("SHELL"), homeDir)

		if !toolAliasExists(rcFile, "tu") {
			fmt.Printf("%s", i18n.T("output.alias.not_found", rcFile)+"\n")
			return nil
		}

		if err := removeAlias(rcFile, "tu"); err != nil {
			return err
		}

		fmt.Printf("%s", i18n.T("output.alias.removed", rcFile)+"\n")
		fmt.Println(i18n.T("output.alias.restart", rcFile))
		return nil
	},
}

func readRCLines(rcFile string) ([]string, error) {
	data, err := os.ReadFile(rcFile)
	if err != nil {
		return nil, err
	}
	return splitRCLines(data), nil
}

// splitRCLines splits rc content without a maximum line length. bufio.Scanner
// silently stops on lines longer than 64KB, which previously caused alias
// uninstall to drop the remainder of a large rc file.
func splitRCLines(data []byte) []string {
	if len(data) == 0 {
		return nil
	}
	lines := strings.Split(string(data), "\n")
	if strings.HasSuffix(string(data), "\n") {
		lines = lines[:len(lines)-1]
	}
	for i := range lines {
		lines[i] = strings.TrimSuffix(lines[i], "\r")
	}
	return lines
}

func isAliasLine(line, alias string) bool {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || strings.HasPrefix(trimmed, "#") {
		return false
	}
	return strings.HasPrefix(trimmed, "alias "+alias+"=")
}

func isToolAliasLine(line, alias string) bool {
	trimmed := strings.TrimSpace(line)
	if !strings.HasPrefix(trimmed, "alias "+alias+"=") {
		return false
	}
	// Never match lines with shell chaining or indentation inside control blocks.
	if line != strings.TrimLeft(line, " \t") {
		return false
	}
	val := strings.TrimPrefix(trimmed, "alias "+alias+"=")
	return val == "'token-usage'" || val == `"token-usage"` || val == "token-usage"
}

func aliasExists(rcFile, alias string) bool {
	lines, err := readRCLines(rcFile)
	if err != nil {
		return false
	}
	for _, line := range lines {
		if isAliasLine(line, alias) {
			return true
		}
	}
	return false
}

// toolAliasExists reports whether the alias line was installed by this
// tool (it points at token-usage), so a user's own `alias tu=...` is never
// overwritten.
func toolAliasExists(rcFile, alias string) bool {
	lines, err := readRCLines(rcFile)
	if err != nil {
		return false
	}
	for _, line := range lines {
		if isToolAliasLine(line, alias) {
			return true
		}
	}
	return false
}

func appendAliasAtomic(rcFile string, backupExisting bool) error {
	const aliasBlock = "\n# token-usage alias\nalias tu='token-usage'\n"
	perm := os.FileMode(0644)
	var existing []byte

	info, err := os.Lstat(rcFile)
	if err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%s", i18n.T("error.fs.symlink", rcFile))
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%s", i18n.T("error.fs.not_regular", rcFile))
		}
		perm = info.Mode().Perm()
		existing, err = fsutil.ReadRegularNoFollow(rcFile, 4<<20)
		if err != nil {
			return err
		}
		if backupExisting {
			if err := fsutil.WriteFileAtomic(rcFile+".tu-bak", existing, perm); err != nil {
				return fmt.Errorf("%s", i18n.T("error.alias.backup", rcFile, err))
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}

	next := make([]byte, 0, len(existing)+len(aliasBlock))
	next = append(next, existing...)
	next = append(next, aliasBlock...)
	return fsutil.WriteFileAtomic(rcFile, next, perm)
}

func removeAlias(rcFile, alias string) error {
	info, err := os.Lstat(rcFile)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%s", i18n.T("error.fs.symlink", rcFile))
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s", i18n.T("error.fs.not_regular", rcFile))
	}
	perm := info.Mode().Perm()

	data, err := fsutil.ReadRegularNoFollow(rcFile, 4<<20)
	if err != nil {
		return err
	}

	// Back up the original content atomically before touching a user file.
	if err := fsutil.WriteFileAtomic(rcFile+".tu-bak", data, perm); err != nil {
		return fmt.Errorf("%s", i18n.T("error.alias.backup", rcFile, err))
	}

	// Preserve the original line ending style.
	newline := "\n"
	if strings.Contains(string(data), "\r\n") {
		newline = "\r\n"
	}

	lines := splitRCLines(data)

	var result []string
	for i, line := range lines {
		// Only remove exact standalone lines this tool installed, so a user's
		// own alias, commented line, or compound/if-block line is never touched.
		if isToolAliasLine(line, alias) {
			if i > 0 && len(result) > 0 && strings.TrimSpace(result[len(result)-1]) == "# token-usage alias" {
				result = result[:len(result)-1]
			}
			continue
		}
		result = append(result, line)
	}

	content := strings.Join(result, newline)
	if content != "" && !strings.HasSuffix(content, newline) {
		content += newline
	}

	return fsutil.WriteFileAtomic(rcFile, []byte(content), perm)
}

func init() {
	aliasCmd.AddCommand(aliasInstallCmd)
	aliasCmd.AddCommand(aliasUninstallCmd)
	rootCmd.AddCommand(aliasCmd)
}
