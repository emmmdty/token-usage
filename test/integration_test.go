package test

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
)

// buildCLIBinary compiles the real token-usage binary for end-to-end tests.
func buildCLIBinary(t *testing.T) string {
	t.Helper()
	binary := filepath.Join(t.TempDir(), "token-usage-test")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	buildCmd := exec.Command("go", "build", "-o", binary, "../cmd/token-usage/")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("failed to build binary: %v\n%s", err, out)
	}
	return binary
}

// isolatedCLIEnv returns a clean environment for the compiled binary so
// host-local agent configs, overrides, and tools cannot leak into tests.
func isolatedCLIEnv(t *testing.T, home string) []string {
	t.Helper()
	env := map[string]string{}
	for _, kv := range os.Environ() {
		if eq := strings.IndexByte(kv, '='); eq > 0 {
			env[kv[:eq]] = kv[eq+1:]
		}
	}
	for _, key := range []string{
		"XDG_DATA_HOME", "XDG_CONFIG_HOME", "CLAUDE_CONFIG_DIR", "CODEX_HOME",
		"DSH_HOME", "KIMI_CODE_HOME", "KIMI_SHARE_DIR", "MINIMAX_DATA_DIR",
		"ZCODE_DATA_BASE_DIR", "OPENCODE_CONFIG", "TOKEN_USAGE_AGY_BIN",
		"TOKEN_USAGE_REFRESH", "TOKEN_USAGE_LANG", "TOKEN_USAGE_CODEX_CACHE_DIR",
		"TOKEN_USAGE_DEBUG", "WSL_DISTRO_NAME", "WSL_INTEROP",
	} {
		delete(env, key)
	}
	env["HOME"] = home
	env["USERPROFILE"] = home
	if runtime.GOOS == "windows" {
		sysRoot := os.Getenv("SystemRoot")
		if sysRoot == "" {
			sysRoot = `C:\Windows`
		}
		env["PATH"] = filepath.Join(sysRoot, "System32") + string(os.PathListSeparator) +
			filepath.Join(sysRoot, "System32", "WindowsPowerShell", "v1.0")
	} else {
		// Keep standard system tools (ps/pgrep for process checks) visible,
		// but exclude host-local agent binaries such as ~/.local/bin and
		// /usr/local/bin from leaking into the hermetic test.
		env["PATH"] = strings.Join([]string{"/usr/bin", "/bin", "/usr/sbin", "/sbin"}, string(os.PathListSeparator))
	}
	env["LANG"] = "en_US.UTF-8"
	env["LC_ALL"] = "en_US.UTF-8"
	env["NO_COLOR"] = "1"
	env["TOKEN_USAGE_MASTER_PASSWORD"] = "ci-test-master-password"
	env["TOKEN_USAGE_KEYRING_DISABLED"] = "1"
	env["TOKEN_USAGE_CODEX_BIN"] = "/nonexistent/codex"
	keys := make([]string, 0, len(env))
	for key := range env {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	out := make([]string, 0, len(keys))
	for _, key := range keys {
		out = append(out, key+"="+env[key])
	}
	return out
}

// cliRun executes the binary with an isolated HOME and returns stdout,
// stderr and the exit code separately (so stream-sensitive assertions stay
// possible).
func cliRun(t *testing.T, binary string, home string, args ...string) (string, string, int) {
	t.Helper()
	cmd := exec.Command(binary, args...)
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	cmd.Env = isolatedCLIEnv(t, home)
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			t.Fatalf("failed to run %v: %v\nstdout:\n%s\nstderr:\n%s", args, err, stdout.String(), stderr.String())
		}
		return stdout.String(), stderr.String(), exitErr.ExitCode()
	}
	return stdout.String(), stderr.String(), 0
}

