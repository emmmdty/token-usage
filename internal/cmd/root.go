// Package cmd implements the token-usage CLI commands (cobra tree, output
// rendering and interactive flows).
package cmd

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"errors"
	"github.com/emmmdty/token-usage/internal/auth"
	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/envutil"
	"github.com/emmmdty/token-usage/internal/fsutil"
	"github.com/emmmdty/token-usage/internal/i18n"
	"github.com/emmmdty/token-usage/internal/provider"
	"github.com/emmmdty/token-usage/internal/tui"
	"github.com/emmmdty/token-usage/internal/version"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

var (
	jsonOutput      bool
	account         string
	outputFile      string
	noColor         bool
	langFlag        string
	refreshCache    bool
	cachedOnly      bool
	quietRefresh    bool
	updateCheckOnly bool
)

var rootCmd = &cobra.Command{
	Use:     "token-usage [provider|account|provider/account]",
	Aliases: []string{"tu"},
	Short:   "Multi-provider AI coding tool usage monitor",
	Long: `Token Usage — monitor quota usage across AI coding providers.

Providers are grouped by billing model: Coding Plan, Token Plan
subscriptions, then pay-as-you-go balances. Vendor names stay complete
(Kimi, MiniMax, Moonshot, DeepSeek, ...), and each section is sorted
alphabetically.`,
	Version: version.Version,
	Args:    cobra.MaximumNArgs(1),
	PersistentPreRun: func(cmd *cobra.Command, args []string) {
		provider.SetForceRefresh(refreshCache)
		if noColor || outputFile != "" || os.Getenv("NO_COLOR") != "" || !term.IsTerminal(int(os.Stdout.Fd())) {
			tui.DisableColor()
		}
	},
	RunE: func(cmd *cobra.Command, args []string) error {
		filter := account
		if len(args) > 0 {
			filter = args[0]
		}
		return runQuotaOverview(filter, jsonOutput, outputFile)
	},
	SilenceUsage:  true,
	SilenceErrors: true,
}

func Execute() error {
	// Resolve language before cobra runs (needed for --help which skips
	// PersistentPreRun). Cobra has not parsed flags yet, so scan the raw
	// arguments for --lang first; otherwise the per-run override is lost
	// and the config/system language always wins.
	if langFlag == "" {
		langFlag = preScanLangFlag(os.Args[1:])
	}
	resolveLanguage()
	return rootCmd.Execute()
}

// preScanLangFlag finds --lang/--lang=value before cobra parses flags.
// Arguments after "--" are positional and are ignored.
func preScanLangFlag(args []string) string {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			break
		}
		if arg == "--lang" {
			if i+1 < len(args) {
				return args[i+1]
			}
			return ""
		}
		if strings.HasPrefix(arg, "--lang=") {
			return strings.TrimPrefix(arg, "--lang=")
		}
	}
	return ""
}

func writeOutput(content string) error {
	if outputFile != "" {
		return fsutil.WriteFileAtomic(outputFile, []byte(content), 0600)
	}
	_, err := os.Stdout.WriteString(content)
	return err
}

var versionCmd = &cobra.Command{
	Use:   "version",
	Short: "Show version information",
	Long:  "Print the token-usage version, commit and build date.",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return writeOutput(version.GetVersionInfo() + "\n")
	},
}

type githubRelease struct {
	TagName string `json:"tag_name"`
	Assets  []struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
	} `json:"assets"`
}

// updateInfo is the shared result of checking for a newer release, used by
// both the CLI updater and the GUI update endpoints.
type updateInfo struct {
	Current         string
	Latest          string
	ReleaseTag      string
	UpdateAvailable bool
	UpToDate        bool
	SkippedNewer    bool
	release         *githubRelease
}

