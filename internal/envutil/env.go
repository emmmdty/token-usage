// Package envutil builds sanitized child-process environments that avoid
// leaking TU and provider credentials to third-party CLIs.
package envutil

import (
	"os"
	"sort"
	"strings"
)

// IsSensitiveKey reports whether an environment variable may carry a secret
// that should not be inherited by child CLIs. CODEX_SQLITE_HOME is an
// explicit non-secret path override and is preserved.
func IsSensitiveKey(key string) bool {
	if strings.EqualFold(key, "CODEX_SQLITE_HOME") {
		return false
	}
	upper := strings.ToUpper(key)
	if strings.HasPrefix(upper, "OPENAI_") ||
		strings.HasPrefix(upper, "CODEX_") ||
		strings.HasPrefix(upper, "TOKEN_USAGE_") ||
		upper == "GITHUB_TOKEN" || upper == "GH_TOKEN" ||
		upper == "AWS_ACCESS_KEY_ID" || upper == "AWS_ACCESS_KEY" {
		return true
	}
	for _, suffix := range []string{
		"_API_KEY", "_ACCESS_TOKEN", "_REFRESH_TOKEN", "_API_TOKEN",
		"_TOKEN", "_SECRET", "_SECRET_KEY", "_SECRET_ACCESS_KEY",
		"_PASSWORD", "_PASSWD", "_PRIVATE_KEY", "_CREDENTIAL", "_CREDENTIALS",
	} {
		if strings.HasSuffix(upper, suffix) {
			return true
		}
	}
	return false
}

// SanitizedEnv returns the current environment without sensitive variables,
// then adds the given overrides (replacing same-name entries case-insensitively).
func SanitizedEnv(overrides map[string]string) []string {
	out := make([]string, 0, len(os.Environ())+len(overrides))
	overrideKeys := make(map[string]bool, len(overrides))
	for key := range overrides {
		overrideKeys[strings.ToUpper(key)] = true
	}
	for _, kv := range os.Environ() {
		eq := strings.IndexByte(kv, '=')
		if eq <= 0 {
			continue
		}
		key := kv[:eq]
		if IsSensitiveKey(key) || overrideKeys[strings.ToUpper(key)] {
			continue
		}
		out = append(out, kv)
	}
	keys := make([]string, 0, len(overrides))
	for key := range overrides {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		out = append(out, key+"="+overrides[key])
	}
	return out
}