func TestCLIIntegration(t *testing.T) {
	binary := buildCLIBinary(t)

	out, _, code := cliRun(t, binary, t.TempDir(), "--help")
	if code != 0 {
		t.Fatalf("--help exited %d", code)
	}
	if !strings.Contains(out, "Token Usage") {
		t.Error("help output should contain 'Token Usage'")
	}
}

// A fresh install (no accounts, no credentials) must produce a valid empty
// JSON response with exit code 0 — not an error and not `null`.
func TestCLIQuotaJSONFreshHome(t *testing.T) {
	binary := buildCLIBinary(t)

	out, _, code := cliRun(t, binary, t.TempDir(), "--json")
	if code != 0 {
		t.Fatalf("--json exited %d, output:\n%s", code, out)
	}

	var resp struct {
		Version  string            `json:"version"`
		Accounts []json.RawMessage `json:"accounts"`
	}
	if err := json.Unmarshal([]byte(out), &resp); err != nil {
		t.Fatalf("quota --json did not print valid JSON: %v\n%s", err, out)
	}
	if resp.Version != "2" {
		t.Errorf("expected version 2, got %q", resp.Version)
	}
	if len(resp.Accounts) != 0 {
		t.Errorf("expected empty accounts, got %d entries", len(resp.Accounts))
	}
}

// Filtering by an unknown provider with no configured accounts is an error
// (exit 1) in the human-readable mode.
func TestCLIQuotaUnknownProviderExitsOne(t *testing.T) {
	binary := buildCLIBinary(t)

	out, _, code := cliRun(t, binary, t.TempDir(), "no-such-provider/unknown")
	if code != 1 {
		t.Fatalf("expected exit code 1, got %d, output:\n%s", code, out)
	}
}

func TestCLIProviderListFreshHome(t *testing.T) {
	binary := buildCLIBinary(t)

	out, _, code := cliRun(t, binary, t.TempDir(), "provider", "list")
	if code != 0 {
		t.Fatalf("provider list exited %d, output:\n%s", code, out)
	}
	if !strings.Contains(out, "OpenCode") {
		t.Errorf("expected OpenCode preset in provider list, got:\n%s", out)
	}
}

