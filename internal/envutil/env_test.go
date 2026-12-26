package envutil

import (
	"strings"
	"testing"
)

func TestSanitizedEnvFiltersSecretsAndKeepsOverrides(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "sk-secret")
	t.Setenv("TOKEN_USAGE_MASTER_PASSWORD", "pw")
	t.Setenv("GITHUB_TOKEN", "gh-token")
	t.Setenv("CUSTOM_PASSWORD", "custom-pw")
	t.Setenv("AWS_ACCESS_KEY_ID", "AKIAFIXTURE")
	t.Setenv("HTTPS_PROXY", "http://proxy.local")
	t.Setenv("CODEX_SQLITE_HOME", "/tmp/codex-sqlite")
	t.Setenv("CODEX_HOME", "/old/codex")
	t.Setenv("HOME", "/old/home")

	env := SanitizedEnv(map[string]string{"HOME": "/new/home", "CODEX_HOME": "/new/codex"})
	joined := strings.Join(env, "\n")
	for _, leaked := range []string{"sk-secret", "pw", "gh-token", "custom-pw", "AKIAFIXTURE", "/old/home", "/old/codex"} {
		if strings.Contains(joined, leaked) {
			t.Errorf("sanitized env leaked %q:\n%s", leaked, joined)
		}
	}
	for _, want := range []string{"HTTPS_PROXY=http://proxy.local", "CODEX_SQLITE_HOME=/tmp/codex-sqlite", "HOME=/new/home", "CODEX_HOME=/new/codex"} {
		if !strings.Contains(joined, want) {
			t.Errorf("sanitized env missing %q:\n%s", want, joined)
		}
	}
}

func TestIsSensitiveKeyCoversBareAndCloudKeys(t *testing.T) {
	sensitive := []string{
		"API_KEY", "TOKEN", "SECRET", "PASSWORD", "ACCESS_TOKEN",
		"VOLC_ACCESSKEY", "VOLC_SECRETKEY", "ALIBABA_CLOUD_ACCESS_KEY_ID",
		"FOO_APIKEY", "SSH_PASSPHRASE",
	}
	for _, k := range sensitive {
		if !IsSensitiveKey(k) {
			t.Errorf("IsSensitiveKey(%q) = false, want true", k)
		}
	}
	if IsSensitiveKey("CODEX_SQLITE_HOME") {
		t.Error("CODEX_SQLITE_HOME must not be stripped")
	}
}
