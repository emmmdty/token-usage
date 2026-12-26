package localtools

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/emmmdty/token-usage/internal/config"
)

func testHome(t *testing.T) string {
	t.Helper()
	oldKeychain := readClaudeKeychain
	readClaudeKeychain = func() ([]byte, error) { return nil, os.ErrNotExist }
	t.Cleanup(func() { readClaudeKeychain = oldKeychain })
	home := t.TempDir()
	t.Setenv("HOME", home)
	// os.UserHomeDir reads USERPROFILE on Windows; without it these tests
	// scan the real runner profile and see no fixtures.
	t.Setenv("USERPROFILE", home)
	for _, key := range []string{"XDG_DATA_HOME", "XDG_CONFIG_HOME", "OPENCODE_CONFIG", "CLAUDE_CONFIG_DIR", "CODEX_HOME", "DSH_HOME", "MINIMAX_DATA_DIR", "ZCODE_DATA_BASE_DIR", "KIMI_CODE_HOME", "KIMI_SHARE_DIR"} {
		t.Setenv(key, "")
	}
	return home
}

func TestOpenCodeAuthScanAndResolve(t *testing.T) {
	home := testHome(t)
	authPath := filepath.Join(home, ".local", "share", "opencode", "auth.json")
	if err := os.MkdirAll(filepath.Dir(authPath), 0o700); err != nil {
		t.Fatal(err)
	}
	auth := map[string]map[string]string{
		"opencode-go": {"type": "api", "key": "oc_sk_old_123456"},
		"deepseek":    {"type": "api", "key": "sk-deepseek-abcdef"},
	}
	data, _ := json.Marshal(auth)
	if err := os.WriteFile(authPath, data, 0o600); err != nil {
		t.Fatal(err)
	}

	cands, _ := Scan(ScanOptions{})
	if len(cands) < 2 {
		t.Fatalf("expected OpenCode candidates, got %d", len(cands))
	}
	var ref string
	for _, c := range cands {
		if c.Target.ProviderID == "opencode" {
			ref = c.LocalRef
			if c.AccountName() != "local" {
				t.Errorf("opencode account name = %q, want local", c.AccountName())
			}
		}
	}
	if ref == "" {
		t.Fatal("no opencode candidate")
	}
	secret, _, err := Resolve(config.Account{LocalTool: "opencode", LocalRef: ref, LocalHome: home})
	if err != nil || secret != "oc_sk_old_123456" {
		t.Fatalf("resolve = %q, %v", secret, err)
	}

	// Rotating the key in auth.json must be visible on the next resolve.
	auth["opencode-go"]["key"] = "oc_sk_new_654321"
	data, _ = json.Marshal(auth)
	if err := os.WriteFile(authPath, data, 0o600); err != nil {
		t.Fatal(err)
	}
	secret, _, err = Resolve(config.Account{LocalTool: "opencode", LocalRef: ref, LocalHome: home})
	if err != nil || secret != "oc_sk_new_654321" {
		t.Fatalf("rotated resolve = %q, %v", secret, err)
	}
}

func TestOpenCodeHintUsesRenamedLabelsOnly(t *testing.T) {
	cases := []struct {
		id    string
		label string
		want  string
	}{
		{"opencode-go", "emmmmdty", "emmmmdty"},
		{"opencode-go", "2318097078", "2318097078"},
		{"opencode-go", "emmmtjk", "emmmtjk"},
		{"opencode-go", "API key", ""},
		{"opencode-go", "OpenCode Go 3", ""},
		{"opencode-go", "opencode-go", ""},
		{"opencode-go", "user@example.com", "user@example.com"},
		{"minimax-cn-coding-plan", "MiniMax Token Plan (minimax.cn)", ""},
		{"minimax-cn-coding-plan", "team-minimax", "team-minimax"},
		{"moonshotai-cn", "Moonshot AI (China)", ""},
	}
	for _, tc := range cases {
		got := openCodeHint(openCodeCredential{IntegrationID: tc.id, Label: tc.label})
		if got != tc.want {
			t.Errorf("openCodeHint(%q, %q) = %q, want %q", tc.id, tc.label, got, tc.want)
		}
	}
}