func TestCLIProviderBareIsReadOnlyList(t *testing.T) {
	binary := buildCLIBinary(t)
	home := t.TempDir()

	out, _, code := cliRun(t, binary, home, "provider")
	if code != 0 {
		t.Fatalf("provider exited %d, output:\n%s", code, out)
	}
	if !strings.Contains(out, "OpenCode") {
		t.Errorf("expected bare provider to list configured providers, got:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(home, ".config", "token-usage", "config.yaml")); !os.IsNotExist(err) {
		t.Fatalf("bare provider list created config.yaml: %v", err)
	}
}

func TestCLIProviderRemoveRequiresYes(t *testing.T) {
	binary := buildCLIBinary(t)
	home := t.TempDir()

	if _, _, code := cliRun(t, binary, home, "lang", "en"); code != 0 {
		t.Fatalf("failed to initialize isolated config")
	}
	_, stderr, code := cliRun(t, binary, home, "provider", "remove", "opencode")
	if code == 0 || !strings.Contains(stderr, "--yes") {
		t.Fatalf("provider remove without --yes: code=%d stderr=%q", code, stderr)
	}
	out, _, code := cliRun(t, binary, home, "provider", "remove", "opencode", "--yes")
	if code != 0 || !strings.Contains(strings.ToLower(out), "disabled") {
		t.Fatalf("provider remove --yes: code=%d out=%q", code, out)
	}
}

func TestCLIHelpUnknownExitsNonZero(t *testing.T) {
	binary := buildCLIBinary(t)
	out, stderr, code := cliRun(t, binary, t.TempDir(), "help", "no-such-topic")
	if code != 1 {
		t.Fatalf("help unknown exited %d, stdout=%q stderr=%q", code, out, stderr)
	}
	if !strings.Contains(stderr, "Unknown help topic") {
		t.Fatalf("expected localized error on stderr, got %q", stderr)
	}
}

// tu lang persists the language choice into the config file.
func TestCLILangSwitchPersists(t *testing.T) {
	binary := buildCLIBinary(t)
	home := t.TempDir()

	if _, _, code := cliRun(t, binary, home, "lang", "zh"); code != 0 {
		t.Fatalf("lang zh exited non-zero")
	}

	data, err := os.ReadFile(filepath.Join(home, ".config", "token-usage", "config.yaml"))
	if err != nil {
		t.Fatalf("config.yaml not created under isolated HOME: %v", err)
	}
	if !strings.Contains(string(data), "language: zh") {
		t.Errorf("expected 'language: zh' persisted in config, got:\n%s", data)
	}

	out, _, code := cliRun(t, binary, home, "lang")
	if code != 0 || !strings.Contains(out, "zh") {
		t.Errorf("expected 'lang' to report zh (code=%d), got:\n%s", code, out)
	}
}

// doctor must run all checks without crashing in a fresh environment. Its
// exit code depends on sandbox network access (0 all-pass, 1 on failures),
// but the report itself must always be printed.
func TestCLIDoctorFreshHome(t *testing.T) {
	binary := buildCLIBinary(t)

	out, _, code := cliRun(t, binary, t.TempDir(), "doctor")
	if code != 0 && code != 1 {
		t.Fatalf("doctor exited %d, output:\n%s", code, out)
	}
	if !strings.Contains(out, "Config") {
		t.Errorf("expected config check in doctor output, got:\n%s", out)
	}
}

// doctor is read-only: a fresh-home run must not create config.yaml.
func TestCLIDoctorFreshHomeDoesNotCreateConfig(t *testing.T) {
	binary := buildCLIBinary(t)
	home := t.TempDir()
	_, _, _ = cliRun(t, binary, home, "doctor")
	if _, err := os.Stat(filepath.Join(home, ".config", "token-usage", "config.yaml")); !os.IsNotExist(err) {
		t.Fatalf("doctor created config.yaml: %v", err)
	}
}

// New agy commands must work read-only in a fresh home and bare
// `tu agy --json` must keep its Antigravity quota-filter semantics.
func TestCLIAgyCommandsFreshHome(t *testing.T) {
	binary := buildCLIBinary(t)
	home := t.TempDir()

	out, _, code := cliRun(t, binary, home, "agy", "list")
	if code != 0 || !strings.Contains(out, "No agy accounts found") {
		t.Fatalf("agy list: code=%d out=%s", code, out)
	}
	out, _, code = cliRun(t, binary, home, "agy", "status")
	if code != 0 || !strings.Contains(out, "Active token file") {
		t.Fatalf("agy status: code=%d out=%s", code, out)
	}
	out, _, code = cliRun(t, binary, home, "agy", "--json")
	if code != 0 {
		t.Fatalf("agy --json exited %d: %s", code, out)
	}
	var resp struct {
		Version  string            `json:"version"`
		Accounts []json.RawMessage `json:"accounts"`
	}
	if err := json.Unmarshal([]byte(out), &resp); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, out)
	}
	if resp.Version != "2" || len(resp.Accounts) != 0 {
		t.Fatalf("unexpected quota json: %+v", resp)
	}
	if _, err := os.Stat(filepath.Join(home, ".gemini")); !os.IsNotExist(err) {
		t.Fatalf("read-only agy commands created ~/.gemini: %v", err)
	}
}