func checkForUpdate() (updateInfo, error) {
	release, err := getLatestRelease()
	if err != nil {
		return updateInfo{}, err
	}
	info := updateInfo{
		Current:    strings.TrimPrefix(version.Version, "v"),
		Latest:     strings.TrimPrefix(release.TagName, "v"),
		ReleaseTag: release.TagName,
		release:    release,
	}
	switch {
	case info.Latest == info.Current:
		info.UpToDate = true
	case !isNewerVersion(info.Latest, info.Current):
		info.SkippedNewer = true
	default:
		info.UpdateAvailable = true
	}
	return info, nil
}

func installUpdate(info updateInfo, out io.Writer) error {
	if out == nil {
		out = io.Discard
	}
	release := info.release
	if release == nil {
		return fmt.Errorf("%s", i18n.T("error.update.failed_check", "missing release metadata"))
	}

	// A previous Windows update may have left the old binary behind
	// because it was still running at the time; remove it only when
	// actually installing (never during `update --check`).
	if exe, err := os.Executable(); err == nil {
		_ = os.Remove(exe + ".old")
	}

	binaryURL, err := getBinaryURL(release)
	if err != nil {
		if len(release.Assets) == 0 {
			return fmt.Errorf("%s", i18n.T("error.update.no_assets", release.TagName))
		}
		return fmt.Errorf("%s", i18n.T("error.update.no_binary", runtime.GOOS, runtime.GOARCH, err))
	}

	checksumURL, err := getChecksumURL(release)
	if err != nil {
		return err
	}
	expected, err := downloadChecksum(checksumURL, filepath.Base(binaryURL))
	if err != nil {
		return fmt.Errorf("%s", i18n.T("error.update.checksum_download", err))
	}

	fmt.Fprintf(out, "%s", i18n.T("output.update.downloading", filepath.Base(binaryURL))+"\n")

	tmpFile, err := downloadBinary(binaryURL)
	if err != nil {
		return fmt.Errorf("%s", i18n.T("error.update.download_failed", err))
	}
	defer func() { _ = os.Remove(tmpFile) }()

	actual, err := fileSHA256(tmpFile)
	if err != nil {
		return fmt.Errorf("%s", i18n.T("error.update.checksum_failed", filepath.Base(binaryURL)))
	}
	if !strings.EqualFold(actual, expected) {
		return fmt.Errorf("%s", i18n.T("error.update.checksum_failed", filepath.Base(binaryURL)))
	}

	execPath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("%s", i18n.T("error.update.no_executable", err))
	}
	// Resolve symlinks so we replace the real binary, not the link.
	if resolved, err := filepath.EvalSymlinks(execPath); err == nil {
		execPath = resolved
	}

	if err := os.Chmod(tmpFile, 0755); err != nil {
		return fmt.Errorf("%s", i18n.T("error.update.perm_failed", err))
	}

	if err := replaceBinary(tmpFile, execPath); err != nil {
		return fmt.Errorf("%s", i18n.T("error.update.replace_failed", err))
	}

	fmt.Fprintf(out, "%s", i18n.T("output.update.success", info.Latest)+"\n")
	return nil
}