func TestOpenCodeV2ExportPrecedesLegacyAuth(t *testing.T) {
	home := t.TempDir()
	authPath := filepath.Join(home, ".local", "share", "opencode", "auth.json")
	dbPath := filepath.Join(home, ".local", "share", "opencode", "opencode.db")
	authEntries := []openCodeCredential{
		{ID: "opencode-go", IntegrationID: "opencode-go", Label: "opencode-go", Secret: "stale-auth-key", Type: string(KindAPIKey), Active: true},
		{ID: "minimax-cn", IntegrationID: "minimax-cn", Label: "minimax-cn", Secret: "auth-only-key", Type: string(KindAPIKey), Active: true},
	}
	dbEntries := []openCodeCredential{
		{ID: "cred_old", IntegrationID: "opencode-go", Label: "emmmmdty", Secret: "old-key", Type: string(KindAPIKey), Active: false},
		{ID: "cred_new", IntegrationID: "opencode-go", Label: "emmmtjk", Secret: "new-key", Type: string(KindAPIKey), Active: true},
		{ID: "cred_mm", IntegrationID: "minimax-cn", Label: "API key", Secret: "db-mm-key", Type: string(KindAPIKey), Active: true},
	}

	seen := map[string]bool{}
	cands := openCodeCredentialCandidates(home, authPath, dbPath, authEntries, dbEntries, true, seen)
	if len(cands) != 3 {
		t.Fatalf("expected 3 candidates from v2 DB, got %d: %+v", len(cands), cands)
	}
	for _, c := range cands {
		if c.LocalRef == "auth:opencode-go" || c.Secret == "stale-auth-key" {
			t.Fatalf("stale auth.json entry shadowed v2 DB: %+v", c)
		}
		if c.SourcePath != dbPath {
			t.Errorf("source path = %q, want %q", c.SourcePath, dbPath)
		}
	}
	names := map[string]bool{}
	for _, c := range cands {
		names[c.AccountName()] = true
	}
	for _, want := range []string{"emmmmdty", "emmmtjk", "OpenCode"} {
		if !names[want] {
			t.Errorf("missing account name %q in %+v", want, names)
		}
	}

	// Without a v2 export, legacy auth.json is still the fallback.
	seen = map[string]bool{}
	fallback := openCodeCredentialCandidates(home, authPath, dbPath, authEntries[:1], nil, false, seen)
	if len(fallback) != 1 || fallback[0].LocalRef != "auth:opencode-go" {
		t.Fatalf("legacy auth fallback = %+v", fallback)
	}
}

func TestDSHScanAndResolve(t *testing.T) {
	home := testHome(t)
	dsh := filepath.Join(home, ".dsh")
	if err := os.MkdirAll(dsh, 0o700); err != nil {
		t.Fatal(err)
	}
	yaml := `version: 1
records:
  deepseek-account-platform/default:
    kind: grant
    payload:
      token: dsh-token
refs:
  OPENCODE_GO_API_KEY: oc_sk_dsh
`
	if err := os.WriteFile(filepath.Join(dsh, ".credentials.yaml"), []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	cands, _ := Scan(ScanOptions{})
	var found bool
	for _, c := range cands {
		if c.Tool != "dsh" {
			continue
		}
		found = true
		secret, _, err := Resolve(config.Account{LocalTool: "dsh", LocalRef: c.LocalRef, LocalHome: home})
		if err != nil || secret != c.Secret {
			t.Errorf("resolve %s = %q, %v; want %q", c.LocalRef, secret, err, c.Secret)
		}
	}
	if !found {
		t.Fatal("no DSH candidate")
	}
}

func TestDSHResolveChecksAllHomes(t *testing.T) {
	home := testHome(t)
	envHome := t.TempDir()
	t.Setenv("DSH_HOME", envHome)
	if err := os.WriteFile(filepath.Join(envHome, ".credentials.yaml"), []byte(`version: 1
refs:
  OTHER_API_KEY: other
`), 0o600); err != nil {
		t.Fatal(err)
	}
	dsh := filepath.Join(home, ".dsh")
	if err := os.MkdirAll(dsh, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dsh, ".credentials.yaml"), []byte(`version: 1
refs:
  OPENCODE_GO_API_KEY: oc_sk_from_home
`), 0o600); err != nil {
		t.Fatal(err)
	}

	secret, kind, err := Resolve(config.Account{LocalTool: "dsh", LocalRef: "ref:OPENCODE_GO_API_KEY", LocalHome: home})
	if err != nil || secret != "oc_sk_from_home" || kind != KindAPIKey {
		t.Fatalf("resolve = %q, %v, %v", secret, kind, err)
	}
}