// New Codex account commands must work read-only in a fresh home and bare
// `tu codex --json` must keep its quota-filter semantics.
func TestCLICodexCommandsFreshHome(t *testing.T) {
	binary := buildCLIBinary(t)
	home := t.TempDir()

	out, _, code := cliRun(t, binary, home, "codex", "list")
	if code != 0 || !strings.Contains(out, "No Codex accounts found") {
		t.Fatalf("codex list: code=%d out=%s", code, out)
	}
	out, _, code = cliRun(t, binary, home, "codex", "status")
	if code != 0 || !strings.Contains(out, "Active auth file") {
		t.Fatalf("codex status: code=%d out=%s", code, out)
	}
	out, _, code = cliRun(t, binary, home, "codex", "--json")
	if code != 0 {
		t.Fatalf("codex --json exited %d: %s", code, out)
	}
	var resp struct {
		Version  string            `json:"version"`
		Accounts []json.RawMessage `json:"accounts"`
	}
	if err := json.Unmarshal([]byte(out), &resp); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, out)
	}
	if resp.Version != "2" || len(resp.Accounts) != 0 {
		t.Fatalf("unexpected quota json: %+v", resp)
	}
	if _, err := os.Stat(filepath.Join(home, ".codex")); !os.IsNotExist(err) {
		t.Fatalf("read-only Codex commands created ~/.codex: %v", err)
	}
}