var updateCmd = &cobra.Command{
	Use:   "update",
	Short: "Check for and install updates",
	Long: `Check GitHub Releases for a newer version and self-update.

When a newer release exists, the matching platform binary is downloaded
from GitHub Releases and replaces the running executable. Downgrades are
skipped. If the GitHub API rate limit is hit, install the gh CLI, set
GITHUB_TOKEN, or wait for the limit to reset.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		fmt.Printf("%s", i18n.T("output.update.current_version", version.Version)+"\n")
		fmt.Println(i18n.T("output.update.checking"))

		info, err := checkForUpdate()
		if err != nil {
			return fmt.Errorf("%s", i18n.T("error.update.failed_check", err))
		}

		if info.UpToDate {
			fmt.Println(i18n.T("output.update.up_to_date"))
			return nil
		}
		if info.SkippedNewer {
			fmt.Printf("%s", i18n.T("output.update.newer_skip", info.Current, info.Latest)+"\n")
			return nil
		}

		fmt.Printf("%s", i18n.T("output.update.available", info.Latest, info.Current)+"\n")
		if updateCheckOnly {
			return nil
		}
		return installUpdate(info, os.Stdout)
	},
}

func getGitHubToken() string {
	if token := os.Getenv("GITHUB_TOKEN"); token != "" {
		return token
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "gh", "auth", "token")
	cmd.Env = envutil.SanitizedEnv(nil)
	out, err := cmd.Output()
	if err == nil {
		return strings.TrimSpace(string(out))
	}
	return ""
}

func doGitHubRequest(url string, token string) (*http.Response, error) {
	client := &http.Client{Timeout: 15 * time.Second}
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github.v3+json")
	req.Header.Set("User-Agent", "token-usage/"+version.Version)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return client.Do(req)
}

func getLatestRelease() (*githubRelease, error) {
	token := getGitHubToken()

	// Try releases/latest
	resp, err := doGitHubRequest("https://api.github.com/repos/emmmdty/token-usage/releases/latest", token)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusOK {
		var release githubRelease
		if err := json.NewDecoder(resp.Body).Decode(&release); err != nil {
			return nil, err
		}
		return &release, nil
	}

	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusUnauthorized {
		return nil, errors.New(i18n.T("error.update.rate_limited"))
	}

	// Fallback: list tags
	resp2, err := doGitHubRequest("https://api.github.com/repos/emmmdty/token-usage/tags?per_page=10", token)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp2.Body.Close() }()

	if resp2.StatusCode == http.StatusOK {
		var tags []struct {
			Name string `json:"name"`
		}
		if err := json.NewDecoder(resp2.Body).Decode(&tags); err == nil && len(tags) > 0 {
			// Tags have no release assets; report the version only.
			return &githubRelease{TagName: tags[0].Name}, nil
		}
	}

	return nil, fmt.Errorf("%s", i18n.T("error.update.http_error", resp.StatusCode))
}

// isNewerVersion reports whether latest is strictly newer than current,
// comparing dot-separated numeric segments (e.g. 0.3.0 > 0.2.1).
func isNewerVersion(latest, current string) bool {
	parse := func(v string) []int {
		var out []int
		for _, part := range strings.Split(v, ".") {
			n := 0
			for _, r := range part {
				if r < '0' || r > '9' {
					break
				}
				n = n*10 + int(r-'0')
			}
			out = append(out, n)
		}
		return out
	}

	l, c := parse(latest), parse(current)
	maxLen := len(l)
	if len(c) > maxLen {
		maxLen = len(c)
	}
	for i := 0; i < maxLen; i++ {
		var lv, cv int
		if i < len(l) {
			lv = l[i]
		}
		if i < len(c) {
			cv = c[i]
		}
		if lv != cv {
			return lv > cv
		}
	}
	return false
}

// replaceBinary installs tmpFile at execPath. On Windows the running binary
// cannot be overwritten, so the old one is moved aside and removed later.
// On Unix a plain rename works even while running.
func replaceBinary(tmpFile, execPath string) error {
	err := os.Rename(tmpFile, execPath)
	if err == nil {
		return nil
	}

	if runtime.GOOS == "windows" {
		// Move the running binary aside, then put the new one in place.
		old := execPath + ".old"
		_ = os.Remove(old)
		if err := os.Rename(execPath, old); err != nil {
			return fmt.Errorf("%s", i18n.T("error.update.move_current", err))
		}
		if err := os.Rename(tmpFile, execPath); err != nil {
			// Try to restore.
			_ = os.Rename(old, execPath)
			return fmt.Errorf("%s", i18n.T("error.update.install_new", err))
		}
		_ = os.Remove(old) // may fail while running; cleaned up on next run
		return nil
	}

	return fmt.Errorf("%w", err)
}

func getBinaryURL(release *githubRelease) (string, error) {
	goos := runtime.GOOS
	goarch := runtime.GOARCH

	var suffix string
	if goos == "windows" {
		suffix = ".exe"
	}

	// Match naming pattern from .goreleaser.yml
	// e.g. token-usage_linux_amd64, token-usage_darwin_arm64, token-usage_windows_amd64.exe
	target := fmt.Sprintf("token-usage_%s_%s%s", goos, goarch, suffix)

	for _, asset := range release.Assets {
		if asset.Name == target {
			return asset.BrowserDownloadURL, nil
		}
	}
	return "", fmt.Errorf("%s", i18n.T("error.update.no_binary_release", goos, goarch, release.TagName))
}

func getChecksumURL(release *githubRelease) (string, error) {
	for _, asset := range release.Assets {
		if asset.Name == "checksums.txt" {
			return asset.BrowserDownloadURL, nil
		}
	}
	return "", fmt.Errorf("%s", i18n.T("error.update.checksum_missing", release.TagName))
}

// downloadChecksum fetches checksums.txt and returns the SHA-256 for asset.
func downloadChecksum(url, asset string) (string, error) {
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%s", i18n.T("error.update.download_status", resp.StatusCode))
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(string(body), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		name := strings.TrimPrefix(strings.TrimPrefix(fields[1], "*"), "./")
		if name == asset {
			return strings.ToLower(fields[0]), nil
		}
	}
	return "", fmt.Errorf("%s", i18n.T("error.update.checksum_entry", asset))
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func downloadBinary(url string) (string, error) {
	client := &http.Client{Timeout: 120 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%s", i18n.T("error.update.download_status", resp.StatusCode))
	}

	// Prefer a temp file in the executable's directory so the final rename
	// cannot fail with a cross-device link error.
	dir := ""
	if execPath, err := os.Executable(); err == nil {
		dir = filepath.Dir(execPath)
	}
	if dir == "" {
		dir = os.TempDir()
	}

	tmpFile, err := os.CreateTemp(dir, ".token-usage-update-*")
	if err != nil {
		// Fall back to the system temp dir if the install dir is not writable.
		tmpFile, err = os.CreateTemp("", "token-usage-update-*")
		if err != nil {
			return "", err
		}
	}

	if _, err := io.Copy(tmpFile, resp.Body); err != nil {
		_ = tmpFile.Close()
		_ = os.Remove(tmpFile.Name())
		return "", err
	}

	if err := tmpFile.Close(); err != nil {
		_ = os.Remove(tmpFile.Name())
		return "", err
	}

	return tmpFile.Name(), nil
}

func init() {
	rootCmd.PersistentFlags().BoolVarP(&jsonOutput, "json", "j", false, "JSON output")
	rootCmd.PersistentFlags().StringVarP(&account, "account", "n", "", "account or provider/account to query")
	rootCmd.PersistentFlags().StringVarP(&outputFile, "output", "o", "", "output to file")
	rootCmd.PersistentFlags().BoolVar(&noColor, "no-color", false, "disable color output")
	rootCmd.PersistentFlags().BoolVar(&refreshCache, "refresh", false, "bypass short-lived quota caches")
	rootCmd.PersistentFlags().BoolVarP(&cachedOnly, "cached", "c", false, "show the cached quota snapshot immediately without network requests")
	rootCmd.PersistentFlags().BoolVar(&quietRefresh, "quiet-refresh", false, "silently refresh the local quota snapshot cache")
	_ = rootCmd.PersistentFlags().MarkHidden("quiet-refresh")
	rootCmd.PersistentFlags().StringVar(&langFlag, "lang", "", "set display language (en|zh) for this run")
	rootCmd.ValidArgsFunction = completeUnifiedAccountArgs(false)
	updateCmd.Flags().BoolVar(&updateCheckOnly, "check", false, i18n.T("flag.check"))
	rootCmd.AddCommand(versionCmd)
	rootCmd.AddCommand(updateCmd)
}

func configureAuthFromConfig(cfg *config.Config) {
	auth.SetUseMasterPassword(cfg.UseMasterPassword)
}

var getConfigPath = func() (string, error) {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(homeDir, ".config", "token-usage", "config.yaml"), nil
}