func TestOpenCodeCustomProviderKeepsBaseURL(t *testing.T) {
	home := testHome(t)
	cfgPath := filepath.Join(home, ".config", "opencode", "opencode.json")
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o700); err != nil {
		t.Fatal(err)
	}
	raw := `{"provider":{"lmstudio":{"name":"LM Studio","options":{"apiKey":"sk-local","baseURL":"http://127.0.0.1:1234/v1/"}}}}`
	if err := os.WriteFile(cfgPath, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}

	cands, _ := ScanTools([]string{"opencode"}, ScanOptions{})
	for _, c := range cands {
		if c.Target.ProviderID != "lmstudio" {
			continue
		}
		if !c.Supported || c.Target.QueryType != "openai-compatible" || c.Target.BaseURL != "http://127.0.0.1:1234/v1" {
			t.Fatalf("unexpected target: %+v", c.Target)
		}
		return
	}
	t.Fatal("custom OpenCode provider was not discovered")
}

func TestNativeScannersDoNotLeak(t *testing.T) {
	home := testHome(t)
	claudeDir := filepath.Join(home, ".claude")
	codexDir := filepath.Join(home, ".codex")
	if err := os.MkdirAll(claudeDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(codexDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(claudeDir, ".credentials.json"), []byte(`{"claudeAiOauth":{"accessToken":"claude-token"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(codexDir, "auth.json"), []byte(`{"tokens":{"access_token":"codex-token"}}`), 0o600); err != nil {
		t.Fatal(err)
	}

	cands, _ := ScanTools([]string{"claude"}, ScanOptions{})
	if len(cands) != 1 || cands[0].Tool != "claude" {
		t.Fatalf("claude scan leaked other tools: %+v", cands)
	}
	cands, _ = ScanTools([]string{"codex"}, ScanOptions{})
	if len(cands) != 1 || cands[0].Tool != "codex" {
		t.Fatalf("codex scan leaked other tools: %+v", cands)
	}
}

func TestMiniMaxAndKimiScan(t *testing.T) {
	home := testHome(t)
	mm := filepath.Join(home, ".minimax", "auth", "prod", "cn", "mcode-public")
	if err := os.MkdirAll(mm, 0o700); err != nil {
		t.Fatal(err)
	}
	auth := `{"records":{"com.minimax.mcode.oauth.prod.cn\u0000":{"accessToken":"mmoat_test","refreshToken":"mmort","expiresAtMs":9999999999999}}}`
	if err := os.WriteFile(filepath.Join(mm, "auth.json"), []byte(auth), 0o600); err != nil {
		t.Fatal(err)
	}
	kimi := filepath.Join(home, ".kimi-code", "credentials")
	if err := os.MkdirAll(kimi, 0o700); err != nil {
		t.Fatal(err)
	}
	token := `{"access_token":"kimi-token","refresh_token":"r","expires_at":9999999999}`
	if err := os.WriteFile(filepath.Join(kimi, "kimi-code.json"), []byte(token), 0o600); err != nil {
		t.Fatal(err)
	}

	cands, _ := Scan(ScanOptions{})
	var mmFound, kimiFound bool
	for _, c := range cands {
		switch c.Tool {
		case "mcode":
			mmFound = true
			secret, _, err := Resolve(config.Account{LocalTool: "mcode", LocalRef: c.LocalRef, LocalHome: home})
			if err != nil || secret != "mmoat_test" {
				t.Errorf("mcode resolve = %q, %v", secret, err)
			}
		case "kimi-code":
			kimiFound = true
			secret, _, err := Resolve(config.Account{LocalTool: "kimi-code", LocalRef: c.LocalRef, LocalHome: home})
			if err != nil || secret != "kimi-token" {
				t.Errorf("kimi resolve = %q, %v", secret, err)
			}
		}
	}
	if !mmFound || !kimiFound {
		t.Fatalf("missing candidates: mcode=%v kimi=%v", mmFound, kimiFound)
	}
}

func TestZCodeProviderScanAndResolve(t *testing.T) {
	home := testHome(t)
	dir := filepath.Join(home, ".zcode", "v2")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := `{"config":{"providerConfigRules":{"providerRules":[{"providerId":"builtin:bigmodel","providerName":"BigModel","config":{"access":{"type":"api-key","apiKey":"zcode-key"},"api":{"type":"openai-chat-completions","baseUrl":"https://open.bigmodel.cn/api/paas/v4"}}}]}}}`
	if err := os.WriteFile(filepath.Join(dir, "provider_config.json"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	cands, _ := Scan(ScanOptions{})
	for _, c := range cands {
		if c.Tool != "zcode" {
			continue
		}
		if c.Target.QueryType != "zai-glm" {
			t.Errorf("zcode target = %+v", c.Target)
		}
		secret, _, err := Resolve(config.Account{LocalTool: "zcode", LocalRef: c.LocalRef, LocalHome: home})
		if err != nil || secret != "zcode-key" {
			t.Errorf("zcode resolve = %q, %v", secret, err)
		}
		return
	}
	t.Fatal("no zcode candidate")
}

func TestMiniMaxRegionAndExpiryResolution(t *testing.T) {
	home := testHome(t)
	writeAuth := func(region, token string, expires int64) {
		dir := filepath.Join(home, ".minimax", "auth", "prod", region, "mcode-public")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		auth := fmt.Sprintf(`{"records":{"shared-key":{"accessToken":%q,"expiresAtMs":%d}}}`, token, expires)
		if err := os.WriteFile(filepath.Join(dir, "auth.json"), []byte(auth), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeAuth("cn", "cn-token", 9999999999999)
	writeAuth("global", "global-token", 9999999999999)
	secret, _, err := Resolve(config.Account{LocalTool: "mcode", LocalRef: "mcode:cn:shared-key", LocalHome: home})
	if err != nil || secret != "cn-token" {
		t.Fatalf("cn resolve = %q, %v", secret, err)
	}
	secret, _, err = Resolve(config.Account{LocalTool: "mcode", LocalRef: "mcode:global:shared-key", LocalHome: home})
	if err != nil || secret != "global-token" {
		t.Fatalf("global resolve = %q, %v", secret, err)
	}
	// Expired token must be rejected even if the record exists.
	writeAuth("cn", "cn-token", 1)
	if _, _, err := Resolve(config.Account{LocalTool: "mcode", LocalRef: "mcode:cn:shared-key", LocalHome: home}); err == nil {
		t.Fatal("expected expired MiniMax login to be rejected")
	}
}

func TestKimiExpiredResolutionRejected(t *testing.T) {
	home := testHome(t)
	dir := filepath.Join(home, ".kimi-code", "credentials")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "expired.json"), []byte(`{"access_token":"expired-token","expires_at":1}`), 0600); err != nil {
		t.Fatal(err)
	}
	if secret, _, err := Resolve(config.Account{LocalTool: "kimi-code", LocalRef: "kimi:expired", LocalHome: home}); err == nil || secret != "" {
		t.Fatalf("expired Kimi token resolved: secret=%q err=%v", secret, err)
	}
}

func TestKimiResolveRejectsPathTraversal(t *testing.T) {
	home := testHome(t)
	outside := filepath.Join(home, "outside.json")
	if err := os.WriteFile(outside, []byte(`{"access_token":"leaked-secret"}`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, ref := range []string{"kimi:../../outside", "kimi:../outside", "outside", "kimi:", "kimi:sub/file"} {
		if secret, _, err := Resolve(config.Account{LocalTool: "kimi-code", LocalRef: ref, LocalHome: home}); err == nil || secret != "" {
			t.Errorf("Resolve(%q) = (%q, %v), want error", ref, secret, err)
		}
	}
}

func TestDSHResolveRejectsEncryptedRef(t *testing.T) {
	home := testHome(t)
	dshDir := filepath.Join(home, ".dsh")
	if err := os.MkdirAll(dshDir, 0700); err != nil {
		t.Fatal(err)
	}
	raw := "version: 1\nrefs:\n  DEEPSEEK_API_KEY: \"enc:v1:ciphertext\"\n"
	if err := os.WriteFile(filepath.Join(dshDir, ".credentials.yaml"), []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	if secret, _, err := Resolve(config.Account{LocalTool: "dsh", LocalRef: "ref:DEEPSEEK_API_KEY", LocalHome: home}); err == nil || secret != "" {
		t.Fatalf("encrypted DSH ref resolved: secret=%q err=%v", secret, err)
	}
}

func TestDiscoverySkipsSymlinks(t *testing.T) {
	home := testHome(t)
	secretFile := filepath.Join(home, "real-secret.json")
	if err := os.WriteFile(secretFile, []byte(`{"access_token":"symlink-secret","expires_at":9999999999}`), 0600); err != nil {
		t.Fatal(err)
	}
	credDir := filepath.Join(home, ".kimi-code", "credentials")
	if err := os.MkdirAll(credDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secretFile, filepath.Join(credDir, "linked.json")); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	cands, _ := ScanTools([]string{"kimi-code"}, ScanOptions{})
	for _, c := range cands {
		if c.Secret == "symlink-secret" {
			t.Fatalf("discovery followed symlink and imported secret: %+v", c)
		}
	}
}