// Codex session sharing commands work end-to-end and dry-run is read-only.
func TestCLICodexSessionCommands(t *testing.T) {
	binary := buildCLIBinary(t)
	home := t.TempDir()

	out, _, code := cliRun(t, binary, home, "codex", "sessions", "status", "--json")
	if code != 0 {
		t.Fatalf("sessions status exited %d: %s", code, out)
	}
	var status map[string]interface{}
	if err := json.Unmarshal([]byte(out), &status); err != nil {
		t.Fatalf("sessions status invalid JSON: %v\n%s", err, out)
	}
	if _, ok := status["codex_home"]; !ok {
		t.Fatalf("sessions status JSON missing codex_home: %s", out)
	}
	if _, err := os.Stat(filepath.Join(home, ".codex")); !os.IsNotExist(err) {
		t.Fatalf("sessions status created ~/.codex: %v", err)
	}
	out, _, code = cliRun(t, binary, home, "codex", "unscope", "--dry-run", "--json")
	if code != 0 {
		t.Fatalf("unscope dry-run exited %d: %s", code, out)
	}
	if _, err := os.Stat(filepath.Join(home, ".codex")); !os.IsNotExist(err) {
		t.Fatalf("unscope dry-run created ~/.codex: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".config", "token-usage", "codex", "session-backups")); !os.IsNotExist(err) {
		t.Fatalf("unscope dry-run created backups: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".config", "token-usage", "config.yaml")); !os.IsNotExist(err) {
		t.Fatalf("read-only codex commands created config.yaml: %v", err)
	}
	out, _, code = cliRun(t, binary, home, "import", "--dry-run")
	if code != 0 {
		t.Fatalf("import --dry-run exited %d: %s", code, out)
	}
	out, _, code = cliRun(t, binary, home, "provider", "list")
	if code != 0 {
		t.Fatalf("provider list exited %d: %s", code, out)
	}
	out, _, code = cliRun(t, binary, home, "ls")
	if code != 0 {
		t.Fatalf("account ls exited %d: %s", code, out)
	}
	out, _, code = cliRun(t, binary, home, "export")
	if code != 0 {
		t.Fatalf("account export exited %d: %s", code, out)
	}
	if _, err := os.Stat(filepath.Join(home, ".config", "token-usage", "config.yaml")); !os.IsNotExist(err) {
		t.Fatalf("read-only commands created config.yaml: %v", err)
	}

	// The write path intentionally refuses while any Codex process owned by
	// this user is alive. On developer machines that run Codex alongside the
	// tests, skip the write portion instead of treating the safety refusal as
	// a product failure; CI has no host Codex process and exercises it fully.
	out, _, code = cliRun(t, binary, home, "codex", "status", "--json")
	if code != 0 {
		t.Fatalf("codex status exited %d: %s", code, out)
	}
	var hostStatus struct {
		Processes []json.RawMessage `json:"processes"`
	}
	if err := json.Unmarshal([]byte(out), &hostStatus); err != nil {
		t.Fatalf("codex status invalid JSON: %v\n%s", err, out)
	}
	if len(hostStatus.Processes) > 0 {
		t.Skipf("host has %d running Codex process(es); write-path integration needs a quiet host", len(hostStatus.Processes))
	}

	// Create one scoped rollout under the isolated HOME.
	sessDir := filepath.Join(home, ".codex", "sessions", "2026", "12", "16")
	if err := os.MkdirAll(sessDir, 0700); err != nil {
		t.Fatal(err)
	}
	firstLine := `{"timestamp":"2026-12-16T10:00:00Z","type":"session_meta","payload":{"id":"33333333-3333-3333-3333-333333333333","session_id":"33333333-3333-3333-3333-333333333333","cwd":"/tmp","originator":"cli","cli_version":"0.177.4","source":"cli","model_provider":"openai","account_scoped":true,"creator_user_id":"u-int","creator_account_id":"a-int"}}` + "\n"
	rest := `{"timestamp":"2026-12-16T10:00:01Z","type":"response_item","payload":{"text":"CANARY-INTEGRATION-TOKEN"}}` + "\n"
	rollout := filepath.Join(sessDir, "rollout-2026-12-16T10-00-00-33333333-3333-3333-3333-333333333333.jsonl")
	original := []byte(firstLine + rest)
	if err := os.WriteFile(rollout, original, 0600); err != nil {
		t.Fatal(err)
	}

	// Non-interactive modification without --yes fails and writes nothing.
	_, stderr, code := cliRun(t, binary, home, "codex", "unscope", "--all")
	if code == 0 {
		t.Fatalf("unscope without --yes unexpectedly succeeded: %s", stderr)
	}
	if got, _ := os.ReadFile(rollout); string(got) != string(original) {
		t.Fatal("refused unscope modified rollout")
	}

	out, stderr, code = cliRun(t, binary, home, "codex", "unscope", "--all", "--yes", "--json")
	if code != 0 {
		t.Fatalf("unscope exited %d: %s\n%s", code, out, stderr)
	}
	if strings.Contains(out, "CANARY-INTEGRATION-TOKEN") || strings.Contains(stderr, "CANARY-INTEGRATION-TOKEN") {
		t.Fatal("unscope output leaked session content")
	}
	var unscopeResp struct {
		Changed  int    `json:"changed"`
		BackupID string `json:"backup_id"`
	}
	if err := json.Unmarshal([]byte(out), &unscopeResp); err != nil || unscopeResp.Changed != 1 || unscopeResp.BackupID == "" {
		t.Fatalf("unexpected unscope response: %v\n%s", err, out)
	}
	modified, err := os.ReadFile(rollout)
	if err != nil {
		t.Fatal(err)
	}
	if len(modified) != len(original) {
		t.Fatalf("unscope changed rollout size: %d != %d", len(modified), len(original))
	}
	if strings.Contains(string(modified[:len(firstLine)]), "account_scoped") {
		t.Fatal("unscope left account_scoped in first line")
	}
	if string(modified[len(firstLine):]) != rest {
		t.Fatal("unscope changed bytes after first line")
	}

	out, _, code = cliRun(t, binary, home, "codex", "restore", "--all", "--yes", "--json")
	if code != 0 {
		t.Fatalf("restore exited %d: %s", code, out)
	}
	var restoreResp struct {
		Changed  int    `json:"changed"`
		BackupID string `json:"backup_id"`
	}
	if err := json.Unmarshal([]byte(out), &restoreResp); err != nil || restoreResp.Changed != 1 || restoreResp.BackupID != unscopeResp.BackupID {
		t.Fatalf("unexpected restore response: %v\n%s", err, out)
	}
	if got, _ := os.ReadFile(rollout); string(got) != string(original) {
		t.Fatal("restore did not restore exact original bytes")
	}
}
